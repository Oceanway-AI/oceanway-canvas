import { ChevronRight, ListChecks } from "lucide-react";
import { jobStatus } from "@/lib/drama/job-status";
import type { DramaJob } from "@/services/api/drama";
import { dramaFeedback } from "../studio/command-feedback";
import { formatDramaJobActivity, formatJobTime, JOB_KIND_LABEL, JOB_STATUS_LABEL, JobStatusIcon } from "../studio/job-detail";
import type { useOverviewJobs } from "../studio/use-job-pages";
import "@/components/drama/oceanway-loader.css";

export type EpisodeJobProps = { feed: ReturnType<typeof useOverviewJobs>; onJob: (job: DramaJob) => void };

function JobRow({ job, onJob }: { job: DramaJob; onJob: EpisodeJobProps["onJob"] }) {
    const status = jobStatus(job);
    const waiting = job.status === "queued" || status === "submitted";
    const retry = job.autoRetry ? `自动重试 ${job.autoRetry}/${job.retryLimit ?? "—"}` : "";
    const stage = waiting ? job.wait || job.taskStage : status === "running" && (job.providerStage || job.taskStage || job.textChars) ? formatDramaJobActivity(job) : "";
    const reason = status === "failed" || (waiting && !stage && job.error) ? dramaFeedback(new Error(job.error), "任务执行失败，查看详情") : stage;
    const note = [retry, reason].filter(Boolean).join(" · ");
    const stamp = job.finishedAt || job.updatedAt || job.createdAt;
    return (
        <button type="button" className={`episode-job is-${status}`} onClick={() => onJob(job)}>
            <span className="episode-job-phase" key={status}>
                {status === "running" ? <span className="oceanway-loader" aria-hidden="true" /> : <JobStatusIcon status={status} />}
                {JOB_STATUS_LABEL[status]}
            </span>
            <span className="episode-job-text">
                <span>{job.label || JOB_KIND_LABEL[job.kind]}</span>
                {note && <span className="episode-job-note">{note}</span>}
            </span>
            {stamp && <time dateTime={stamp}>{formatJobTime(stamp)}</time>}
            <ChevronRight size={14} aria-hidden="true" />
        </button>
    );
}

export function EpisodeJobs({ feed, episodeId, onJob }: EpisodeJobProps & { episodeId?: string }) {
    const jobs = episodeId ? (feed.perEpisode.get(episodeId) ?? []) : feed.ordered;
    const name = episodeId ? "本集任务" : "全剧任务";
    const active = jobs.filter((job) => job.status === "running" || job.status === "queued").length;
    return (
        <section className="episode-jobs" aria-label={name}>
            <div className="episode-jobs-heading">
                <ListChecks size={15} aria-hidden="true" />
                <strong>{name}</strong>
                <span>{jobs.length}</span>
                <span role="status" className="episode-jobs-refresh">
                    {feed.stale ? (jobs.length ? "更新中断，显示上次记录" : "暂时无法读取任务") : active && feed.updatedAt ? `更新于 ${formatJobTime(new Date(feed.updatedAt).toISOString())}` : null}
                </span>
            </div>
            <div className="episode-job-scroll thin-scrollbar">
                {jobs.map((job) => (
                    <JobRow key={job.id} job={job} onJob={onJob} />
                ))}
                {!jobs.length && !feed.stale && <p>{feed.loading ? "正在读取任务" : feed.earlier ? "最近记录中暂无本集任务" : episodeId ? "本集暂无提交记录" : "暂无提交记录"}</p>}
                {feed.earlier && (
                    <button type="button" className="episode-jobs-earlier" disabled={feed.fetching} onClick={feed.earlier}>
                        读取更早任务
                    </button>
                )}
            </div>
        </section>
    );
}
