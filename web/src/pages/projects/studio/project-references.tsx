import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Button, Spin } from "antd";
import { FileText, Music, Image as ImageIcon, Film } from "lucide-react";
import { ProjectMaterialViews } from "@/components/assets/project-material-views";
import { AppModal } from "@/components/ui/product/app-modal";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { MaterialUsageModal } from "@/components/assets/material-usage";
import { loadAssetLibraryPage } from "@/services/user-data-sync";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import type { Asset } from "@/stores/use-asset-store";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";
import { useResourceMediaUrl } from "../drama-shared";

const kinds = { image: "图片", video: "视频", audio: "音频", text: "文本", entity: "设定", model: "模型" };

function ReferencePreview({ asset, onClose }: { asset: Asset; onClose: () => void }) {
    const media = asset.kind === "audio" || asset.kind === "video" ? asset : undefined;
    const url = useResourceMediaUrl(resourceIdFromStorageKey(media?.data.storageKey));
    const [failed, setFailed] = useState(false);
    return (
        <AppModal open title={asset.title} width={760} footer={null} onCancel={onClose}>
            {asset.kind === "text" ? (
                <p className="thin-scrollbar max-h-[60vh] overflow-y-auto whitespace-pre-wrap break-words">{asset.data.content}</p>
            ) : asset.kind === "image" ? (
                <CachedResourceImage storageKey={asset.data.storageKey} className="max-h-[60vh] w-full object-contain" alt={asset.title} fallback={<p>图片暂时无法预览</p>} />
            ) : failed || !media?.data.storageKey ? (
                <p>该素材暂时无法预览</p>
            ) : !url ? (
                <Spin aria-label="正在读取素材" />
            ) : asset.kind === "video" ? (
                <video className="max-h-[60vh] w-full" src={url} controls playsInline preload="metadata" onError={() => setFailed(true)} />
            ) : (
                <audio className="w-full" controls src={url} preload="metadata" onError={() => setFailed(true)} />
            )}
        </AppModal>
    );
}

// This is a filtered view of the existing library. Opening it does not link a file or adopt it.
export function ProjectReferences({ projectId, onClose }: { projectId: string; onClose: () => void }) {
    return (
        <AppModal open title="项目素材" width={760} footer={null} onCancel={onClose}>
            <ProjectMaterialViews project={{ app: "drama", project_id: projectId }} referenceLabel="手动参考">
                <ManualReferences projectId={projectId} />
            </ProjectMaterialViews>
        </AppModal>
    );
}
function ManualReferences({ projectId }: { projectId: string }) {
    const scope = useWorkspaceProjectScope();
    const [preview, setPreview] = useState<Asset>();
    const [usage, setUsage] = useState<Asset>();
    const references = useInfiniteQuery({
        queryKey: ["project-references", scope, projectId],
        queryFn: ({ pageParam, signal }) => loadAssetLibraryPage({ referenceProjectId: projectId, site: "all", page: pageParam, pageSize: 24, status: "active", signal }),
        initialPageParam: 1,
        getNextPageParam: (page) => (page.hasMore ? page.page + 1 : undefined),
        retry: false,
        gcTime: 0,
    });
    const files = Array.from(new Map((references.data?.pages.flatMap((page) => page.assets) ?? []).map((asset) => [asset.id, asset])).values());
    return (
        <>
            <div className="thin-scrollbar max-h-[60vh] space-y-2 overflow-y-auto">
                {references.isPending ? <Spin size="small" aria-label="正在读取项目参考" /> : null}
                {references.isError ? <p role="alert">读取项目参考失败，请检查项目权限。</p> : null}
                {references.isSuccess && !files.length ? <p className="text-sm text-muted-foreground">在素材库选择“加入项目参考”后，可在这里查看图片、视频、音频和文本。</p> : null}
                {!references.isError &&
                    files.map((asset) => {
                        const Icon = asset.kind === "text" ? FileText : asset.kind === "audio" ? Music : asset.kind === "video" ? Film : ImageIcon;
                        const fallback = <Icon className="size-5" aria-hidden />;
                        return (
                            <div key={asset.id} className="flex items-center gap-2">
                                <button type="button" className="flex min-w-0 flex-1 items-center gap-3 rounded-lg p-2 text-left hover:bg-surface-active" aria-label={"预览 " + asset.title} onClick={() => setPreview(asset)}>
                                    <span className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-md bg-surface-active">
                                        {asset.kind === "image" || asset.kind === "video" ? (
                                            <CachedResourceImage alt="" storageKey={asset.data.storageKey} variant={asset.kind === "video" ? "poster" : "thumbnail"} className="size-full object-contain" fallback={fallback} />
                                        ) : (
                                            fallback
                                        )}
                                    </span>
                                    <span className="min-w-0">
                                        <span className="block truncate text-sm">{asset.title}</span>
                                        <span className="block truncate text-xs text-muted-foreground">
                                            {kinds[asset.kind]}
                                            {asset.kind === "text" ? " · " + asset.data.content.slice(0, 64) : ""}
                                        </span>
                                    </span>
                                </button>
                                <Button type="text" onClick={() => setUsage(asset)}>
                                    使用位置
                                </Button>
                            </div>
                        );
                    })}
                {references.hasNextPage ? (
                    <Button block loading={references.isFetchingNextPage} onClick={() => void references.fetchNextPage()}>
                        查看更多参考
                    </Button>
                ) : null}
            </div>
            {usage ? <MaterialUsageModal asset={usage} onClose={() => setUsage(undefined)} /> : null}
            {preview ? <ReferencePreview asset={preview} onClose={() => setPreview(undefined)} /> : null}
        </>
    );
}
