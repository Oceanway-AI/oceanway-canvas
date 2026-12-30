import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Input, Tabs, Tag } from "antd";
import { ArrowLeft, PanelsTopLeft, Plus } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router";

import { CollectionGrid, PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceLoadingState, WorkspaceState } from "@/components/layout/workspace-state";
import { AppModal } from "@/components/ui/product/app-modal";
import { RelativeTime } from "@/components/ui/product/relative-time";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { createWorkspaceProjectCanvas, getWorkspaceProject, type WorkspaceCanvasSummary } from "@/services/api/workspace-projects";
import { ProjectContent } from "./project-content";
import { ProjectMaterialViews } from "@/components/assets/project-material-views";
import { ProjectMaterials } from "./project-materials";
import { ProjectNativeButton } from "./project-native-button";
import { projectCanvasPath, projectSiteNames, projectTypeNames, useWorkspaceProjectScope, workspaceProjectScope } from "./project-presentation";

export default function StudioProjectDetailPage() {
    const { projectId = "" } = useParams();
    const scope = useWorkspaceProjectScope();
    return <ProjectDetail key={`${scope}:${projectId}`} projectId={projectId} scope={scope} />;
}

function ProjectDetail({ projectId, scope }: { projectId: string; scope: string }) {
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [newCanvasOpen, setNewCanvasOpen] = useState(false);
    const [canvasTitle, setCanvasTitle] = useState("");
    const detail = useQuery({
        queryKey: ["workspace-project", scope, projectId],
        queryFn: ({ signal }) => getWorkspaceProject(projectId, signal),
        enabled: Boolean(projectId),
        retry: false,
    });
    const refresh = async () => {
        await Promise.all([queryClient.invalidateQueries({ queryKey: ["workspace-project", scope, projectId] }), queryClient.invalidateQueries({ queryKey: ["workspace-projects", scope] })]);
    };
    const createCanvas = useMutation({
        mutationFn: async (input: { title?: string; role: WorkspaceCanvasSummary["role"] }) => {
            const session = captureUserSession();
            assertCurrentUserSession(session);
            const canvas = await createWorkspaceProjectCanvas(projectId, input, session.signal);
            assertCurrentUserSession(session);
            return canvas;
        },
        onSuccess: (canvas) => {
            if (scope !== workspaceProjectScope() || !detail.data) return;
            void refresh();
            navigate(projectCanvasPath(detail.data.project, canvas.id));
        },
    });
    if (detail.isPending)
        return (
            <WorkspacePage>
                <WorkspaceLoadingState label="正在读取项目…" />
            </WorkspacePage>
        );
    if (detail.isError || !detail.data)
        return (
            <WorkspacePage>
                <Link to="/projects">返回项目</Link>
                <WorkspaceErrorState description={detail.error?.message} onRetry={() => void detail.refetch()} />
            </WorkspacePage>
        );

    const { project, canvases } = detail.data;
    const general = project.homeSite === "studio" && project.type === "general";
    const mainAction = project.mainCanvasId ? (
        <Button type={general ? "primary" : "default"} onClick={() => navigate(projectCanvasPath(project, project.mainCanvasId!))}>
            {general ? "打开主画布" : "在 Studio 编辑主画布"}
        </Button>
    ) : general ? (
        <Button type="primary" loading={createCanvas.isPending} onClick={() => createCanvas.mutate({ role: "main" })}>
            创建主画布
        </Button>
    ) : null;
    return (
        <WorkspacePage>
            <Link to="/projects" className="mb-4 inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground">
                <ArrowLeft className="size-4" />
                返回项目
            </Link>
            <PageHeader
                title={project.name}
                meta={
                    <Tag>
                        {projectSiteNames[project.homeSite]} · {projectTypeNames[project.type]}
                    </Tag>
                }
                description={general ? "在一个项目中整理内容、素材与画布。" : `专业制作在 ${projectSiteNames[project.homeSite]} 中继续，也可主动在 Studio 编辑同一份画布。`}
                actions={
                    <>
                        {!general ? <ProjectNativeButton project={project} primary /> : null}
                        {mainAction}
                    </>
                }
            />
            {createCanvas.error ? (
                <p role="alert" className="mt-3 text-sm text-destructive">
                    {createCanvas.error.message}
                </p>
            ) : null}
            <Tabs
                className="mt-5"
                items={[
                    { key: "content", label: `内容 (${detail.data.content.length})`, children: <ProjectContent detail={detail.data} editable={general} onChanged={refresh} scope={scope} /> },
                    {
                        key: "materials",
                        label: "项目素材",
                        children: (
                            <ProjectMaterialViews project={{ app: project.homeSite, project_id: project.id }} referenceLabel={"项目引用 · " + detail.data.materials.length}>
                                <ProjectMaterials materialSync={detail.data.materialSync} materials={detail.data.materials} projectId={project.id} editable={general} onChanged={refresh} scope={scope} />
                            </ProjectMaterialViews>
                        ),
                    },
                    {
                        key: "canvases",
                        label: `画布 (${canvases.length})`,
                        children: (
                            <>
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                    <p className="text-sm text-muted-foreground">主画布承载项目创作，辅助画布用于独立草稿。可在画布内修改名称。</p>
                                    {general ? (
                                        <Button
                                            icon={<Plus className="size-4" />}
                                            onClick={() => {
                                                setCanvasTitle("");
                                                createCanvas.reset();
                                                setNewCanvasOpen(true);
                                            }}
                                        >
                                            新建辅助画布
                                        </Button>
                                    ) : null}
                                </div>
                                {canvases.length ? (
                                    <CollectionGrid>
                                        {canvases.map((canvas) => (
                                            <article key={canvas.id} className="rounded-[var(--r-lg)] border border-border bg-surface p-4" data-canvas-id={canvas.id}>
                                                <div className="flex items-center justify-between gap-2">
                                                    <PanelsTopLeft className="size-5 text-muted-foreground" aria-hidden />
                                                    <Tag>{canvas.role === "main" ? "主画布" : "辅助画布"}</Tag>
                                                </div>
                                                <h2 className="my-3 truncate font-medium" title={canvas.title}>
                                                    {canvas.title}
                                                </h2>
                                                <p className="mb-4 text-xs text-muted-foreground">
                                                    <RelativeTime value={canvas.updatedAt} />
                                                    更新
                                                </p>
                                                <Button onClick={() => navigate(projectCanvasPath(project, canvas.id))}>{general ? "打开画布" : "在 Studio 编辑"}</Button>
                                            </article>
                                        ))}
                                    </CollectionGrid>
                                ) : (
                                    <WorkspaceState compact title="项目还没有画布" description={general ? "创建主画布开始创作，也可以为独立草稿添加辅助画布。" : `在 ${projectSiteNames[project.homeSite]} 开始制作后，项目画布会显示在这里。`} />
                                )}
                            </>
                        ),
                    },
                ]}
            />
            <AppModal
                open={newCanvasOpen}
                title="新建辅助画布"
                okText="创建并打开"
                cancelText="取消"
                confirmLoading={createCanvas.isPending}
                okButtonProps={{ disabled: !canvasTitle.trim() }}
                onCancel={() => {
                    if (!createCanvas.isPending) setNewCanvasOpen(false);
                }}
                onOk={() => {
                    if (canvasTitle.trim() && !createCanvas.isPending) createCanvas.mutate({ role: "auxiliary", title: canvasTitle.trim() });
                }}
            >
                <label className="flex flex-col gap-2 py-3">
                    <span>画布名称</span>
                    <Input autoFocus aria-label="画布名称" value={canvasTitle} maxLength={120} onChange={(event) => setCanvasTitle(event.target.value)} />
                </label>
                <p className="text-sm text-muted-foreground">辅助画布属于当前项目，主画布保持不变。</p>
                {createCanvas.error ? (
                    <p role="alert" className="mt-3 text-sm text-destructive">
                        {createCanvas.error.message}
                    </p>
                ) : null}
            </AppModal>
        </WorkspacePage>
    );
}
