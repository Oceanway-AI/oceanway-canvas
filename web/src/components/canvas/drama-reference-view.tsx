import { createContext, useContext, useRef, useState } from "react";
import { Popover } from "antd";
import { Link2 } from "lucide-react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { SegmentLookSelect } from "@/components/drama/segment-look-select";
import { SegmentReferencePriority, SegmentReferenceSummary } from "@/components/drama/segment-reference-plan";
import { referenceStatus } from "@/lib/drama/reference-plan";
import { TakeReferenceImages } from "@/components/drama/take-reference-images";
import { referenceMissingReason } from "@/lib/drama/segment-looks";
import { DRAMA_CAST_KIND_LABEL, dramaCastDisplayName } from "@/lib/drama/drama-format";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import type { CanvasReference, DramaReferenceMap, SegmentLocation } from "@/lib/canvas/drama-reference-map";
import { listDramaTakes, type DramaEditBaseline, type DramaSegmentReferencePatch } from "@/services/api/drama";
import { saveDramaReferenceSelection } from "@/services/drama-edit-command";
import type { CanvasNodeData } from "@/types/canvas";

type View = { map: DramaReferenceMap; locate: (ids: string[]) => void; organizeSegment?: (frameId: string) => void };
export const DramaReferenceContext = createContext<View | undefined>(undefined);
export function useDramaReference(nodeId: string) {
    const view = useContext(DramaReferenceContext);
    return view?.map.references.get(nodeId);
}

export function DramaReferenceCard({ item }: { item: CanvasReference }) {
    const view = useContext(DramaReferenceContext);
    const { asset, reference, segment, source, tail } = item;
    const resourceId = tail ? segment.request.firstFrameResourceId : reference?.resourceId || asset?.imageResourceId;
    const status = tail ? "开场附图" : !reference ? "已移出本段参考" : referenceStatus(segment.request, reference);
    const reason = reference && !reference.sent ? referenceMissingReason(segment, asset, reference.resourceId) : "";
    const name = tail ? "上一段尾帧" : asset ? dramaCastDisplayName(asset) + (asset.kind === "character" && !asset.parentId ? " · 基础造型" : "") : reference?.name || "独立图片";
    return (
        <div className="flex h-full flex-col gap-1 overflow-hidden rounded-md border border-border bg-background p-2 text-xs">
            <strong className="truncate">{tail ? (segment.request.tailFrameAsReference ? "开场参考" : "首帧") : [reference?.label || "原参考", asset ? DRAMA_CAST_KIND_LABEL[asset.kind] : "图片"].join(" · ")}</strong>
            {resourceId ? (
                <CachedResourceImage storageKey={"resource:" + resourceId} variant="thumbnail" alt={name} className="min-h-0 w-full flex-1 rounded object-contain" fallback={<span>预览暂不可用</span>} />
            ) : (
                <span className="flex flex-1 items-center text-foreground/60">暂无图片</span>
            )}
            {source ? (
                <button
                    type="button"
                    data-canvas-no-zoom
                    className="truncate text-left underline"
                    title={"定位来源：" + name}
                    onPointerDown={(e) => e.stopPropagation()}
                    onMouseDown={(e) => e.stopPropagation()}
                    onClick={(e) => {
                        e.stopPropagation();
                        view?.locate([source.id]);
                    }}
                >
                    {name} · 定位源卡
                </button>
            ) : (
                <span className="truncate">{tail ? name : "独立图片 · " + name}</span>
            )}
            <small className="truncate" title={reason}>
                {status}
                {reason ? " · " + reason : ""}
            </small>
        </div>
    );
}

export function DramaSourceLines({ map, selected }: { map: DramaReferenceMap; selected: Set<string> }) {
    if (!selected.size) return null;
    return (
        <svg aria-hidden="true" width="1" height="1" className="pointer-events-none absolute left-0 top-0 overflow-visible" style={{ zIndex: "var(--z-node-active)" }}>
            {[...map.references.values()].map(({ node, source, reference, segment }) => {
                if (!source || !reference || !(selected.has(node.id) || (selected.has(source.id) && map.uses.get(reference.castId)?.length === 1) || selected.has(map.videos.get(segment.id)?.id || ""))) return null;
                const x = source.position.x + source.width,
                    y = source.position.y + source.height / 2;
                const endX = node.position.x,
                    endY = node.position.y + node.height / 2,
                    mid = (x + endX) / 2;
                return (
                    <g key={node.id} fill="none" stroke="var(--workspace-accent)">
                        <path d={`M ${x} ${y} C ${mid} ${y}, ${mid} ${endY}, ${endX} ${endY}`} strokeDasharray="6 4" strokeWidth={2} vectorEffect="non-scaling-stroke" />
                        <rect x={source.position.x} y={source.position.y} width={source.width} height={source.height} strokeWidth={2} vectorEffect="non-scaling-stroke" />
                        <rect x={endX} y={node.position.y} width={node.width} height={node.height} strokeWidth={2} vectorEffect="non-scaling-stroke" />
                    </g>
                );
            })}
        </svg>
    );
}

function VideoHistory({ projectId, node, location }: { projectId: string; node: CanvasNodeData; location: SegmentLocation }) {
    const history = useQuery({ queryKey: dramaKeys.takes(projectId, "video", location.segment.id), queryFn: ({ signal }) => listDramaTakes(projectId, location.segment.id, "video", signal), staleTime: 15000 });
    const resourceId = node.metadata?.storageKey?.replace(/^resource:/, "");
    const matches = history.data?.takes.filter((take) => take.resourceId === resourceId) || [];
    const id = node.metadata?.currentMediaVersionId;
    const take = matches.find((item) => id === "drama-take-" + item.id) || (!id || !id.startsWith("drama-take-") ? (matches.length === 1 ? matches[0] : matches.find((item) => item.current)) : undefined);
    return <TakeReferenceImages segment={location.segment} take={take} loading={history.isPending} failed={history.isError} />;
}

export function DramaReferenceInspector({ view, node, projectId, flush }: { view: View; node?: CanvasNodeData; projectId: string; flush: () => Promise<void> }) {
    const [busy, setBusy] = useState(false),
        pending = useRef(false);
    const [feedback, setFeedback] = useState("");
    const [open, setOpen] = useState(false);
    const client = useQueryClient();
    if (!node) return null;
    const { map, locate } = view;
    const item = map.references.get(node.id),
        binding = node.metadata?.dramaBinding;
    const asset = item?.asset || (binding?.kind === "cast" ? map.assets.get(binding.id) : undefined);
    const video = binding?.field === "videoResourceId" ? map.locations.get(binding.id) : undefined;
    if (!item && !asset && !video) return null;
    const save = async (patch: DramaSegmentReferencePatch & DramaEditBaseline) => {
        const location = item || video;
        if (!location || pending.current) return;
        pending.current = true;
        setBusy(true);
        setFeedback("");
        try {
            await flush();
            await saveDramaReferenceSelection(projectId, location.episodeId, location.segment.index, patch);
            await client.invalidateQueries({ queryKey: dramaKeys.episode(projectId, location.episodeId) });
            setFeedback(video ? "已保存本段参考" : "已保存本段造型");
        } catch (error) {
            setFeedback(error instanceof Error ? error.message : "本段参考保存失败");
        } finally {
            pending.current = false;
            setBusy(false);
        }
    };
    if (item) {
        if (!item.reference || asset?.kind !== "character") return null;
        return (
            <div className="grid gap-1 rounded-lg border-border bg-background text-xs shadow-sm has-[select]:border has-[select]:p-2 empty:hidden">
                <SegmentLookSelect cast={asset} items={map.assets} segment={item.segment} onSave={save} busy={busy} />
                {busy && <span role="status">正在保存本段造型…</span>}
                {feedback && <span role="status">{feedback}</span>}
            </div>
        );
    }
    const usages = asset ? map.uses.get(asset.id) || [] : [];
    const episodes = new Map<number, SegmentLocation[]>();
    for (const loc of usages) {
        const group = episodes.get(loc.episodeNumber) || [];
        group.push(loc);
        episodes.set(loc.episodeNumber, group);
    }
    const title = asset ? dramaCastDisplayName(asset) : "本段视频参考";
    const label = asset ? `使用位置（${usages.length}）` : "视频参考";
    const jump = (id: string) => {
        setOpen(false);
        locate([id]);
    };
    return (
        <Popover
            trigger="click"
            placement="bottomRight"
            open={open}
            onOpenChange={setOpen}
            title={title}
            content={
                open && (
                    <div role="region" aria-label={title + "的参考信息"} data-canvas-no-zoom data-canvas-wheel-scroll className="thin-scrollbar grid max-h-72 w-60 max-w-[75vw] gap-3 overflow-y-auto text-xs">
                        {asset &&
                            (usages.length ? (
                                [...episodes].map(([number, group]) => (
                                    <section key={number}>
                                        <div className="mb-1.5 text-foreground/60">第 {number} 集</div>
                                        <div className="flex flex-wrap gap-1">
                                            {group.map((loc) => {
                                                const target = [...map.references.values()].find((r) => r.segment.id === loc.segment.id && r.asset?.id === asset.id && r.reference)?.node || map.videos.get(loc.segment.id);
                                                return (
                                                    <button
                                                        key={loc.segment.id}
                                                        type="button"
                                                        disabled={!target}
                                                        aria-label={`第 ${number} 集 · 第 ${loc.segment.index + 1} 段`}
                                                        className="rounded border border-border px-2 py-1 hover:bg-surface-hover disabled:opacity-45"
                                                        onClick={() => target && jump(target.id)}
                                                    >
                                                        第 {loc.segment.index + 1} 段
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    </section>
                                ))
                            ) : (
                                <span>暂无剧情段选用此参考</span>
                            ))}
                        {video && (
                            <>
                                <SegmentReferenceSummary segment={video.segment} busy={busy} onSave={save} />
                                {video.segment.request.references.map((ref) => {
                                    const source = map.sources.get(ref.castId);
                                    const cast = map.assets.get(ref.castId);
                                    const name = cast ? dramaCastDisplayName(cast) : ref.name;
                                    return (
                                        <div className="grid gap-1 border-b border-border pb-1.5" key={ref.castId || ref.resourceId || ref.label} title={ref.sent ? "" : referenceMissingReason(video.segment, cast, ref.resourceId)}>
                                            {source ? (
                                                <button type="button" className="text-left underline" onClick={() => jump(source.id)}>
                                                    {name} ↗
                                                </button>
                                            ) : (
                                                <span>{name}</span>
                                            )}
                                            <SegmentReferencePriority segment={video.segment} reference={ref} busy={busy} onSave={save} />
                                        </div>
                                    );
                                })}
                                {(busy || feedback) && <span role="status">{busy ? "正在保存本段参考…" : feedback}</span>}
                                {node.metadata?.storageKey && <VideoHistory projectId={projectId} node={node} location={video} />}
                                {!node.metadata?.storageKey && !video.segment.request.references.length && !video.segment.request.firstFramePending && !video.segment.request.firstFrameResourceId && <span>本段尚无参考图</span>}
                            </>
                        )}
                    </div>
                )
            }
        >
            <button type="button" aria-expanded={open} className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-background px-2.5 py-1.5 text-xs shadow-sm hover:bg-surface-hover">
                <Link2 size={14} />
                {label}
            </button>
        </Popover>
    );
}
