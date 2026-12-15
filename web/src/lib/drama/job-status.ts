import type { DramaJob } from "@/services/api/drama";

// 各视图共用作业的实际执行阶段。提交后等待领取的任务尚未开始生成。
export function jobStatus(job: DramaJob) {
    if (job.status === "queued") {
        if ("queueState" in job && (job.queueState === "held" || job.queueState === "dependency")) return job.queueState;
        return "queued";
    }
    if (job.status === "running" && job.cancelable) return "submitted";
    return job.status;
}

export function waitingJobLabel(job?: DramaJob) {
    const phase = job && jobStatus(job);
    if (phase === "held") return "未放行";
    if (phase === "dependency") return "等待依赖";
    if (phase === "submitted") return "已提交";
    return job?.autoRetry ? "等待重试" : "排队中";
}
