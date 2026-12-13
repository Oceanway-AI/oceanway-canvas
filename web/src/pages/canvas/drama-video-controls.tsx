import type { DramaEpisodeDetail, DramaModelChoice, DramaSegment, DramaSummary } from "@/services/api/drama";
import { dramaSegmentGenerationInput } from "@/services/drama-generation-input";
import { segmentTailWait } from "@/lib/drama/drama-format";
import { DramaModelPicker } from "@/pages/projects/drama-model-picker";
import { useDramaActionPreview } from "@/pages/projects/studio/action-preview";

// Bound videos use the production request. Standalone canvas videos keep the
// native mode picker, frame slots and their own estimate.
export function DramaVideoControls({
    summary,
    detail,
    segment,
    choice,
    onChange,
    dirty,
    refresh,
}: {
    summary: DramaSummary;
    detail: DramaEpisodeDetail;
    segment: DramaSegment;
    choice?: DramaModelChoice;
    onChange: (segment: DramaSegment, choice: DramaModelChoice) => void;
    dirty: boolean;
    refresh: () => void;
}) {
    const input = dirty ? null : dramaSegmentGenerationInput(summary.production.revision, detail.episode.id, detail.episode.revision, [segment], choice);
    const action = useDramaActionPreview(summary.project.id, "production:segment.generate", input, refresh);
    const price = action.preview?.allowed && action.preview.pricing.quotedPoints;
    const request = segment.request;
    const mode = request.operation === "reference_to_video" ? (request.tailFrameAsReference ? "多参考 · 开场参考" : "多参考") : request.operation === "image_to_video" ? "首帧" : request.operation === "text_to_video" ? "文生视频" : "";
    const hint = dirty ? "保存后估价" : segmentTailWait(segment) || action.blockingError || (price ? `预计 ${price} 积分` : "");
    return (
        <>
            <div className="min-w-0 flex-1">
                <DramaModelPicker capability="video" size="sm" value={choice || segment.videoModel} onChange={(value) => onChange(segment, value)} aspectRatio={summary.production.settings.aspectRatio} showPrice={false} adaptiveTrigger />
            </div>
            <span className="min-w-0 max-w-[48%] truncate text-xs" title={hint}>
                {[choice ? "本段换模型" : mode, hint].filter(Boolean).join(" · ")}
            </span>
        </>
    );
}
