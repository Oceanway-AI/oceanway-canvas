import { useMemo, useState } from "react";
import { Button, Input, Select } from "antd";
import { Box, ChevronDown, ImageOff, Images, MapPin, PanelLeftClose, PanelLeftOpen, Search, UserRound, Plus, LayoutGrid, List } from "lucide-react";
import { buildDramaAssetUsage, type DramaAssetUsage, type DramaAssetUsageKind } from "@/lib/drama/asset-usage";
import type { DramaCast, DramaEpisodeDetail, DramaSegment } from "@/services/api/drama";
import { MediaThumb } from "../drama-shared";
import { CanvasImagePreview } from "@/components/canvas/canvas-image-preview";

const groups = [
    { kind: "character", label: "角色", icon: UserRound },
    { kind: "scene", label: "场景", icon: MapPin },
    { kind: "prop", label: "道具", icon: Box },
    { kind: "image", label: "附加图片", icon: Images },
] as const;

export function episodeAssets(detail: Pick<DramaEpisodeDetail, "shots" | "segments">, castById: Map<string, DramaCast>) {
    const usage = buildDramaAssetUsage(detail, [...castById.values()]);
    const assets = new Map<string, DramaAssetUsage>();
    for (const asset of [...usage.segments.flatMap((segment) => segment.assets), ...usage.unassignedShots.flatMap((shot) => shot.assets)]) {
        const prior = assets.get(asset.key);
        assets.set(asset.key, { ...prior, ...asset, resourceId: asset.resourceId || prior?.resourceId });
    }
    return [...assets.values()];
}

export function EpisodeAssets({
    detail,
    castById,
    collapsed,
    onCollapse,
    onOpenAssets,
    currentSegment,
}: {
    detail: Pick<DramaEpisodeDetail, "shots" | "segments">;
    castById: Map<string, DramaCast>;
    collapsed: boolean;
    onCollapse: () => void;
    onOpenAssets: () => void;
    currentSegment?: DramaSegment;
}) {
    const [search, setSearch] = useState("");
    const [closed, setClosed] = useState<Set<DramaAssetUsageKind>>(() => new Set());
    const [kind, setKind] = useState<DramaAssetUsageKind | "all">("all");
    const [scope, setScope] = useState<"episode" | "segment">("episode");
    const [searchOpen, setSearchOpen] = useState(false);
    const [list, setList] = useState(false);
    const [preview, setPreview] = useState<{ resourceId: string; name: string }>();
    const assets = useMemo(() => episodeAssets(detail, castById), [detail, castById]);
    const currentKeys = useMemo(
        () => new Set(currentSegment ? episodeAssets({ shots: detail.shots.filter((shot) => currentSegment.shotIds.includes(shot.id)), segments: [currentSegment] }, castById).map((asset) => asset.key) : []),
        [detail, castById, currentSegment],
    );
    const filtered = assets.filter((asset) => (kind === "all" || asset.kind === kind) && (scope === "episode" || currentKeys.has(asset.key)) && asset.name.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
    return (
        <div className={`drama-episode-assets${collapsed ? " is-collapsed" : ""}`}>
            <header className="drama-episode-assets-head ep-assets-heading">
                <h2>作品资产</h2>
                <Button type="text" size="small" icon={<Plus />} aria-label="查看作品资产" title="查看作品资产" onClick={onOpenAssets} />
                <Button
                    type="text"
                    size="small"
                    icon={collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
                    aria-expanded={!collapsed}
                    aria-label={collapsed ? "展开本集资产" : "收起本集资产"}
                    title={collapsed ? "展开本集资产" : "收起本集资产"}
                    onClick={onCollapse}
                />
            </header>
            <div className="drama-episode-assets-content ep-assets-scroll">
                <div className="drama-episode-asset-filters video-asset-filters">
                    <Select size="small" variant="borderless" aria-label="资产类型" value={kind} onChange={setKind} options={[{ value: "all", label: "全部类型" }, ...groups.map((group) => ({ value: group.kind, label: group.label }))]} />
                    <Select
                        size="small"
                        variant="borderless"
                        aria-label="资产范围"
                        value={scope}
                        onChange={setScope}
                        options={[
                            { value: "episode", label: "全部片段" },
                            { value: "segment", label: "当前片段" },
                        ]}
                    />
                    <Button type="text" size="small" icon={<Search />} aria-label="搜索本集资产" title="搜索" aria-expanded={searchOpen} onClick={() => setSearchOpen((value) => !value)} />
                    <Button type="text" size="small" icon={list ? <LayoutGrid /> : <List />} aria-label={list ? "切换图片视图" : "切换列表视图"} title={list ? "图片视图" : "列表视图"} onClick={() => setList((value) => !value)} />
                </div>
                {searchOpen ? <Input size="small" autoFocus prefix={<Search className="size-3.5" />} aria-label="搜索资产名称" placeholder="搜索资产" value={search} onChange={(event) => setSearch(event.target.value)} allowClear /> : null}
                {groups.map(({ kind, label, icon: Icon }) => {
                    const items = filtered.filter((asset) => asset.kind === kind);
                    if (!items.length) return null;
                    const expanded = !closed.has(kind);
                    return (
                        <section className="drama-episode-asset-group ep-asset-group" key={kind} aria-label={`本集${label}`}>
                            <button
                                className="drama-episode-asset-heading video-asset-group-toggle"
                                type="button"
                                aria-expanded={expanded}
                                onClick={() =>
                                    setClosed((current) => {
                                        const next = new Set(current);
                                        expanded ? next.add(kind) : next.delete(kind);
                                        return next;
                                    })
                                }
                            >
                                <Icon className="size-3.5" />
                                <span>{label}</span>
                                <small>{items.length}</small>
                                <ChevronDown className="size-3.5" />
                            </button>
                            {expanded ? (
                                <div className={`drama-episode-asset-grid ep-asset-tiles${list ? " is-list" : ""}`}>
                                    {items.map((asset) => (
                                        <button
                                            type="button"
                                            className="drama-episode-asset-card video-asset-item"
                                            key={asset.key}
                                            aria-label={asset.resourceId ? `预览${asset.name}` : `${asset.name}暂无参考图`}
                                            title={asset.resourceId ? `预览${asset.name}` : "暂无参考图"}
                                            disabled={!asset.resourceId}
                                            onClick={() => asset.resourceId && setPreview({ resourceId: asset.resourceId, name: asset.name })}
                                        >
                                            <span className="drama-episode-asset-image video-asset-picture">
                                                <MediaThumb resourceId={asset.resourceId} alt={asset.name} fallback={<ImageOff className="size-5" />} />
                                            </span>
                                            <span className="drama-episode-asset-name video-asset-name">{asset.name}</span>
                                        </button>
                                    ))}
                                </div>
                            ) : null}
                        </section>
                    );
                })}
                {!filtered.length ? <p className="drama-episode-assets-empty">{search ? "没有匹配资产" : "本集暂无资产"}</p> : null}
            </div>
            {preview && <CanvasImagePreview storageKey={`resource:${preview.resourceId}`} alt={preview.name} onClose={() => setPreview(undefined)} />}
        </div>
    );
}
