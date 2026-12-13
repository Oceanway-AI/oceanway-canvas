import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Button, Input } from "antd";
import { CollectionGrid, PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { getWorkspaceProject, listWorkspaceProjects } from "@/services/api/workspace-projects";
import { dramaCanvasPath, openDramaCanvasPath } from "@/services/drama-canvas";
import { useUserStore } from "@/stores/use-user-store";
import { siteURL } from "@/lib/site-url";

function AuxiliaryCanvases({ projectId }: { projectId: string }) {
    const actor = useUserStore((s) => s.user?.id);
    const workspace = useUserStore((s) => s.workspaceContext?.workspaceId);
    const [expanded, setExpanded] = useState(false);
    const detail = useQuery({
        queryKey: ["workspace-project", actor, workspace, projectId],
        queryFn: ({ signal }) => getWorkspaceProject(projectId, signal),
        enabled: expanded && Boolean(actor),
        retry: false,
    });
    const canvases = detail.data?.canvases.filter((canvas) => canvas.role === "auxiliary") || [];
    return (
        <div className="mt-3">
            <Button type="text" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                {expanded ? "收起辅助画布" : "查看辅助画布"}
            </Button>
            {expanded ? (
                <div className="mt-2">
                    {detail.isPending ? <DramaContentSkeleton kind="chapters" /> : null}
                    {detail.error ? (
                        <p role="alert">
                            辅助画布读取失败。<Button onClick={() => void detail.refetch()}>重试</Button>
                        </p>
                    ) : null}
                    {!detail.isPending && !detail.error && !canvases.length ? <p className="text-sm text-muted-foreground">暂时没有辅助画布。</p> : null}
                    {canvases.map((canvas) => (
                        <Link key={canvas.id} className="mt-2 block text-sm text-primary underline" to={dramaCanvasPath(canvas.id, projectId)}>
                            {canvas.title}
                        </Link>
                    ))}
                </div>
            ) : null}
        </div>
    );
}

export default function DramaCanvasLibrary() {
    const navigate = useNavigate();
    const actor = useUserStore((s) => s.user?.id);
    const workspace = useUserStore((s) => s.workspaceContext?.workspaceId);
    const [query, setQuery] = useState("");
    const [error, setError] = useState("");
    const [opening, setOpening] = useState("");
    const [studioOpening, setStudioOpening] = useState(false);
    const library = useInfiniteQuery({
        queryKey: ["drama-canvas-library", actor, workspace, query],
        initialPageParam: "",
        queryFn: ({ pageParam, signal }) => listWorkspaceProjects({ site: "drama", query, cursor: pageParam, limit: 12 }, signal),
        getNextPageParam: (page) => page.nextCursor || undefined,
        enabled: Boolean(actor),
        retry: false,
    });
    const items = library.data?.pages.flatMap((page) => page.items) || [];
    const open = async (id: string, name: string) => {
        setOpening(id);
        setError("");
        try {
            navigate(await openDramaCanvasPath({ id, name }));
        } catch (e) {
            setError(e instanceof Error ? e.message : "画布打开失败");
        } finally {
            setOpening("");
        }
    };
    const openStudio = async () => {
        setStudioOpening(true);
        setError("");
        try {
            window.location.assign(await siteURL("studio", "/canvas"));
        } catch (e) {
            setError(e instanceof Error ? e.message : "Studio 暂时无法打开");
        } finally {
            setStudioOpening(false);
        }
    };
    return (
        <WorkspacePage>
            <PageHeader
                title="作品画布"
                description="每部作品使用一张整剧主画布，按分集与片段定位；辅助画布按需展开。"
                actions={
                    <Link to="/projects/new">
                        <Button type="primary">新建影视项目</Button>
                    </Link>
                }
            />
            <div className="mb-4 flex flex-wrap items-center gap-3">
                <Input.Search aria-label="搜索作品画布" placeholder="搜索作品" allowClear onSearch={setQuery} className="max-w-sm" />
                <Button type="link" loading={studioOpening} onClick={() => void openStudio()}>
                    去 Studio 通用创作
                </Button>
            </div>
            {library.isPending ? <DramaContentSkeleton kind="canvas-library" /> : null}
            {library.error ? (
                <p role="alert">
                    {library.error.message} <Button onClick={() => void library.refetch()}>重试</Button>
                </p>
            ) : null}
            {error ? (
                <p role="alert" className="text-destructive">
                    {error}
                </p>
            ) : null}
            {!library.isPending && !library.error && !items.length ? <p>{query ? "没有找到对应作品。" : "先创建影视项目，再从作品中打开整剧画布。"}</p> : null}
            <CollectionGrid>
                {items.map((item) => (
                    <article key={item.id} className="rounded-xl border border-border bg-surface p-4">
                        <Link to={`/projects/${encodeURIComponent(item.id)}`} className="font-medium">
                            {item.name}
                        </Link>
                        <p className="mt-2 text-sm text-muted-foreground">{item.mainCanvasId ? "整剧主画布" : "首次打开时创建整剧主画布"}</p>
                        <div className="mt-3">
                            {item.mainCanvasId ? (
                                <Link to={dramaCanvasPath(item.mainCanvasId, item.id)}>
                                    <Button>打开整剧画布</Button>
                                </Link>
                            ) : (
                                <Button loading={opening === item.id} disabled={Boolean(opening && opening !== item.id)} onClick={() => void open(item.id, item.name)}>
                                    打开整剧画布
                                </Button>
                            )}
                        </div>
                        <AuxiliaryCanvases projectId={item.id} />
                    </article>
                ))}
            </CollectionGrid>
            {!library.error && library.hasNextPage ? (
                <Button className="mt-4" loading={library.isFetchingNextPage} onClick={() => void library.fetchNextPage()}>
                    加载更多作品
                </Button>
            ) : null}
        </WorkspacePage>
    );
}
