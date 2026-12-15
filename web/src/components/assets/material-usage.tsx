import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Button, Spin } from "antd";
import { ArrowUpRight } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { getMaterialUsage, type WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import { getSiteURLs, resolveSiteURL } from "@/lib/site-url";
import { freeCanvasUsePath, materialSyncLabel, materialUseDescription, materialUsePath, materialUseLabel } from "@/lib/material-usage";
import { projectSiteNames } from "@/lib/workspace-project-links";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";

type Material = { id: string; title: string };
type UsageProps = { asset: Material; onClose: () => void };

export function MaterialUsageModal({ asset, onClose }: UsageProps) {
    const current = useWorkspaceProjectScope();
    const [scope] = useState(current);
    if (scope !== current) return null;
    return (
        <AppModal open title="使用位置" onCancel={onClose} footer={null}>
            <div className="mb-3 truncate text-sm text-muted-foreground" title={asset.title}>
                {asset.title}
            </div>
            <MaterialUsageList scope={scope} assetId={asset.id} />
        </AppModal>
    );
}

function MaterialUsageList({ scope, assetId }: { scope: string; assetId: string }) {
    const query = useInfiniteQuery({
        queryKey: ["material-usage", scope, assetId],
        queryFn: ({ pageParam, signal }) => getMaterialUsage(assetId, pageParam, signal),
        initialPageParam: "",
        getNextPageParam: (page) => page.nextCursor || undefined,
        retry: false,
        gcTime: 0,
    });
    const sites = useQuery({ queryKey: ["site-urls"], queryFn: getSiteURLs, staleTime: Infinity, retry: false });
    if (query.isPending) return <Spin size="small" aria-label="读取使用位置" />;
    if (query.isError && !query.isFetchNextPageError) return <p role="alert">无法读取使用位置，请检查素材或项目权限。</p>;
    const items = query.data?.pages.flatMap((p) => p.items) ?? [];
    const free = query.data?.pages.flatMap((p) => p.freeCanvases ?? []) ?? [];
    const canRefresh = [...items, ...free].some(({ materialSync }) => materialSync && materialSync !== "synced");
    function entry(site: WorkspaceProjectSummary["homeSite"], path: string, label: string) {
        let href: string | undefined;
        if (sites.data) {
            try {
                href = resolveSiteURL(sites.data, site, path);
            } catch {
                return <span>{label} · 站点地址无效</span>;
            }
        }
        return href ? (
            <a className="inline-flex min-w-0 items-center gap-1 hover:underline" href={href} target="_blank" rel="noopener noreferrer" title={label}>
                <span className="truncate">{label}</span>
                <ArrowUpRight className="size-3 shrink-0" aria-hidden />
            </a>
        ) : (
            <span>{label}</span>
        );
    }
    return (
        <div className="thin-scrollbar max-h-[60vh] space-y-3 overflow-y-auto text-sm">
            {sites.isError && <p role="alert">暂时无法打开所属站点。</p>}
            {!items.length && !free.length && !query.hasNextPage && !query.isError && <p className="text-muted-foreground">当前可见的作品和画布中未查到使用记录。</p>}
            {items.map(({ project, locations, incomplete, ...item }) => (
                <section key={project.id} className="rounded-lg border border-border p-3">
                    <div className="flex justify-between gap-2 font-medium">
                        {entry(project.homeSite, materialUsePath(project), project.name)}
                        <span className="shrink-0 text-xs text-muted-foreground">{materialUseDescription({ project, locations, incomplete, ...item })}</span>
                    </div>
                    <div className="mb-1 text-xs text-muted-foreground" title={project.id}>
                        {projectSiteNames[project.homeSite]} · {project.id.slice(-8)}
                        {project.status === "archived" ? " · 已归档" : ""}
                        {item.materialSync && <> · {materialSyncLabel(item.materialSync)}</>}
                    </div>
                    {locations.map((row, i) => (
                        <div className="flex items-center gap-2 py-1" key={i}>
                            {row.kind === "history" && row.resourceId ? <CachedResourceImage className="size-8 shrink-0 rounded object-cover" alt={row.name || "历史参考图"} storageKey={"resource:" + row.resourceId} variant="thumbnail" /> : null}
                            {entry(project.homeSite, materialUsePath(project, row), materialUseLabel(row, project.mainCanvasId))}
                        </div>
                    ))}
                    {incomplete && <p className="mt-2 text-xs text-muted-foreground">部分历史或关联记录无法核实。</p>}
                </section>
            ))}
            {free.map((canvas) => {
                const path = freeCanvasUsePath(canvas.id);
                return (
                    <section key={"free:" + canvas.id} className="rounded-lg border border-border p-3">
                        <div className="font-medium">{entry("studio", path, canvas.title || "未命名画布")}</div>
                        <div className="mb-1 text-xs text-muted-foreground" title={canvas.id}>
                            自由画布 · {canvas.id.slice(-8)}
                            {canvas.materialSync && <> · {materialSyncLabel(canvas.materialSync)}</>}
                        </div>
                        {canvas.nodes.map((node) => (
                            <div key={node} className="flex py-1">
                                {entry("studio", freeCanvasUsePath(canvas.id, node), "节点 · " + node.slice(-8))}
                            </div>
                        ))}
                    </section>
                );
            })}
            {canRefresh && (
                <Button type="text" size="small" disabled={query.isFetching} onClick={() => void query.refetch()}>
                    刷新使用位置
                </Button>
            )}
            {query.isFetchNextPageError && <p role="alert">后续位置读取失败。</p>}
            {query.hasNextPage && (
                <Button block loading={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                    查看更多位置
                </Button>
            )}
        </div>
    );
}
