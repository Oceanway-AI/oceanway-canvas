import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button, Pagination, Segmented, Spin } from "antd";
import { File, Music, Play, RefreshCw } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";
import { useUserStore } from "@/stores/use-user-store";
import { loadPlatformLibraryPage } from "@/services/platform-library-assets";
import type { MaterialProjectKey } from "@/services/api/platform-materials";
import type { LibraryAsset } from "@/pages/assets/asset-library-format";

// Project membership is a file index. Keep manual references and the fixed
// versions on individual uses independent from today's file preview.
export function ProjectMaterialViews({ project, referenceLabel, children }: { project: MaterialProjectKey; referenceLabel: string; children: ReactNode }) {
    const scope = useWorkspaceProjectScope();
    const platform = useUserStore((s) => s.platformIdentity);
    const [view, setView] = useState<"files" | "results" | "references">("files");
    if (!platform) return children;
    return (
        <div className="space-y-4">
            <Segmented
                aria-label="项目素材范围"
                value={view}
                onChange={setView}
                options={[
                    { label: "项目文件", value: "files" },
                    { label: "生成结果", value: "results" },
                    { label: referenceLabel, value: "references" },
                ]}
            />
            {view === "references" ? children : <ProjectFiles key={JSON.stringify([scope, project.app, project.project_id, view])} project={project} results={view === "results"} />}
        </div>
    );
}

function ProjectFiles({ project, results }: { project: MaterialProjectKey; results: boolean }) {
    const scope = useWorkspaceProjectScope();
    const [page, setPage] = useState(1);
    const [preview, setPreview] = useState<LibraryAsset>();
    const pageSize = 12;
    const files = useQuery({
        queryKey: ["project-files", scope, project.app, project.project_id, results, page],
        queryFn: ({ signal }) => loadPlatformLibraryPage({ page, pageSize, project, ...(results ? ({ usage: "origin", source: "generation" } as const) : {}), signal }),
        retry: false,
        gcTime: 0,
    });
    return (
        <div className="space-y-3">
            <div className="flex items-center justify-between gap-3">
                <span className="text-sm text-muted-foreground">
                    {results ? "本项目生成的文件" : "本项目创建或引用的文件"}
                    {files.isSuccess ? " · " + files.data.total + " 个" : ""}
                </span>
                <Button type="text" aria-label="刷新文件" loading={files.isFetching} icon={<RefreshCw className="size-4" />} onClick={() => void files.refetch()} />
            </div>
            {files.isPending ? (
                <Spin size="small" aria-label="正在读取文件" />
            ) : files.isError ? (
                <p role="alert">无法读取项目文件，请检查当前空间和项目权限。</p>
            ) : (
                <>
                    {files.data.assets.length === 0 ? <p className="py-5 text-center text-sm text-muted-foreground">{results ? "暂无本项目生成的文件" : "暂无已同步文件"}</p> : null}
                    <div className="thin-scrollbar grid max-h-[55vh] grid-cols-2 gap-3 overflow-y-auto sm:grid-cols-3 lg:grid-cols-4">
                        {files.data.assets.map((file) => {
                            const Icon = file.kind === "audio" ? Music : File;
                            const origin = file.metadata?.originApp === project.app && file.metadata?.originProjectId === project.project_id;
                            const available = file.kind !== "document" && file.metadata?.deliveryState !== "pending";
                            return (
                                <button type="button" key={file.id} className="min-w-0 space-y-1 rounded-lg p-1.5 text-left hover:bg-surface-active disabled:cursor-default" disabled={!available} onClick={() => setPreview(file)}>
                                    <span className="relative flex aspect-video w-full items-center justify-center overflow-hidden rounded-md bg-surface-active">
                                        {file.coverUrl ? <img src={file.coverUrl} alt="" className="size-full object-contain" loading="lazy" /> : <Icon className="size-5 text-muted-foreground" />}
                                        {file.kind === "video" && <Play className="absolute bottom-1 right-1 size-5 rounded-full bg-black/60 p-1 text-white" />}
                                    </span>
                                    <span className="block truncate text-sm" title={file.title}>
                                        {file.title}
                                    </span>
                                    <span className="block truncate text-xs text-muted-foreground">
                                        {file.metadata?.deliveryState === "pending" ? "发布中" : origin ? file.source || "本项目创建" : "项目引用"} · {file.id.slice(-7)}
                                    </span>
                                </button>
                            );
                        })}
                    </div>
                    {files.data.total > pageSize ? (
                        <Pagination
                            current={page}
                            pageSize={pageSize}
                            total={files.data.total}
                            showSizeChanger={false}
                            onChange={(next) => {
                                setPreview(undefined);
                                setPage(next);
                            }}
                            size="small"
                        />
                    ) : null}
                </>
            )}
            {preview && files.isSuccess && (
                <AppModal open title={preview.title} width={760} footer={null} onCancel={() => setPreview(undefined)}>
                    {preview.kind === "image" ? (
                        <img className="max-h-[65vh] w-full object-contain" src={preview.data.dataUrl} alt={preview.title} />
                    ) : preview.kind === "video" ? (
                        <video controls playsInline preload="metadata" className="max-h-[65vh] w-full" src={preview.data.url} />
                    ) : preview.kind === "audio" ? (
                        <audio controls className="w-full" src={preview.data.url} />
                    ) : null}
                </AppModal>
            )}
        </div>
    );
}
