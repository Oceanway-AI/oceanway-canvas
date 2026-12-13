import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp } from "./feedback-center";
import { useMemo, useState, useSyncExternalStore } from "react";
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Button } from "antd";
import { ChevronDown, ChevronRight, ChevronUp, Loader2 } from "lucide-react";

import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { subscribeTaskTicker, taskTickerSnapshot } from "@/lib/canvas/task-ticker";
import { cancelDramaJob, listDramaJobs, type DramaJob, type DramaJobFilter, type DramaSummary } from "@/services/api/drama";

import { formatCredits } from "../drama-shared";
import { useDramaRunBudget } from "./run-budget";
import { useUserStore } from "@/stores/use-user-store";
import { dramaSettledPoints } from "@/lib/drama/funds-display";
import { formatDramaJobActivity, formatJobElapsed, formatJobTime, JOB_KIND_LABEL, JOB_STATUS_LABEL, JobDetailModal, JobStatusIcon } from "./job-detail";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { dramaFeedback } from "./command-feedback";

export function QueueBar({ projectId, summary, onJump, open: controlledOpen, onOpenChange }: { projectId: string; summary: DramaSummary; onJump: (job: DramaJob) => void; open?: boolean; onOpenChange?: (open: boolean) => void }) {
    const { message, modal } = useDramaApp();
    const queryClient = useQueryClient();
    const [localOpen, setLocalOpen] = useState(false);
    const open = controlledOpen ?? localOpen;
    const setOpen = (next: boolean) => (onOpenChange ? onOpenChange(next) : setLocalOpen(next));
    const [filter, setFilter] = useState<DramaJobFilter>("all");
    const [detailJob, setDetailJob] = useState<DramaJob>();
    const { jobCounts, production } = summary;
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const runBudget = useDramaRunBudget(projectId, production.runBudgetMaxPoints);
    const jobsKey = dramaKeys.jobs(projectId);
    const jobsQuery = useInfiniteQuery({
        queryKey: [...jobsKey, filter],
        queryFn: ({ signal, pageParam }) => listDramaJobs(projectId, { limit: 60, status: filter, cursor: pageParam }, signal),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: (lastPage) => lastPage.nextCursor,
        enabled: open,
        refetchInterval: ({ state: { data } }) => {
            if (!open) return false;
            if (jobCounts.running || data?.pages.some((page) => page.jobs.some((job) => job.status === "running")) || (jobCounts.queued && production.status === "running")) return 3_000;
            return jobCounts.queued || data?.pages.some((page) => page.jobs.some((job) => job.status === "queued")) ? 12_000 : false;
        },
    });
    const jobs = useMemo(() => jobsQuery.data?.pages.flatMap((page) => page.jobs) || [], [jobsQuery.data]);
    const cancel = useMutation({
        mutationFn: async ({ job, revision }: { job: DramaJob; revision: number }) => {
            if (!platformIdentity) return cancelDramaJob(projectId, job.id);
            await submitDramaWorkspaceCommand(projectId, { operation: "job.cancel", id: job.id, input: { expectedProductionRevision: revision, expectedJobStatus: job.status, expectedTaskId: job.taskId || "" } });
            return undefined;
        },
        onSuccess: (updated) => {
            if (updated?.taskId) window.dispatchEvent(new CustomEvent("wallet:updated"));
            message.success("已撤出队列");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "撤出队列失败"),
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
    const budget = production.budgetMicrocredits;
    const held = production.heldMicrocredits || 0;
    // 预算进度与后端预算判断同一口径：已扣费加未结算订单的冻结额。
    const committed = production.spentMicrocredits + held;
    const usage = budget ? Math.min(1, committed / budget) : 0;
    return (
        <div className="drama-queue">
            <div className="drama-queue-bar">
                <span className={`drama-queue-stat ${(jobCounts.running || 0) > 0 ? "is-run" : ""}`}>
                    {(jobCounts.running || 0) > 0 ? <Loader2 className="size-3.5 animate-spin" /> : <span className="drama-dot opacity-40" />}运行中 <b>{jobCounts.running || 0}</b>
                </span>
                <span className="drama-queue-stat">
                    排队 <b>{jobCounts.queued || 0}</b>
                </span>
                <span className="drama-queue-stat">
                    已完成任务 <b>{jobCounts.succeeded || 0}</b>
                </span>
                {!!jobCounts.failed && (
                    <span className="drama-queue-stat is-err">
                        失败任务 <b>{jobCounts.failed}</b>
                    </span>
                )}
                <span className="drama-queue-budget">
                    {runBudget ??
                        (platformIdentity ? (
                            "未绑定整剧预算，暂不可生成"
                        ) : (
                            <>
                                {budget ? (
                                    <span className="drama-queue-meter">
                                        <span className={usage >= 0.9 ? "is-warn" : ""} style={{ width: `${Math.max(usage * 100, committed ? 3 : 0)}%` }} />
                                    </span>
                                ) : null}
                                已用 <b>{formatCredits(production.spentMicrocredits)}</b>
                                {held > 0 ? <> · 冻结 {formatCredits(held)}</> : null}
                                {platformIdentity ? " · 未绑定整剧预算，暂不可生成" : budget ? <> / {formatCredits(budget)} 积分</> : " 积分 · 不限预算"}
                            </>
                        ))}
                </span>
                <button type="button" className="drama-queue-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
                    {open ? <ChevronDown className="size-3.5" /> : <ChevronUp className="size-3.5" />}
                    {open ? "收起队列" : "执行队列"}
                </button>
            </div>
            {open ? (
                <div className="drama-queue-panel">
                    <div className="drama-queue-filters" role="tablist" aria-label="队列筛选">
                        {(
                            [
                                ["all", "全部任务"],
                                ["active", "进行中"],
                                ["failed", "失败"],
                                ["finished", "已结束"],
                            ] as const
                        ).map(([key, label]) => (
                            <button key={key} type="button" role="tab" className="drama-filter" aria-pressed={filter === key} aria-selected={filter === key} onClick={() => setFilter(key)}>
                                {label}
                            </button>
                        ))}
                        <span className="ml-auto drama-queue-hint">已显示 {jobs.length} 项 · 点击查看每次调用与重试</span>
                    </div>
                    <div className="drama-queue-list thin-scrollbar" role="list">
                        {jobs.map((job) => {
                            const status = job.cancelable ? "queued" : job.status;
                            const wait = status === "queued" ? job.wait || job.taskStage : undefined;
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
                                        {status === "failed" || (job.error && status === "queued") ? (
                                            <span className="drama-job-error" title={job.error}>
                                                {job.error ? dramaFeedback(new Error(job.error), "任务执行失败，查看详情") : "任务执行失败，查看详情"}
                                            </span>
                                        ) : (
                                            <span className="drama-job-error is-wait" title={wait}>
                                                {wait}
                                            </span>
                                        )}
                                        {status === "running" && job.startedAt ? <RunningJobTime startedAt={job.startedAt} /> : <span className="drama-job-time">{formatJobTime(job.finishedAt || job.createdAt)}</span>}
                                        <span className="drama-job-cost">{platformIdentity ? dramaSettledPoints(job.settledPoints, job.fundsState) : job.costMicrocredits ? `${formatCredits(job.costMicrocredits)} 积分` : ""}</span>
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
                            <div className="drama-queue-empty">{filter === "active" ? "当前没有进行中的任务" : filter === "failed" ? "当前没有失败任务" : filter === "finished" ? "还没有已结束的任务" : "还没有制作任务"}</div>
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
            ) : null}
            <JobDetailModal projectId={projectId} job={detailJob} onClose={() => setDetailJob(undefined)} onLocate={onJump} />
        </div>
    );
}

function RunningJobTime({ startedAt }: { startedAt: string }) {
    const now = useSyncExternalStore(subscribeTaskTicker, taskTickerSnapshot, taskTickerSnapshot);
    return <span className="drama-job-time">{formatJobElapsed(startedAt, undefined, now)}</span>;
}
