import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp } from "./feedback-center";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { Button } from "antd";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AlertCircle, CheckCircle2, Clock3, Copy, Crosshair, Loader2, XCircle } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { getDramaJob, reconcileOriginalDramaMedia, type DramaJob, type DramaJobAttempt, type DramaJobTask } from "@/services/api/drama";

import { MediaThumb, useResourceMediaUrl } from "../drama-shared";
import { dramaFundsState, dramaSettledPoints } from "@/lib/drama/funds-display";
import { useUserStore } from "@/stores/use-user-store";
import { jobCharge, jobLocationLabel, jobStatus } from "./job-presentation";
import { dramaFeedback } from "./command-feedback";

const FAILURE_STAGE_LABEL: Record<string, string> = {
    submission: "提交模型请求",
    generation: "模型生成",
    failed_after_dispatch: "模型请求发出后",
    failed_before_dispatch: "模型请求发出前",
    input_preparation: "准备参考素材",
    input_preparation_failed: "准备参考素材",
    admission: "请求检查",
    admission_rejected: "平台未受理",
    dispatch: "派发请求",
    result_capture: "获取生成结果",
    archive: "保存生成结果",
    unknown: "原回执未说明",
};

export const JOB_KIND_LABEL: Record<DramaJob["kind"], string> = {
    bible: "作品圣经",
    plan: "分集规划",
    cast_image: "参考图",
    cast_extract: "补全新设定",
    script: "剧本与分镜",
    segment_prompt: "段视频提示词",
    prompt_candidate: "提示词候选",
    segment_video: "段视频",
    render: "合成成片",
    compose: "手动合成成片",
};

export const JOB_STATUS_LABEL: Record<string, string> = {
    queued: "排队中",
    dependency: "等待依赖",
    held: "未放行",
    submitted: "已提交",
    running: "执行中",
    succeeded: "已完成",
    failed: "失败",
    canceled: "已取消",
    cancelled: "已取消",
    rejected: "提交被拒绝",
    auto_rewrite: "输出校验未通过，已排队重写",
};

export function JobStatusIcon({ status }: { status: string }) {
    if (status === "running") return <Loader2 className="size-3.5 animate-spin text-[var(--workspace-accent)]" />;
    if (status === "succeeded") return <CheckCircle2 className="size-3.5 text-[var(--status-success)]" />;
    if (status === "failed" || status === "rejected") return <XCircle className="size-3.5 text-[var(--status-error)]" />;
    if (status === "canceled" || status === "cancelled") return <XCircle className="size-3.5 opacity-35" />;
    return <Clock3 className="size-3.5 opacity-50" />;
}

export function formatJobTime(value?: string) {
    if (!value) return "—";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    const today = new Date();
    const sameDay = date.toDateString() === today.toDateString();
    return date.toLocaleString("zh-CN", sameDay ? { hour: "2-digit", minute: "2-digit", second: "2-digit" } : { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

export function formatJobElapsed(start?: string, end?: string, now = Date.now()) {
    if (!start) return "—";
    const startedAt = new Date(start).getTime();
    const finishedAt = end ? new Date(end).getTime() : now;
    const ms = finishedAt - startedAt;
    if (!Number.isFinite(ms) || ms < 0) return "—";
    const seconds = Math.floor(ms / 1000);
    return seconds >= 60 ? `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒` : `${seconds} 秒`;
}

function formatActivityStage(stage?: string) {
    switch (stage) {
        case "后端接管任务":
            return "正在准备";
        case "调用生成模型":
            return "模型正在思考";
        case "作品创作中":
        case "上游生成中":
            return "正在生成";
        default:
            return stage || "处理中";
    }
}

function formatTextChars(chars?: number) {
    return chars ? `已输出约 ${chars.toLocaleString("zh-CN")} 字` : "";
}

export function formatDramaJobActivity(job: DramaJob) {
    return formatTextChars(job.textChars) || formatActivityStage(job.providerStage || job.taskStage);
}

export function formatDramaTaskActivity(task: DramaJobTask) {
    return formatTextChars(task.textChars) || formatActivityStage(task.stage);
}

function elapsed(start?: string, end?: string) {
    if (!start || !end) return "";
    const ms = new Date(end).getTime() - new Date(start).getTime();
    if (!Number.isFinite(ms) || ms < 0) return "";
    const seconds = Math.round(ms / 1000);
    return seconds >= 60 ? `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒` : `${seconds} 秒`;
}

const PARAM_LABEL: Record<string, string> = {
    size: "尺寸",
    imageResolution: "分辨率",
    quality: "质量",
    count: "张数",
    videoSeconds: "时长（秒）",
    vquality: "清晰度",
    videoGenerateAudio: "同步生成声音",
};

export function JobDetailModal({ projectId, job, onClose, onLocate }: { projectId: string; job?: DramaJob; onClose: () => void; onLocate?: (job: DramaJob) => void }) {
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const query = useQuery({
        queryKey: dramaKeys.resource(projectId, "job", job?.id),
        queryFn: ({ signal }) => getDramaJob(projectId, job!.id, signal),
        enabled: Boolean(job),
        refetchInterval: ({ state: { data } }) => {
            if (!data) return false;
            const status = jobStatus(data.job);
            if (status === "held" || status === "dependency") return 12_000;
            return data.job.status === "running" || status === "queued" ? 3_000 : false;
        },
    });
    const detail = query.data;
    const current = detail?.job || job;
    const task = detail?.attempts[0]?.task;
    const { message } = useDramaApp();
    const cache = useQueryClient();
    const reconcile = useMutation({
        mutationFn: ({ jobId, taskId }: { jobId: string; taskId: string }) => reconcileOriginalDramaMedia(projectId, jobId, taskId),
        retry: false,
        networkMode: "always",
        onSuccess: ({ state }) => {
            if (state === "rejected") message.info("平台已确认原请求未受理，未发起新生成。");
            else if (state === "accepted") message.success("已找回原请求，继续同步原任务。");
            else message.warning("暂未查到明确回执，已保留原任务并暂停自动查询。");
        },
        onError: (error) => {
            message.error(dramaFeedback(error, "原请求核对未完成，请刷新查看任务状态。"));
        },
        onSettled: async (_, __, { jobId }) => {
            await Promise.all([cache.invalidateQueries({ queryKey: dramaKeys.resource(projectId, "job", jobId) }), cache.invalidateQueries({ queryKey: dramaKeys.jobs(projectId) })]);
        },
    });
    const status = current && jobStatus(current);
    const location = current && jobLocationLabel(current);
    const resultFailed = status === "failed" && detail?.attempts[0]?.task?.status === "succeeded";
    const failure = status === "failed" && dramaFeedback(new Error(current?.error || detail?.attempts[0]?.error), "未收到具体失败原因，请核对下方调用记录。");
    const waiting = current && (current.status === "queued" || status === "submitted") ? current.wait || current.taskStage : undefined;
    return (
        <AppModal open={Boolean(job)} onCancel={onClose} footer={null} width={760} flush title={null} centered>
            {current && status ? (
                <div className="drama-jobd">
                    <header className="drama-jobd-head">
                        <span className={`drama-jobd-status is-${status}`}>
                            <JobStatusIcon status={status} />
                            {JOB_STATUS_LABEL[status]}
                        </span>
                        <div className="min-w-0 flex-1">
                            <h3 title={current.label}>{current.label}</h3>
                            <p>
                                {JOB_KIND_LABEL[current.kind]}
                                {detail?.target ? ` · ${detail.target}` : ""}
                            </p>
                        </div>
                        {location && onLocate ? (
                            <Button
                                size="small"
                                icon={<Crosshair className="size-3.5" />}
                                onClick={() => {
                                    onLocate(current);
                                    onClose();
                                }}
                            >
                                {location}
                            </Button>
                        ) : null}
                    </header>
                    <dl className="drama-jobd-facts">
                        <div>
                            <dt>加入队列</dt>
                            <dd>{formatJobTime(current.createdAt)}</dd>
                        </div>
                        <div>
                            <dt>开始</dt>
                            <dd>{formatJobTime(current.startedAt)}</dd>
                        </div>
                        <div>
                            <dt>结束</dt>
                            <dd>
                                {formatJobTime(current.finishedAt)}
                                {elapsed(current.startedAt, current.finishedAt) ? <small>用时 {elapsed(current.startedAt, current.finishedAt)}</small> : null}
                            </dd>
                        </div>
                        <div>
                            <dt>尝试记录</dt>
                            <dd>{detail ? detail.attempts.length : "—"}</dd>
                        </div>
                        <div>
                            <dt>本次费用</dt>
                            <dd>{jobCharge(current, platformIdentity)}</dd>
                        </div>
                    </dl>
                    <div className="drama-jobd-body thin-scrollbar">
                        {failure && (
                            <div className="drama-jobd-error">
                                <AlertCircle className="size-4 shrink-0" />
                                <p>
                                    <strong>{resultFailed ? (current.kind === "segment_video" ? "视频已生成，后处理失败" : "模型调用已完成，结果处理失败") : "任务失败"}</strong>
                                    <br />
                                    {failure}
                                </p>
                            </div>
                        )}
                        {platformIdentity && current.status === "running" && task?.originalQueryPaused && task.status === "running" && task.id && task.id === current.taskId && (
                            <div className="flex flex-wrap items-center gap-2 text-sm">
                                <p>自动查询已暂停。核对会找回已受理的任务，或在确认未受理后关闭原请求。不会重新生成或扣费。</p>
                                <Button size="small" loading={reconcile.isPending} onClick={() => reconcile.mutate({ jobId: current.id, taskId: task.id })}>
                                    核对原请求
                                </Button>
                            </div>
                        )}
                        {waiting && <p className="text-sm">{waiting}</p>}
                        {query.isError ? (
                            <div className="drama-jobd-empty" role="alert">
                                调用记录读取失败，已显示的内容可能不是最新。
                                <Button size="small" onClick={() => void query.refetch()}>
                                    重新读取
                                </Button>
                            </div>
                        ) : null}
                        {query.isLoading ? <DramaContentSkeleton kind="tasks" /> : null}
                        {detail && !detail.attempts.length && !waiting ? <div className="drama-jobd-empty">{current.unattempted ? "尚未发起调用" : "没有请求记录。"}</div> : null}
                        {detail?.attempts.map((attempt, index) => (
                            <AttemptCard key={`${attempt.taskId || "rejected"}-${attempt.at}`} attempt={attempt} index={detail.attempts.length - index} latest={index === 0} />
                        ))}
                    </div>
                </div>
            ) : null}
        </AppModal>
    );
}

function AttemptCard({ attempt, index, latest }: { attempt: DramaJobAttempt; index: number; latest: boolean }) {
    const { message } = useDramaApp();
    const task = attempt.task;
    const copy = (text: string) =>
        void navigator.clipboard.writeText(text).then(
            () => message.success("已复制"),
            () => message.error("复制失败"),
        );
    return (
        <article className={`drama-jobd-attempt ${latest ? "is-latest" : ""}`}>
            <header>
                <span className="drama-jobd-attempt-index">第 {index} 次</span>
                <JobStatusIcon status={attempt.status} />
                <strong>{JOB_STATUS_LABEL[attempt.status] || attempt.status}</strong>
                {task && (attempt.status === "running" || attempt.status === "queued") ? <span className="drama-jobd-muted">{formatDramaTaskActivity(task)}</span> : null}
                <span className="ml-auto drama-jobd-muted">
                    {formatJobTime(task?.createdAt || attempt.at)}
                    {elapsed(task?.startedAt, task?.completedAt) ? ` · ${elapsed(task?.startedAt, task?.completedAt)}` : ""}
                </span>
            </header>
            <dl className="drama-jobd-grid">
                <div>
                    <dt>模型</dt>
                    <dd title={task?.model}>{task?.modelLabel || "—"}</dd>
                </div>
                <div>
                    <dt>结算状态</dt>
                    <dd>{dramaFundsState(task?.fundsState)}</dd>
                </div>
                <div>
                    <dt>实际积分</dt>
                    <dd>{dramaSettledPoints(task?.settledPoints, task?.fundsState)}</dd>
                </div>

                {task?.failureStage ? (
                    <div>
                        <dt>失败环节</dt>
                        <dd>{FAILURE_STAGE_LABEL[task.failureStage] || task.stage || "原回执未说明"}</dd>
                    </div>
                ) : null}
                {task?.failureCode ? (
                    <div>
                        <dt>诊断码</dt>
                        <dd>{task.failureCode}</dd>
                    </div>
                ) : null}

                {task
                    ? Object.entries(task.params).map(([key, value]) => (
                          <div key={key}>
                              <dt>{PARAM_LABEL[key] || key}</dt>
                              <dd title={value}>{value}</dd>
                          </div>
                      ))
                    : null}
            </dl>
            {attempt.error ? (
                <div className="drama-jobd-error">
                    <AlertCircle className="size-4 shrink-0" />
                    <p>{attempt.error}</p>
                    <Tooltip title="复制错误信息">
                        <Button size="small" type="text" icon={<Copy className="size-3.5" />} aria-label="复制错误信息" onClick={() => copy(attempt.error!)} />
                    </Tooltip>
                </div>
            ) : null}
            {task?.prompt ? (
                <section className="min-w-0">
                    <h4 className="flex items-center gap-2 p-3 text-sm">
                        提示词<span className="drama-jobd-muted">{task.prompt.length} 字</span>
                        <Button size="small" type="text" className="!ml-auto" icon={<Copy className="size-3.5" />} aria-label="复制提示词" onClick={() => copy(task.prompt)} />
                    </h4>
                    <pre tabIndex={0} className="drama-jobd-pre thin-scrollbar">
                        {task.prompt}
                    </pre>
                </section>
            ) : null}
            {task ? <AttemptResult task={task} /> : null}
        </article>
    );
}

function AttemptResult({ task }: { task: DramaJobTask }) {
    const ids = task.resourceIds || [];
    if (task.resultText) {
        return (
            <section className="min-w-0">
                <h4 className="flex items-center gap-2 p-3 text-sm">
                    返回结果<span className="drama-jobd-muted">{task.resultText.length} 字</span>
                </h4>
                <pre tabIndex={0} className="drama-jobd-pre thin-scrollbar">
                    {task.resultText}
                </pre>
            </section>
        );
    }
    if (!ids.length) return task.mediaStage ? <p className="drama-jobd-muted">结果保存阶段：{task.mediaStage}</p> : null;
    return (
        <div className="drama-jobd-results">
            {ids.map((id) =>
                task.resultMode === "video" ? (
                    <ResultVideo key={id} id={id} />
                ) : (
                    <div key={id} className="drama-jobd-thumb">
                        <MediaThumb resourceId={id} alt="生成结果" />
                    </div>
                ),
            )}
        </div>
    );
}

function ResultVideo({ id }: { id: string }) {
    const url = useResourceMediaUrl(id, "playback");
    return <div className="drama-jobd-thumb is-video">{url ? <video src={url} controls playsInline preload="metadata" /> : null}</div>;
}
