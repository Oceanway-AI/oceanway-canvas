import { referenceStatus } from "@/lib/drama/reference-plan";
import { AlertCircle, Check, Film, Loader2 } from "lucide-react";
import { initialCutOutMs } from "@/lib/drama/episode-cut";

import type { DramaCast, DramaSegment } from "@/services/api/drama";

import { aspectRatioValue, CAST_KIND_LABEL, mediaBusy, useResourceMediaUrl } from "../drama-shared";
import { referenceMissingReason } from "@/lib/drama/segment-looks";
import { segmentTailWait } from "@/lib/drama/drama-format";
import { StoryboardThumbnail } from "./storyboard-thumbnail";

// 剧情段的状态、视频与分镜卡片中的生成依据（首帧 + 参考图）。

export function secondsLabel(ms: number) {
    const seconds = Math.round(ms / 100) / 10;
    return `${Number.isInteger(seconds) ? seconds : seconds.toFixed(1)}s`;
}

export function segmentCutDurationLabel(segment: DramaSegment) {
    if (!segment.videoResourceId) return "—";
    if (!segment.videoDurationMs) return segment.videoContentDurationMs ? `已标记 ${segment.videoContentDurationMs / 1000} 秒（素材实长待测）` : "素材实长待测";
    return `${initialCutOutMs(segment.videoDurationMs, segment.videoContentDurationMs) / 1000} 秒`;
}

export type SegmentTone = "idle" | "busy" | "ready" | "stale" | "failed" | "blocked";

/** 等待原因的短标签：取冒号或括号前的部分，完整原因放在提示里。 */
export function videoWaitLabel(wait: string) {
    return wait.split(/[：（]/)[0] || wait;
}

/** 剧情段当前处于哪一步，以及用户下一步该做什么。detail 是需要悬停查看的完整原因。 */
export function segmentState(segment: DramaSegment): { tone: SegmentTone; label: string; detail?: string } {
    if (segment.videoJob?.preparingTail) return { tone: "busy", label: segment.videoJob.taskStage || "正在准备尾帧" };
    if (segment.promptStatus === "review") return { tone: "blocked", label: "AI 新稿待采用", detail: segment.promptError };
    if (segment.promptStatus === "conflict") return { tone: "blocked", label: "提示词待核对", detail: segment.promptError };
    const writing = segment.promptStatus === "queued" || segment.promptStatus === "running";
    if (segment.promptStatus === "failed") return { tone: "failed", label: "提示词撰写失败" };
    // 视频已入库但尾帧等后处理失败：视频本身可看，重试只重新处理已有视频。
    if (segment.videoStatus === "failed") return segment.videoReprocessable ? { tone: "failed", label: "视频后处理失败" } : { tone: "failed", label: "视频生成失败" };
    // 撰写作业已排队但还没提交（同时生成数或账号上限已满）：显示真实原因，不冒充“撰写中”。
    if (writing && segment.promptJob?.status === "queued" && segment.promptJob.wait) return { tone: "blocked", label: videoWaitLabel(segment.promptJob.wait), detail: segment.promptJob.wait };
    if (segment.promptJob?.queueState === "held" && !segment.videoPrompt) return { tone: "blocked", label: "提示词未放行", detail: "保留旧任务，可手工编辑提示词。" };
    if (segment.promptStatus === "queued") return { tone: "busy", label: "提示词已排队" };
    if (writing) return { tone: "busy", label: "撰写提示词中" };
    if (segment.promptStatus === "skipped") return { tone: "idle", label: "已撤出撰写队列" };
    if (segment.promptStatus === "none") return { tone: "idle", label: "待撰写提示词" };
    if (segment.promptStatus === "stale" && !segment.custom) return { tone: "stale", label: "提示词已过期" };
    // 已请求但调度还没提交：显示真实的等待原因，不冒充“生成中”。
    if (segment.videoStatus === "queued" && segment.videoWait) return { tone: "blocked", label: videoWaitLabel(segment.videoWait), detail: segment.videoWait };
    const tailWait = segmentTailWait(segment);
    if (tailWait) return { tone: "blocked", label: tailWait };
    if (segment.videoStatus === "queued" && segment.videoJob?.status !== "running") return { tone: "busy", label: "排队提交中" };
    if (mediaBusy(segment.videoStatus)) {
        // 按班次出片的渠道会先候车，显示上游给出的真实阶段，而不是笼统的“生成中”。
        const stage = segment.videoJob?.status === "running" ? segment.videoJob.providerStage : undefined;
        return stage ? { tone: "busy", label: stage, detail: `上游进度：${stage}` } : { tone: "busy", label: "生成视频中" };
    }
    if (segment.videoStatus === "ready") return { tone: "ready", label: "视频已生成" };
    if (segment.videoStatus === "stale") return { tone: "stale", label: "视频需重新生成" };
    if (segment.videoStatus === "skipped") return { tone: "idle", label: "已撤出生成队列" };
    return { tone: "idle", label: "待生成视频" };
}

export function promptReady(segment: DramaSegment) {
    return Boolean(segment.videoPrompt.trim()) && (segment.promptStatus === "ready" || (["stale", "review"].includes(segment.promptStatus) && segment.custom));
}

export function SegmentStatus({ segment }: { segment: DramaSegment }) {
    const state = segmentState(segment);
    return (
        <span className={`drama-sg-status is-${state.tone}`} title={state.detail}>
            {state.tone === "busy" ? (
                <Loader2 className="size-3 motion-safe:animate-spin" aria-hidden />
            ) : state.tone === "failed" ? (
                <AlertCircle className="size-3" aria-hidden />
            ) : state.tone === "ready" ? (
                <Check className="size-3" aria-hidden />
            ) : (
                <i aria-hidden />
            )}
            {state.label}
        </span>
    );
}

export function SegmentVideo({ segment, aspectRatio, className = "", previewResourceId }: { segment: DramaSegment; aspectRatio: string; className?: string; previewResourceId?: string }) {
    const viewable = segment.videoStatus === "ready" || segment.videoStatus === "stale" || segment.videoStatus === "failed";
    const resourceId = previewResourceId || (viewable ? segment.videoResourceId : undefined);
    const url = useResourceMediaUrl(resourceId, "playback");
    const state = segmentState(segment);
    return (
        <div className={`drama-sg-video ${className}${previewResourceId ? " is-preview" : ""}`} style={{ aspectRatio: aspectRatioValue(aspectRatio) }}>
            {url ? (
                <video key={url} src={url} controls playsInline preload="metadata" />
            ) : (
                <span className={`drama-sg-video-empty ${state.tone === "busy" ? "is-busy" : ""}`}>
                    <Film className="size-5" aria-hidden />
                    <span role="status">{segmentTailWait(segment) || state.label}</span>
                    <small>
                        {secondsLabel(segment.durationMs)} · {segment.request.generateAudio === true ? "视频模型同步生成对白与音效" : segment.request.generateAudio === false ? "当前视频不含模型生成的对白与音效" : "声音能力尚未确定"}
                    </small>
                </span>
            )}
        </div>
    );
}

/**
 * 生成依据：本段续接使用的正片尾帧和随请求发送的参考图。
 * 参考图编号与提示词里的“参考图N”一致；未附图的设定说明原因。
 */
/** 参考图未随请求发送的原因；与后端 prepareDramaSegment 的判断一致。 */
export { referenceMissingReason } from "@/lib/drama/segment-looks";

export function SegmentInputs({ segment, castById, thumbnailsVisible }: { segment: DramaSegment; castById: Map<string, DramaCast>; thumbnailsVisible: boolean }) {
    const { request } = segment;
    const frameLabel = request.tailFrameAsReference ? "开场参考" : "首帧";
    return (
        <div className="drama-sg-inputs">
            {request.firstFrameResourceId ? (
                <span className="drama-sg-input is-frame" title={`${frameLabel}：第 ${segment.index} 段正片尾帧`}>
                    <span className="drama-sg-thumb is-frame">
                        <StoryboardThumbnail resourceId={request.firstFrameResourceId} alt="上一段正片尾帧" visible={thumbnailsVisible} />
                        <em>{frameLabel}</em>
                    </span>
                </span>
            ) : null}
            {request.references.map((ref) => {
                const cast = castById.get(ref.castId);
                const resourceId = ref.resourceId || cast?.imageResourceId;
                const reason = ref.sent ? "" : referenceMissingReason(segment, cast, ref.resourceId);
                const title = `${request.referenceAttachmentsOnly ? "" : `${ref.label} · `}${CAST_KIND_LABEL[ref.kind]} · ${ref.name}${ref.sent ? "" : `（未附图：${reason}）`}`;
                return (
                    <span key={ref.castId || ref.resourceId} className="drama-sg-input" title={title}>
                        <span className={`drama-sg-thumb is-wide ${ref.sent ? "" : "is-missing"}`}>
                            {resourceId ? <StoryboardThumbnail resourceId={resourceId} alt={ref.name} visible={thumbnailsVisible} /> : <span className="drama-sg-thumb-empty">{CAST_KIND_LABEL[ref.kind]}</span>}
                            <em>{!ref.sent ? referenceStatus(request, ref) : request.referenceAttachmentsOnly ? ref.name : ref.label.replace("参考图", "图")}</em>
                        </span>
                    </span>
                );
            })}
        </div>
    );
}
