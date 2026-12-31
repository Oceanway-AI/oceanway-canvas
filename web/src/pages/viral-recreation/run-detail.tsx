import { useRef, useState } from "react";
import { Link } from "react-router";
import { Button, Popconfirm, Segmented, Select, Tag } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { viralRecreations as api, recreationVideoModel, type RecreationRun } from "@/services/api/viral-recreations";
import { modelOptionName, resolveModelChannel, useEffectiveConfig } from "@/stores/use-config-store";
import { DownloadMediaButton, RecreationPlayer, SynchronizedComparison } from "./media";
import { modeLabels, stateLabels, displayParameter, displayPrompt, formatPoints, isModelAudioParameter } from "./options";
import { CanvasDestination } from "./canvas-destination";

import { ProductionProgress } from "./production-progress";

export function RunDetail({
    run,
    currentModel,
    modelLabel,
    onClose,
    onRevision,
    onEdit,
    onRefresh,
    report,
}: {
    run: RecreationRun;
    currentModel: string;
    modelLabel: string;
    onClose: () => void;
    onRevision: (next: RecreationRun) => void;
    onEdit: (historical: boolean) => void;
    onRefresh: () => void;
    report: (e: unknown) => void;
}) {
    const [seek, setSeek] = useState({ ms: 0, n: 0 });
    const [redo, setRedo] = useState<string | null>(null);
    const redoKeys = useRef(new Map<string, string>());
    function occurrence(issue: NonNullable<RecreationRun["issues"]>[number]) {
        return `${issue.segment}:${issue.segmentFromMs}:${issue.segmentUntilMs}`;
    }
    async function redoSegment(issue?: NonNullable<RecreationRun["issues"]>[number]) {
        const segment = issue ? occurrence(issue) : "";
        if (redo !== null) return;
        setRedo(segment);
        try {
            const key = redoKeys.current.get(segment) ?? crypto.randomUUID();
            redoKeys.current.set(segment, key);
            const next = await api.redo(run.taskId, issue?.segment ?? "", key, issue?.segmentFromMs, issue?.segmentUntilMs);
            onRevision(next);
        } catch (e) {
            report(e);
        } finally {
            setRedo(null);
        }
    }
    const [comparison, setComparison] = useState(false);
    const [historical, setHistorical] = useState(false);
    const [destination, setDestination] = useState(false);
    const [resuming, setResuming] = useState<"original" | "mute" | null>(null);
    const failedVideos = run.retryWithoutAudioTaskIds ?? [];
    const retryIds = run.retryVideoTaskIds ?? [];
    const effective = useEffectiveConfig();
    const [retryModel, setRetryModel] = useState("");
    const activeModel = run.executionModel?.model ?? run.inputSnapshot.model;
    const video = retryModel || activeModel;
    const models = effective.videoModels.flatMap((option) => {
        const value = modelOptionName(option);
        if (!recreationVideoModel.test(value)) return [];
        const channel = resolveModelChannel(effective, option);
        const item = channel.modelDetails?.find((m) => m.model === value);
        if (channel.id !== "oceanway-platform" || item?.available === false) return [];
        const label = item?.displayName;
        const code = value.match(/ch\d+$/)?.[0].toUpperCase();
        return [{ value, label: label ? (code ? `${label} · ${code}` : label) : value }];
    });
    function resume(mode: "original" | "mute") {
        if (resuming) return;
        setResuming(mode);
        const selection = retryIds.length ? { video, retryVideoTaskIds: retryIds } : undefined;
        void api
            .resume(run.taskId, mode === "mute" ? { retryWithoutAudioTaskIds: failedVideos } : selection)
            .then((next) => {
                setRetryModel("");
                onRevision(next);
                onRefresh();
            })
            .catch(report)
            .finally(() => setResuming(null));
    }
    const billing = run.billing ?? run.task?.platformBilling;
    const completedSegments = (run.segments ?? []).filter((segment) => segment.state === "completed" && segment.media);
    const previewSegment = completedSegments.at(-1);
    const fullProduction = Boolean(run.inputSnapshot.fullVideo || run.authorEngine || run.segments?.length);
    const { trimStartMs, trimEndMs } = run.inputSnapshot.referenceVideo;
    const selectionMs = trimEndMs > trimStartMs ? trimEndMs - trimStartMs : run.preparedReferenceVideo.durationMs;
    const filmDurationMs = run.finalOutput?.durationMs ?? (fullProduction ? selectionMs : (run.segments?.at(-1)?.endMs ?? selectionMs));
    const parameters = Object.entries(run.executionModel?.parameters ?? run.inputSnapshot.parameters).filter(([key]) => !isModelAudioParameter(key) && (!fullProduction || !["duration", "seconds"].includes(key.split("/").at(-1) ?? key)));
    return (
        <AppModal open centered flush footer={null} width={1100} onCancel={onClose}>
            <div className="vr-detail">
                <div className="vr-detail-media">
                    {run.finalOutput ? (
                        <>
                            <Segmented
                                block
                                value={comparison}
                                onChange={setComparison}
                                options={[
                                    { value: false, label: "复刻成品" },
                                    { value: true, label: "并排对照" },
                                ]}
                            />
                            {comparison ? <SynchronizedComparison reference={run.preparedReferenceVideo} final={run.finalOutput} startMs={trimStartMs} /> : <RecreationPlayer key={seek.n} startMs={seek.ms} media={run.finalOutput} label="复刻成品" />}
                            <div className="vr-detail-actions">
                                <DownloadMediaButton media={run.finalOutput} name="成品视频" onError={report} onDownloaded={() => void api.mark("runs", run.taskId, { downloaded: true }).then(onRefresh).catch(report)} />
                            </div>
                            {run.comparisonError && <p role="alert">{run.comparisonError}</p>}
                        </>
                    ) : (
                        <>
                            {previewSegment?.media && (
                                <>
                                    <div className="vr-inline">
                                        <span className="vr-eyebrow">已完成片段预览</span>
                                        <span>{previewSegment.label ?? `第 ${(run.segments?.findIndex((segment) => segment.id === previewSegment.id) ?? 0) + 1} 段`}</span>
                                    </div>
                                    <RecreationPlayer key={previewSegment.id} media={previewSegment.media} label="已完成片段" />
                                </>
                            )}
                            <div className={previewSegment ? "vr-production-status" : "vr-empty"} role="status">
                                <h2>{run.stage}</h2>
                                {run.error && <p role="alert">{run.error}</p>}
                                {run.canResume && (
                                    <>
                                        {retryIds.length > 0 && (
                                            <label>
                                                未完成片段使用
                                                <Select aria-label="继续制作的视频模型" style={{ width: "100%" }} options={models} value={video} disabled={Boolean(resuming)} onChange={setRetryModel} />
                                            </label>
                                        )}
                                        <div className="vr-detail-actions">
                                            {failedVideos.length === 0 && (
                                                <Button type="primary" loading={resuming === "original"} disabled={resuming === "mute"} onClick={() => resume("original")}>
                                                    继续制作
                                                </Button>
                                            )}
                                            {failedVideos.length > 0 && (
                                                <Button type="primary" loading={resuming === "mute"} disabled={resuming === "original"} onClick={() => resume("mute")}>
                                                    去掉参考音轨重试
                                                </Button>
                                            )}
                                        </div>
                                        {failedVideos.length > 0 && <p>仅去掉 {failedVideos.length} 个失败片段的参考音轨，成功片段会复用。合成时按原时间线放回整条原声。</p>}
                                        <p>沿用已完成素材，从失败处继续。新增制作按实际用量计费。</p>
                                    </>
                                )}
                            </div>
                        </>
                    )}
                </div>
                <div className="vr-detail-info">
                    <span className="vr-eyebrow">我的生成 · 私有</span>
                    <h2>{modeLabels[run.inputSnapshot.mode]}</h2>
                    <p>{modelLabel}</p>
                    {run.executionModel && activeModel !== run.inputSnapshot.model && <p>已完成片段保留，后续片段使用上述模型。</p>}
                    <Tag>{stateLabels[run.state] ?? run.state}</Tag>
                    <ProductionProgress run={run} />
                    {run.detail && !run.error && <p role="status">{run.detail}</p>}
                    {run.reviewIncomplete && <p>部分片段未能完成回看，已保留原剪辑。</p>}
                    {run.quietReference && <p>参考视频没有可听见的原声。</p>}
                    {run.finalOutput && (!run.pairedReview || run.reviewIncomplete) && (
                        <Popconfirm title="对照原片重新回看？" description="仅使用已有素材，按实际 AI 分析用量计费。不重新生成图片或视频，原版本保留。" okText="重新回看" cancelText="取消" onConfirm={() => redoSegment()}>
                            <Button disabled={redo !== null} loading={redo === ""}>
                                对照原片重新回看
                            </Button>
                        </Popconfirm>
                    )}
                    {run.parent && <Link to={`/viral-recreation?task=${encodeURIComponent(run.parent)}`}>查看原版本</Link>}
                    {run.finalOutput &&
                        run.issues?.map((i) => (
                            <section className="vr-review-issue" key={occurrence(i)}>
                                <Button
                                    type="link"
                                    onClick={() => {
                                        setComparison(false);
                                        setSeek({ ms: Math.max(0, i.fromMs - 600), n: seek.n + 1 });
                                    }}
                                >
                                    {(i.fromMs / 1000).toFixed(2)}–{(i.untilMs / 1000).toFixed(2)} 秒 · 定位查看
                                </Button>
                                <p>{i.message}</p>
                                <Popconfirm
                                    title="只重做这个片段？"
                                    description={`仅重做${i.segmentFromMs != null && i.segmentUntilMs != null ? `${(i.segmentFromMs / 1000).toFixed(2)}–${(i.segmentUntilMs / 1000).toFixed(2)} 秒` : "该段"}。沿用原造型，优先复用已有素材，按实际用量计费。原成片保留。`}
                                    okText="重做该段"
                                    cancelText="取消"
                                    onConfirm={() => redoSegment(i)}
                                >
                                    <Button disabled={redo !== null} loading={redo === occurrence(i)}>
                                        只重做这一段
                                    </Button>
                                </Popconfirm>
                            </section>
                        ))}
                    {!run.builds?.length && run.segments && run.segments.length > 0 && (
                        <div className="vr-film-plan" role="status">
                            <span>
                                完整制作 · {run.segments.filter((segment) => segment.state === "completed").length} / {run.segments.length} 段
                            </span>
                        </div>
                    )}
                    <dl>
                        {fullProduction && filmDurationMs != null && (
                            <div>
                                <dt>整片时长</dt>
                                <dd>{(filmDurationMs / 1000).toLocaleString("zh-CN", { maximumFractionDigits: 1 })} 秒</dd>
                            </div>
                        )}
                        <div>
                            <dt>{run.segments?.length ? "制作费用" : "实际费用"}</dt>
                            <dd>{billing?.settledPoints ? `${formatPoints(billing.settledPoints)} 积分` : (billing?.summary ?? "见任务中心明细")}</dd>
                        </div>
                        {run.analysisBilling && (
                            <div>
                                <dt>分析与编排费用</dt>
                                <dd>{run.analysisBilling.settledPoints ? `${formatPoints(run.analysisBilling.settledPoints)} 积分` : run.analysisBilling.summary}</dd>
                            </div>
                        )}
                        <div>
                            <dt>创建时间</dt>
                            <dd>{new Date(run.createdAt).toLocaleString("zh-CN")}</dd>
                        </div>
                        {parameters.map(([k, v]) => (
                            <div key={k}>
                                <dt>{displayParameter(k, v).label}</dt>
                                <dd>{displayParameter(k, v).value}</dd>
                            </div>
                        ))}
                    </dl>
                    <h3>提示词</h3>
                    <p className="vr-prompt-text">{run.inputSnapshot.promptEnabled ? displayPrompt(run.inputSnapshot.prompt, run.inputSnapshot.referenceImages) : "未添加额外提示词"}</p>
                    {currentModel && currentModel !== run.inputSnapshot.model && (
                        <label>
                            编辑时采用的模型
                            <Select
                                value={historical}
                                onChange={setHistorical}
                                options={[
                                    { value: false, label: "保留当前模型" },
                                    { value: true, label: "采用历史模型" },
                                ]}
                            />
                        </label>
                    )}
                    <Button className="vr-primary-action" block type="primary" size="large" onClick={() => onEdit(historical)}>
                        继续编辑
                    </Button>

                    {run.finalOutput && (
                        <Button block onClick={() => setDestination(true)}>
                            添加到画布
                        </Button>
                    )}
                    {run.inputSnapshot.destination && <Link to={`/canvas/${encodeURIComponent(run.inputSnapshot.destination.canvasId)}`}>打开来源画布</Link>}
                </div>
            </div>
            {destination && <CanvasDestination run={run} onClose={() => setDestination(false)} report={report} />}
        </AppModal>
    );
}
