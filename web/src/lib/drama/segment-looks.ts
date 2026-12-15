import type { DramaCast, DramaSegment } from "@/services/api/drama";

export function compareDramaLooks(a: DramaCast, b: DramaCast, byId: ReadonlyMap<string, DramaCast>) {
    const familyA = byId.get(a.parentId || a.id) || a;
    const familyB = byId.get(b.parentId || b.id) || b;
    return familyA.position - familyB.position || familyA.id.localeCompare(familyB.id) || Number(Boolean(a.parentId)) - Number(Boolean(b.parentId)) || a.position - b.position || a.id.localeCompare(b.id);
}

export function segmentLookPatch(segment: DramaSegment, from: DramaCast, to: DramaCast) {
    if (from.kind !== "character" || to.kind !== "character" || (from.parentId || from.id) !== (to.parentId || to.id)) throw new Error("请选择同一角色的造型");
    const ids = segment.request.references.map((item) => item.castId).filter(Boolean);
    if (!ids.includes(from.id)) throw new Error("本段参考已变化，请重新选择");
    return { referenceCastIds: [...new Set(ids.map((id) => (id === from.id ? to.id : id)))], expectedRevision: segment.revision, expectedSegmentId: segment.id };
}

export function referenceMissingReason(segment: DramaSegment, cast: DramaCast | undefined, resourceId?: string) {
    if (cast?.imageStatus === "failed") return "参考图生成失败";
    if (cast?.imageStatus === "queued" || cast?.imageStatus === "running") return "参考图生成中";
    if (cast ? !cast.imageResourceId || cast.imageStatus !== "ready" : !resourceId) return "参考图未生成";
    if (!segment.request.operation) return "本段暂不能生成";
    if (segment.request.operation === "image_to_video" && segment.request.referenceCapacity === 0) return "首帧模式仅使用上一段尾帧";
    if (segment.request.operation === "text_to_video") return "模型按文生视频生成，不收参考图";
    return segment.request.referenceLimited ? "超出每段参考图上限" : "超出模型参考图上限";
}
