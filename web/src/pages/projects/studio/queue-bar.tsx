import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp } from "./feedback-center";
import { useJobPages } from "./use-job-pages";
import { useState, useSyncExternalStore } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, Select } from "antd";
import { ChevronDown, ChevronRight, ChevronUp, Loader2 } from "lucide-react";

import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { subscribeTaskTicker, taskTickerSnapshot } from "@/lib/canvas/task-ticker";
import { cancelDramaJob, type DramaJob, type DramaJobFilter, type DramaSummary } from "@/services/api/drama";

import { useUserStore } from "@/stores/use-user-store";
import { jobCharge, jobStatus, queueCounts } from "./job-presentation";
import { formatDramaJobActivity, formatJobElapsed, formatJobTime, JOB_KIND_LABEL, JOB_STATUS_LABEL, JobDetailModal, JobStatusIcon } from "./job-detail";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { dramaFeedback } from "./command-feedback";

type QueueProps = {
    projectId: string;
    summary: DramaSummary;
    onJump: (job: DramaJob) => void;
    episodeId?: string;
    onEpisodeChange?: (episodeId?: string) => void;
};

export function QueueBar({ open: controlledOpen, onOpenChange, ...props }: QueueProps & { open?: boolean; onOpenChange?: (open: boolean) => void }) {
    const [localOpen, setLocalOpen] = useState(false);
    const open = controlledOpen ?? localOpen;
    const setOpen = (next: boolean) => (onOpenChange ? onOpenChange(next) : setLocalOpen(next));
    const { jobCounts } = props.summary;
    const { running, queued, dependency, held } = queueCounts(jobCounts);
    return (
        <div className="drama-queue">
            <div className="drama-queue-bar">
                <span>全剧</span>
                <span className={`drama-queue-stat ${running ? "is-run" : ""}`}>
                    {running ? <Loader2 className="size-3.5 animate-spin" /> : <span className="drama-dot opacity-40" />}运行中 <b>{running}</b>
                </span>
                <span className="drama-queue-stat">
                    排队 <b>{queued}</b>
                </span>
                {!!dependency && (
                    <span className="drama-queue-stat">
                        等待依赖 <b>{dependency}</b>
                    </span>
                )}
                {!!held && (
                    <span className="drama-queue-stat">
                        未放行 <b>{held}</b>
                    </span>
                )}
                <span className="drama-queue-stat">
                    已完成 <b>{jobCounts.succeeded || 0}</b>
                </span>
                {!!jobCounts.failed && (
                    <span className="drama-queue-stat is-err">
                        历史失败 <b>{jobCounts.failed}</b>
                    </span>
                )}
                <button type="button" className="drama-queue-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
                    {open ? <ChevronDown className="size-3.5" /> : <ChevronUp className="size-3.5" />}
                    {open ? "收起队列" : "执行队列"}
                </button>
            </div>
            {open && <QueuePanel {...props} />}
        </div>
    );
}

function QueuePanel({ projectId, summary, onJump, episodeId, onEpisodeChange }: QueueProps) {
    const { message, modal } = useDramaApp();
    const queryClient = useQueryClient();
    const [localEpisodeId, setLocalEpisodeId] = useState(episodeId);
    const selected = onEpisodeChange ? episodeId : localEpisodeId;
    const [filter, setFilter] = useState<DramaJobFilter>("all");
    const [detailJob, setDetailJob] = useState<DramaJob>();
    const { production } = summary;
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const jobsKey = dramaKeys.jobs(projectId);
    const { query: jobsQuery, jobs } = useJobPages(summary, filter, true, selected);
    const cancel = useMutation({
        mutationFn: async ({ job, revision }: { job: DramaJob; revision: number }) => {
            if (!platformIdentity) return cancelDramaJob(projectId, job.id);
            await submitDramaWorkspaceCommand(projectId, { operation: "job.cancel", id: job.id, input: { expectedProductionRevision: revision, expectedJobStatus: job.status, expectedTaskId: job.taskId || "" } });
            return undefined;
        },
        onSuccess: (updated, { job }) => {
            if (updated?.taskId) window.dispatchEvent(new CustomEvent("wallet:updated"));
            message.success({ key: `cancel-job:${job.id}`, content: "已撤出队列" });
        },
        onError: (error, { job }) => message.error({ key: `cancel-job:${job.id}`, content: `${job.label} · ${dramaFeedback(error, "撤出队列失败")}` }),
        onSettled: (_, __, { job }) => {
            void queryClient.invalidateQueries({ queryKey: jobsKey });
            void queryClient.invalidateQueries({ queryKey: dramaKeys.summary(projectId) });
            void queryClient.invalidateQueries({ queryKey: dramaKeys.resource(projectId, "job", job.id) });
            if (job.episodeId) void queryClient.invalidateQueries({ queryKey: dramaKeys.episode(projectId, job.episodeId) });
            if (job.kind === "cast_image") void queryClient.invalidateQueries({ queryKey: dramaKeys.cast(projectId) });
        },
    });
    const confirmCancel = (job: DramaJob) =>
        modal.confirm({
            title: "撤出这项任务？",
            content: job.label,
            okText: "撤出队列",
            cancelText: "返回",
            okButtonProps: { danger: true },
            centered: true,
            onOk: () => cancel.mutateAsync({ job, revision: production.revision }),
        });
    const episodeOptions = [{ value: "", label: "全剧任务" }, ...summary.episodes.map((episode) => ({ value: episode.id, label: `第 ${episode.number} 集 · ${episode.title}` }))];
    return (
        <>
            <div className="drama-queue-panel">
                <div className="drama-queue-filters flex-wrap" role="group" aria-label="队列筛选">
                    <Select size="small" className="w-40" aria-label="按集查看任务" value={selected || ""} options={episodeOptions} onChange={(id) => (onEpisodeChange ?? setLocalEpisodeId)(id || undefined)} />
                    {(
                        [
                            ["all", "全部任务"],
                            ["active", "执行与等待"],
                            ["failed", "历史失败"],
                            ["finished", "已结束"],
                        ] as const
                    ).map(([key, label]) => (
                        <button key={key} type="button" className="drama-filter" aria-pressed={filter === key} onClick={() => setFilter(key)}>
                            {label}
                        </button>
                    ))}
                    <span className="ml-auto drama-queue-hint">已显示 {jobs.length} 项 · 点击查看每次调用与重试</span>
                </div>
                <div className="drama-queue-list thin-scrollbar" role="list">
                    {jobs.map((job) => {
                        const status = jobStatus(job);
                        const wait = job.status === "queued" || status === "submitted" ? job.wait || job.taskStage : "";
                        const reason = status === "failed" || (status === "queued" && job.error && !wait) ? dramaFeedback(new Error(job.error), "任务执行失败，查看详情") : "";
                        return (
                            <div key={job.id} role="listitem" className="drama-job-row">
                                <button type="button" className={`drama-job is-${status}`} onClick={() => setDetailJob(job)}>
                                    <span className="drama-job-status">
                                        <JobStatusIcon status={status} />
                                        {JOB_STATUS_LABEL[status]}
                                    </span>
                                    <span className="drama-job-kind">{JOB_KIND_LABEL[job.kind] || job.kind}</span>
                                    <span className="drama-job-label" title={job.providerStage ? `${job.label} · ${job.providerStage}` : job.label}>
                                        {job.label}
                                        {!!job.autoRetry && (
                                            <span className="drama-job-progress">
                                                {" "}
                                                · {status === "failed" && job.autoRetry >= (job.retryLimit ?? 0) ? "重试已用尽" : "自动重试"} {job.autoRetry}/{job.retryLimit}
                                            </span>
                                        )}
                                        {status === "running" ? <span className="drama-job-progress"> · {formatDramaJobActivity(job)}</span> : null}
                                    </span>
                                    <span className={`drama-job-error ${reason ? "" : "is-wait"}`} title={reason || wait}>
                                        {reason || wait}
                                    </span>
                                    {status === "running" && job.startedAt ? <RunningJobTime startedAt={job.startedAt} /> : <span className="drama-job-time">{formatJobTime(job.finishedAt || job.createdAt)}</span>}
                                    <span className="drama-job-cost">{jobCharge(job, platformIdentity)}</span>
                                    <ChevronRight className="drama-job-chevron size-3.5" />
                                </button>
                                {job.cancelable ? (
                                    <Button size="small" type="text" className="drama-job-cancel" onClick={() => confirmCancel(job)}>
                                        撤出队列
                                    </Button>
                                ) : null}
                            </div>
                        );
                    })}
                    {jobsQuery.isError ? (
                        <div className="drama-queue-empty" role="alert">
                            任务状态读取失败，已显示的记录可能不是最新。
                            <Button size="small" onClick={() => void jobsQuery.refetch()}>
                                重新读取
                            </Button>
                        </div>
                    ) : jobsQuery.isLoading ? (
                        <DramaContentSkeleton kind="tasks" />
                    ) : !jobs.length ? (
                        <div className="drama-queue-empty">当前范围内没有符合条件的任务</div>
                    ) : null}
                    {jobsQuery.hasNextPage && !jobsQuery.isError && (
                        <div className="drama-queue-empty">
                            <Button size="small" loading={jobsQuery.isFetchingNextPage} onClick={() => void jobsQuery.fetchNextPage()}>
                                加载更早任务
                            </Button>
                        </div>
                    )}
                </div>
            </div>
            <JobDetailModal projectId={projectId} job={detailJob} onClose={() => setDetailJob(undefined)} onLocate={onJump} />
        </>
    );
}

function RunningJobTime({ startedAt }: { startedAt: string }) {
    const now = useSyncExternalStore(subscribeTaskTicker, taskTickerSnapshot, taskTickerSnapshot);
    return <span className="drama-job-time">{formatJobElapsed(startedAt, undefined, now)}</span>;
}
