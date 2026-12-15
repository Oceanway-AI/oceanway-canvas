import { prioritizeReference, referenceStatus, referenceSummary } from "@/lib/drama/reference-plan";
import type { DramaEditBaseline, DramaSegment, DramaSegmentReference, DramaSegmentReferencePatch } from "@/services/api/drama";

type Controls = { segment: DramaSegment; busy: boolean; onSave: (patch: DramaSegmentReferencePatch & DramaEditBaseline) => void };

export function SegmentReferenceSummary({ segment, busy, onSave }: Controls) {
    const { request } = segment;
    return (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
            <span>{referenceSummary(request).summary}</span>
            {segment.referenceMode === "custom" ? (
                <button type="button" className="underline disabled:opacity-50" disabled={busy} onClick={() => onSave({ autoReferences: true, expectedRevision: segment.revision, expectedSegmentId: segment.id })}>
                    恢复自动参考
                </button>
            ) : (
                <span className="text-foreground/65" title="优先保留正文已引用的图片，再选主角和说话角色、场景、动作道具及其他素材">
                    自动分配{request.referenceLimited ? ` · 每段限 ${request.referenceCapacity} 张` : ""}
                </span>
            )}
        </div>
    );
}

export function SegmentReferencePriority({ segment, reference, busy, onSave }: Controls & { reference: DramaSegmentReference }) {
    const { request } = segment;
    const status = referenceStatus(request, reference);
    const canSwitch = request.referenceCapacity > 0 && reference.resourceId && request.references.some((ref) => !ref.sent && ref.resourceId);
    const action = reference.sent ? "降低优先级" : "优先附图";
    return (
        <span className="flex flex-wrap items-center justify-between gap-1 text-xs">
            <span className={reference.sent ? "text-foreground" : "text-foreground/65"}>{status}</span>
            {canSwitch && (
                <button
                    type="button"
                    className="rounded px-1 underline hover:bg-surface-hover disabled:opacity-50"
                    disabled={busy}
                    title={reference.sent ? "移到末尾，让其他图片优先入选" : "移到首位，超出上限的图片改用文字设定"}
                    aria-label={action + " " + reference.name}
                    onClick={() => onSave(prioritizeReference(segment, reference))}
                >
                    {action}
                </button>
            )}
        </span>
    );
}
