import type { DramaEditBaseline, DramaReferenceImage, DramaReferencePlan, DramaSegment, DramaSegmentReference, DramaSegmentReferencePatch } from "@/services/api/drama";

export function referenceSummary(plan: DramaReferencePlan) {
    const attached = plan.references.filter((ref) => ref.sent).length;
    const text = plan.references.length - attached;
    const ready = Boolean(plan.firstFrameResourceId);
    const reserved = !ready && plan.firstFramePending;
    const used = attached + Number(ready || reserved);
    const counts = plan.modelMaxImages ? `图片位 ${used}/${plan.modelMaxImages}` : plan.operation === "text_to_video" ? "文生视频" : "图片位待核对";
    const summary = [counts, `附图 ${attached + Number(ready)}`, ready ? "含尾帧 1" : reserved ? "尾帧预留 1" : "", text && plan.operation ? `仅文字 ${text}` : ""].filter(Boolean).join(" · ");
    return { counts, summary, text, reserved };
}

export function referenceStatus(plan: DramaReferencePlan, ref: DramaSegmentReference) {
    return ref.sent ? "附图" : plan.operation ? "仅文字" : "未附图";
}

export function referenceUploads(refs: DramaSegmentReference[], ordered: boolean) {
    return refs.flatMap<DramaReferenceImage>((ref, index) => (!ref.castId && ref.resourceId ? [{ resourceId: ref.resourceId, name: ref.name, ...(ordered ? { position: index + 1 } : {}) }] : []));
}

// 编辑中的模型预演可来自另一份快照，删除时按资产身份匹配。
export function removeReference(segment: DramaSegment, target: DramaSegmentReference): DramaSegmentReferencePatch {
    const ordered = segment.referenceMode === "custom";
    const remaining = segment.request.references.filter((ref) => (target.castId ? ref.castId !== target.castId : ref.castId || ref.resourceId !== target.resourceId));
    if (!target.castId) return { referenceImages: referenceUploads(remaining, ordered) };
    // 只有被删除的卡片、上传图、保留的卡片依次出现时，上传图才会跨过保留的卡片。
    const refs = segment.request.references;
    const after = refs.findIndex((ref) => ref.castId === target.castId);
    const lastCast = refs.findLastIndex((ref) => ref.castId);
    const shiftUploads = ordered && refs.some((ref, i) => !ref.castId && i > after && i < lastCast);
    return { referenceCastIds: remaining.map((ref) => ref.castId).filter(Boolean), ...(shiftUploads ? { referenceImages: referenceUploads(remaining, true) } : {}) };
}

// 保留完整集合和造型 ID。先固定已经选中的图片，避免手调一项时把其他自动入选项挤掉。
export function prioritizeReference(segment: DramaSegment, target: DramaSegmentReference): DramaSegmentReferencePatch & DramaEditBaseline {
    const others = segment.request.references.filter((ref) => ref !== target);
    const ranked = segment.referenceMode === "custom" ? others : [...others.filter((ref) => ref.sent), ...others.filter((ref) => !ref.sent)];
    const ordered = target.sent ? [...ranked, target] : [target, ...ranked];
    const images = referenceUploads(ordered, true);
    return {
        referenceCastIds: ordered.map((ref) => ref.castId).filter(Boolean),
        ...(images.length ? { referenceImages: images } : {}),
        expectedSegmentId: segment.id,
        expectedRevision: segment.revision,
    };
}
