import { platformMaterialFileURL } from "@/services/api/platform-materials";
import type { SuiteMedia, SuiteSlot, SuiteSlotTarget } from "@/services/api/suite";

export function sameSuiteSlot(a: SuiteSlotTarget, b: SuiteSlotTarget) {
    return (
        a.project.ownerProduct === b.project.ownerProduct &&
        a.project.workspaceId === b.project.workspaceId &&
        a.project.projectId === b.project.projectId &&
        a.slotId === b.slotId &&
        (a.shotId || "") === (b.shotId || "") &&
        (a.episodeId || "") === (b.episodeId || "") &&
        (a.targetProductId || "") === (b.targetProductId || "")
    );
}
export function candidateSlot(slots: SuiteSlot[], target: SuiteSlotTarget) {
    return slots.find((slot) => sameSuiteSlot(slot.target, target) && (!target.targetSkuId || slot.skuIds?.includes(target.targetSkuId)));
}
export function SuiteCandidateMedia({ media, label }: { media: SuiteMedia; label: string }) {
    return (
        <figure className="my-2">
            <img className="h-32 w-full rounded-lg border border-border object-contain" src={platformMaterialFileURL(media.assetId, media.versionId, "preview")} alt={label} loading="lazy" />
            <figcaption className="mt-1 break-all text-xs text-muted-foreground">
                {label} · 图片版本 {media.versionId}
            </figcaption>
        </figure>
    );
}
