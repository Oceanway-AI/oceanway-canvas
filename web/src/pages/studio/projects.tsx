import { useDeferredValue, useState } from "react";
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, Input, Select, Tag } from "antd";
import { Clapperboard, FolderOpen, Plus, Search, ShoppingBag } from "lucide-react";
import { Link, useNavigate } from "react-router";

import { CollectionGrid, ListToolbar, PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceLoadingState, WorkspaceNoResultsState, WorkspaceState } from "@/components/layout/workspace-state";
import { AppModal } from "@/components/ui/product/app-modal";
import { RelativeTime } from "@/components/ui/product/relative-time";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { createWorkspaceProject, listWorkspaceProjects, type WorkspaceProjectSite, type WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import { projectCanvasPath, projectDetailPath, projectSiteNames, projectTypeNames, useWorkspaceProjectScope, workspaceProjectScope } from "./project-presentation";
import { ProjectNativeButton } from "./project-native-button";

export default function StudioProjectsPage() {
    const scope = useWorkspaceProjectScope();
    return <ProjectList key={scope} scope={scope} />;
}

function ProjectList({ scope }: { scope: string }) {
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [search, setSearch] = useState("");
    const query = useDeferredValue(search.trim());
    const [site, setSite] = useState<WorkspaceProjectSite>("all");
    const [creating, setCreating] = useState(false);
    const [name, setName] = useState("");
    const directory = useInfiniteQuery({
        queryKey: ["workspace-projects", scope, site, query],
        initialPageParam: "",
        queryFn: ({ pageParam, signal }) => listWorkspaceProjects({ site, query, cursor: pageParam, limit: 30 }, signal),
        getNextPageParam: (last) => last.nextCursor || undefined,
        retry: false,
    });
    const create = useMutation({
        mutationFn: async () => {
            const session = captureUserSession();
            assertCurrentUserSession(session);
            const project = await createWorkspaceProject({ name: name.trim(), type: "general" }, session.signal);
            assertCurrentUserSession(session);
            return project;
        },
        onSuccess: (project) => {
            if (scope !== workspaceProjectScope()) return;
            void queryClient.invalidateQueries({ queryKey: ["workspace-projects", scope] });
            navigate(projectDetailPath(project.id));
        },
    });
    const projects = [...new Map((directory.data?.pages.flatMap((page) => page.items) || []).map((project) => [project.id, project])).values()];
    const filtered = Boolean(query || site !== "all");
    const beginCreate = () => {
        setName("");
        create.reset();
        setCreating(true);
    };

    return (
        <WorkspacePage>
            <PageHeader
                title="项目"
                description="整理通用创作、影视和商品项目，从所属站点继续制作。"
                actions={
                    <Button type="primary" icon={<Plus className="size-4" />} onClick={beginCreate}>
                        新建项目
                    </Button>
                }
            />
            <ListToolbar
                active={filtered}
                onReset={() => {
                    setSearch("");
                    setSite("all");
                }}
                trailing={
                    <Button loading={directory.isRefetching} onClick={() => void directory.refetch()}>
                        刷新
                    </Button>
                }
            >
                <Input className="max-w-sm" aria-label="搜索项目" placeholder="搜索项目名称" prefix={<Search className="size-4 text-muted-foreground" />} allowClear value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
                <Select<WorkspaceProjectSite>
                    aria-label="项目所属站点"
                    className="min-w-36"
                    value={site}
                    onChange={setSite}
                    options={[
                        { value: "all", label: "全部站点" },
                        { value: "studio", label: "Studio" },
                        { value: "drama", label: "Drama" },
                        { value: "commerce", label: "Commerce" },
                    ]}
                />
            </ListToolbar>
            {directory.isPending ? (
                <WorkspaceLoadingState label="正在读取项目…" />
            ) : directory.isError ? (
                <WorkspaceErrorState description={directory.error.message} onRetry={() => void directory.refetch()} />
            ) : projects.length ? (
                <CollectionGrid>
                    {projects.map((project) => (
                        <ProjectCard key={project.id} project={project} />
                    ))}
                </CollectionGrid>
            ) : filtered ? (
                <WorkspaceNoResultsState
                    query={query}
                    onClear={() => {
                        setSearch("");
                        setSite("all");
                    }}
                />
            ) : (
                <WorkspaceState
                    title="从一个项目开始"
                    description="在 Studio 整理通用创作，已有的影视和商品项目也会显示在这里。"
                    action={
                        <Button type="primary" onClick={beginCreate}>
                            新建项目
                        </Button>
                    }
                />
            )}
            {directory.hasNextPage ? (
                <Button className="mt-5" loading={directory.isFetchingNextPage} onClick={() => void directory.fetchNextPage()}>
                    加载更多项目
                </Button>
            ) : null}
            <AppModal
                open={creating}
                title="新建通用创作项目"
                okText="创建项目"
                cancelText="取消"
                confirmLoading={create.isPending}
                okButtonProps={{ disabled: !name.trim() }}
                onOk={() => {
                    if (name.trim() && !create.isPending) create.mutate();
                }}
                onCancel={() => {
                    if (!create.isPending) setCreating(false);
                }}
            >
                <label className="flex flex-col gap-2 py-3">
                    <span>项目名称</span>
                    <Input
                        autoFocus
                        aria-label="项目名称"
                        placeholder="为这次创作起个名字"
                        value={name}
                        maxLength={120}
                        onChange={(event) => setName(event.target.value)}
                        onPressEnter={() => {
                            if (name.trim() && !create.isPending) create.mutate();
                        }}
                    />
                </label>
                <p className="text-sm text-muted-foreground">创建后可在项目内整理内容与素材，并添加主画布和辅助画布。</p>
                {create.error ? (
                    <p role="alert" className="mt-3 text-sm text-destructive">
                        {create.error.message}
                    </p>
                ) : null}
            </AppModal>
        </WorkspacePage>
    );
}

function ProjectCard({ project }: { project: WorkspaceProjectSummary }) {
    const navigate = useNavigate();
    const professional = project.homeSite !== "studio";
    const Icon = project.homeSite === "drama" ? Clapperboard : project.homeSite === "commerce" ? ShoppingBag : FolderOpen;
    return (
        <article className="flex flex-col gap-4 rounded-[var(--r-lg)] border border-border bg-surface p-4" data-project-id={project.id}>
            <div className="flex items-start justify-between gap-3">
                <span className="rounded-[var(--r-md)] bg-surface-active p-3 text-muted-foreground">
                    <Icon className="size-5" aria-hidden />
                </span>
                <Tag>{projectSiteNames[project.homeSite]}</Tag>
            </div>
            <div className="min-w-0 flex-1">
                <h2 className="truncate text-base font-medium" title={project.name}>
                    {professional ? (
                        project.name
                    ) : (
                        <Link to={projectDetailPath(project.id)} className="hover:underline">
                            {project.name}
                        </Link>
                    )}
                </h2>
                <p className="mt-1 text-sm text-muted-foreground">{projectTypeNames[project.type]}</p>
                <p className="mt-3 text-xs text-muted-foreground">
                    <RelativeTime value={project.updatedAt} />
                    更新
                </p>
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t border-border pt-3">
                {professional ? <ProjectNativeButton project={project} /> : <Button onClick={() => navigate(projectDetailPath(project.id))}>打开项目</Button>}
                {professional ? (
                    <Link className="text-sm text-muted-foreground hover:text-foreground hover:underline" to={projectDetailPath(project.id)}>
                        查看项目结构
                    </Link>
                ) : null}
                {project.mainCanvasId ? (
                    <Link className="w-full text-sm text-muted-foreground hover:text-foreground hover:underline" to={projectCanvasPath(project, project.mainCanvasId)}>
                        {professional ? "在 Studio 编辑主画布" : "打开主画布"}
                    </Link>
                ) : null}
            </div>
        </article>
    );
}
