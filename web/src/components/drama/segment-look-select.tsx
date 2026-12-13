import type { DramaCast, DramaSegment, DramaEditBaseline, DramaSegmentReferencePatch } from "@/services/api/drama";
import { compareDramaLooks, segmentLookPatch } from "@/lib/drama/segment-looks";

export function SegmentLookSelect({ cast, items, segment, busy, onSave }: { cast: DramaCast; items: ReadonlyMap<string, DramaCast>; segment: DramaSegment; busy: boolean; onSave: (patch: DramaSegmentReferencePatch & DramaEditBaseline) => void }) {
    if (cast.kind !== "character") return null;
    const family = [...items.values()].filter((item) => item.kind === "character" && (item.parentId || item.id) === (cast.parentId || cast.id)).sort((a, b) => compareDramaLooks(a, b, items));
    if (family.length < 2) return null;
    return (
        <label className="flex items-center gap-2 text-xs" data-canvas-no-zoom>
            用于本段
            <select
                className="min-w-0 rounded border border-border bg-background px-1 py-1 text-foreground"
                disabled={busy}
                value={cast.id}
                onChange={(event) => {
                    const next = items.get(event.target.value);
                    if (next && next.id !== cast.id) onSave(segmentLookPatch(segment, cast, next));
                }}
            >
                {family.map((item) => (
                    <option key={item.id} value={item.id} disabled={item.id !== cast.id && segment.request.references.some((ref) => ref.castId === item.id)}>
                        {item.parentId ? item.lookName || item.name : "基础造型"}
                    </option>
                ))}
            </select>
        </label>
    );
}
