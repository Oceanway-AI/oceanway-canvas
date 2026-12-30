import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, Popconfirm, Tag } from "antd";
import { FileText, Image as ImageIcon, Music2, Plus, Video } from "lucide-react";
import { Link } from "react-router";

import { MaterialUsageModal } from "@/components/assets/material-usage";
import { AssetLibraryPickerModal, type AssetLibraryPickerItem } from "@/components/assets/asset-library-picker-modal";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { CollectionGrid } from "@/components/layout/workspace-page";
import { WorkspaceState } from "@/components/layout/workspace-state";
import { ASSET_CATEGORY_LABELS, normalizeAssetCategory } from "@/lib/asset-category";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { linkProjectAsset, unlinkProjectAsset, type ProjectAsset } from "@/services/api/projects";
import { saveProjectReference } from "@/services/project-reference-write";
import { materialSyncLabel } from "@/lib/material-usage";
import type { MaterialSync } from "@/services/api/workspace-projects";
import { workspaceProjectScope } from "./project-presentation";

export function ProjectMaterials({ materialSync, materials, projectId, editable, onChanged, scope }: { materialSync?: MaterialSync; materials: ProjectAsset[]; projectId: string; editable: boolean; onChanged: () => Promise<void>; scope: string }) {
    const client = useQueryClient();
    const [usage, setUsage] = useState<ProjectAsset>();
    const refresh = async () => {
        if (scope !== workspaceProjectScope()) return;
        void client.invalidateQueries({ queryKey: ["material-usage", scope] });
        void client.invalidateQueries({ queryKey: ["asset-library"] });
        void client.invalidateQueries({ queryKey: ["project-files", scope] });
        void client.invalidateQueries({ queryKey: ["asset-picker"] });
        await onChanged();
    };
    const [pickerOpen, setPickerOpen] = useState(false);
    const remove = useMutation({
        mutationFn: async (assetId: string) => {
            const session = captureUserSession();
            assertCurrentUserSession(session);
            if (scope !== workspaceProjectScope()) throw new DOMException("项目空间已切换", "AbortError");
            await saveProjectReference(scope, session, projectId, assetId, false, () => unlinkProjectAsset(projectId, assetId, session.signal));
            assertCurrentUserSession(session);
        },
        onSuccess: refresh,
    });
    const addMaterial = async (ids: string[], items: AssetLibraryPickerItem[] = []) => {
        const session = captureUserSession();
        assertCurrentUserSession(session);
        if (scope !== workspaceProjectScope()) throw new DOMException("项目空间已切换", "AbortError");
        const item = ids.length === 1 ? items.find((entry) => entry.id === ids[0]) : undefined;
        if (!item?.remoteAssetId || item.archived || item.disabledReason) throw new Error("请选择一项可用的素材");
        await saveProjectReference(scope, session, projectId, item.remoteAssetId, true, () =>
            linkProjectAsset(projectId, { assetId: item.remoteAssetId!, category: normalizeAssetCategory(item.category), title: item.title, source: "uploaded" }, session.signal),
        );
        assertCurrentUserSession(session);
        if (scope !== workspaceProjectScope()) return;
        setPickerOpen(false);
        await refresh();
    };
    return (
        <section aria-label="项目素材">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                <p className="text-sm text-muted-foreground">
                    项目引用的素材保留原文件，可用于画布创作。
                    {materialSync && <span role="status">{materialSyncLabel(materialSync)}</span>}
                    {materialSync && materialSync !== "synced" && (
                        <Button type="link" size="small" onClick={() => void onChanged()}>
                            刷新状态
                        </Button>
                    )}
                </p>
                <div className="flex items-center gap-3">
                    <Link to="/assets" className="text-sm text-muted-foreground hover:text-foreground hover:underline">
                        查看素材库
                    </Link>
                    {editable ? (
                        <Button icon={<Plus className="size-4" />} onClick={() => setPickerOpen(true)}>
                            添加项目素材
                        </Button>
                    ) : null}
                </div>
            </div>
            {remove.error ? (
                <p role="alert" className="mb-3 text-sm text-destructive">
                    {remove.error.message}
                </p>
            ) : null}
            {materials.length ? (
                <CollectionGrid>
                    {materials.map((asset) => {
                        const representation =
                            asset.character?.representations.find((r) => r.role === "turnaround_sheet") || asset.character?.representations.find((r) => r.role === "primary") || asset.character?.representations.find((r) => r.role === "front");
                        const imageKey = representation?.resourceId ? "resource:" + representation.resourceId : asset.storageKey;
                        const Icon = asset.mediaType === "image" ? ImageIcon : asset.mediaType === "video" ? Video : asset.mediaType === "audio" ? Music2 : FileText;
                        const fallback = <Icon className="size-8 text-muted-foreground" aria-hidden />;
                        return (
                            <article key={asset.id} className="overflow-hidden rounded-[var(--r-lg)] border border-border bg-surface" data-material-id={asset.id}>
                                <div className="flex aspect-video items-center justify-center overflow-hidden bg-surface-active">
                                    {imageKey && (asset.mediaType === "image" || asset.mediaType === "video" || asset.mediaType === "entity") ? (
                                        <CachedResourceImage storageKey={imageKey} variant={asset.mediaType === "video" ? "poster" : "thumbnail"} className="h-full w-full object-contain" alt={asset.title} fallback={fallback} />
                                    ) : asset.previewText ? (
                                        <p className="line-clamp-4 whitespace-pre-wrap px-4 text-sm text-muted-foreground">{asset.previewText}</p>
                                    ) : (
                                        fallback
                                    )}
                                </div>
                                <div className="p-4">
                                    <h2 className="mb-2 truncate font-medium" title={asset.title}>
                                        {asset.title}
                                    </h2>
                                    <div className="flex flex-wrap items-center gap-1">
                                        <Tag>{ASSET_CATEGORY_LABELS[normalizeAssetCategory(asset.category)]}</Tag>
                                        <Button type="text" size="small" onClick={() => setUsage(asset)}>
                                            使用位置
                                        </Button>
                                        {editable ? (
                                            <Popconfirm title="将此素材移出项目？" description="素材库中的文件会保留。" okText="移出项目" cancelText="取消" onConfirm={() => remove.mutate(asset.id)}>
                                                <Button type="text" loading={remove.isPending && remove.variables === asset.id} disabled={remove.isPending && remove.variables !== asset.id}>
                                                    移出项目
                                                </Button>
                                            </Popconfirm>
                                        ) : null}
                                    </div>
                                </div>
                            </article>
                        );
                    })}
                </CollectionGrid>
            ) : (
                <WorkspaceState compact title="还没有项目素材" description={editable ? "从素材库选择已有素材，加入当前项目。" : "该项目引用的素材会显示在这里。"} />
            )}
            {usage ? <MaterialUsageModal asset={usage} onClose={() => setUsage(undefined)} /> : null}
            {pickerOpen ? (
                <AssetLibraryPickerModal
                    open
                    remoteLibrary
                    fileSelection
                    acceptRemoteItems
                    allowCharacters
                    multiple={false}
                    mediaKinds={["image", "video", "audio", "text"]}
                    items={[]}
                    categoryLabels={ASSET_CATEGORY_LABELS}
                    title="添加项目素材"
                    eyebrow="项目素材"
                    confirmLabel={() => "添加到项目"}
                    footerNote="加入项目参考后，可在专业工作台选择角色和镜头使用的素材。"
                    remoteItemDisabledReason={(asset) => (materials.some((item) => item.id === asset.id) ? "已在当前项目中" : undefined)}
                    onClose={() => setPickerOpen(false)}
                    onConfirm={addMaterial}
                />
            ) : null}
        </section>
    );
}
