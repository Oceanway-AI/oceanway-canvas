import { formatDramaCredits } from "@/lib/drama/drama-format";
import { dramaSettledPoints } from "@/lib/drama/funds-display";
import type { DramaJob, DramaSummary } from "@/services/api/drama";

export function queueCounts(counts: DramaSummary["jobCounts"]) {
    const { running = 0, queued = 0, dependency = 0, held = 0 } = counts;
    // 待执行总数包含未放行和等待依赖，两类均不在当前调度队列中。
    return { running, queued: Math.max(0, queued - dependency - held), dependency, held };
}

export { jobStatus } from "@/lib/drama/job-status";

export function jobCharge(job: DramaJob, platformIdentity: boolean) {
    if (job.unattempted && !job.taskId && !job.attempt && !job.fundsState && job.settledPoints == null) return "尚未发起调用";
    if (!platformIdentity && job.costMicrocredits && !job.fundsState && job.settledPoints == null) return `${formatDramaCredits(job.costMicrocredits)} 积分`;
    return dramaSettledPoints(job.settledPoints, job.fundsState);
}

export function jobLocationLabel(job: DramaJob) {
    if (job.castId) return "查看资产";
    if (job.kind === "cast_image" || job.kind === "cast_extract") return "查看作品资产";
    if (!job.episodeId) return job.kind === "plan" || job.kind === "bible" ? "查看剧本" : undefined;
    if (job.kind === "render" || job.kind === "compose") return "查看成片";
    if (!job.shotId) return "查看本集";
    return ["segment_prompt", "segment_video", "prompt_candidate"].includes(job.kind) ? "查看片段" : "查看镜头";
}
