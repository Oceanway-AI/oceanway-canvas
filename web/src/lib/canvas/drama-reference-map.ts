import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { DramaCast, DramaEpisodeDetail, DramaSegment, DramaSegmentReference } from "@/services/api/drama";

export function isDramaSegmentReference(node: CanvasNodeData | undefined, parent?: CanvasNodeData) {
    if (node?.type !== CanvasNodeType.Image || node.metadata?.dramaBinding) return false;
    if (node.metadata?.dramaPresentationKey?.startsWith("segment:")) return true;
    const ref = node.metadata?.dramaRef;
    const frame = parent?.metadata?.dramaRef;
    return ref?.kind === "cast" && parent?.type === CanvasNodeType.Frame && frame?.kind === "segment" && ref.projectId === frame.projectId;
}

export function canAdoptCanvasMedia(node: CanvasNodeData | undefined, parent?: CanvasNodeData) {
    if (!node || (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video)) return false;
    if (node.metadata?.dramaBinding || isDramaSegmentReference(node, parent) || node.metadata?.dramaPresentationKey) return false;
    const key = node.metadata?.storageKey;
    return Boolean(key?.startsWith("resource:") && key.length > "resource:".length && key !== "resource:" + node.metadata?.dramaRef?.baseResourceId);
}

export type SegmentLocation = { episodeId: string; episodeNumber: number; segment: DramaSegment };
export type CanvasReference = SegmentLocation & { node: CanvasNodeData; source?: CanvasNodeData; asset?: DramaCast; reference?: DramaSegmentReference; tail: boolean };
export function dramaReferenceMap(projectId: string, nodes: CanvasNodeData[], cast: readonly DramaCast[], details: DramaEpisodeDetail[]) {
    const assets = new Map(cast.map((item) => [item.id, item]));
    const sources = new Map<string, CanvasNodeData>();
    const frames = new Map<string, string>();
    const videos = new Map<string, CanvasNodeData>();
    const locations = new Map<string, SegmentLocation>();
    const uses = new Map<string, SegmentLocation[]>();
    const references = new Map<string, CanvasReference>();
    for (const detail of details) {
        for (const segment of detail.segments) {
            const location = { episodeId: detail.episode.id, episodeNumber: detail.episode.number, segment };
            locations.set(segment.id, location);
            for (const castId of new Set(segment.request.references.map((reference) => reference.castId))) {
                if (castId) {
                    const entries = uses.get(castId) || [];
                    entries.push(location);
                    uses.set(castId, entries);
                }
            }
        }
    }
    for (const node of nodes) {
        const ref = node.metadata?.dramaRef,
            binding = node.metadata?.dramaBinding;
        if (ref?.projectId !== projectId) continue;
        if (binding?.field === "imageResourceId" && binding.kind === "cast") sources.set(binding.id, node);
        if (node.type === CanvasNodeType.Frame && ref.kind === "segment") frames.set(node.id, ref.id);
        if (binding?.field === "videoResourceId" && binding.kind === "segment") videos.set(binding.id, node);
    }
    for (const node of nodes) {
        if (node.type !== CanvasNodeType.Image || !node.parentId || node.metadata?.dramaBinding) continue;
        const location = locations.get(frames.get(node.parentId) || "");
        if (!location) continue;
        const ref = node.metadata?.dramaRef;
        const key = node.metadata?.dramaPresentationKey;
        const castId = ref?.projectId === projectId && ref.kind === "cast" ? ref.id : undefined;
        const prefix = "segment:" + location.segment.id + ":";
        if (!castId && !key?.startsWith(prefix)) continue;
        const tail = key === prefix + "first-frame";
        const resourceId = node.metadata?.storageKey?.replace(/^resource:/, "");
        if (tail && (!resourceId || resourceId !== location.segment.request.firstFrameResourceId)) continue;
        const reference = tail ? undefined : location.segment.request.references.find((item) => (castId ? item.castId === castId : !item.castId && item.resourceId === resourceId));
        references.set(node.id, { ...location, node, tail, reference, asset: castId ? assets.get(castId) : undefined, source: castId ? sources.get(castId) : undefined });
    }
    return { assets, sources, frames, videos, locations, uses, references };
}
export type DramaReferenceMap = ReturnType<typeof dramaReferenceMap>;
