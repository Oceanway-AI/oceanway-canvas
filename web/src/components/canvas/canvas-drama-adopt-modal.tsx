import { useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button } from "antd";
import { useSuiteCanvasSource } from "@/components/suite/canvas-context";
import { appProduct } from "@/lib/app-product";
import { prepareSuiteDramaResource } from "@/services/suite-resource-transfer";
import { ArrowRight, Image as ImageIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { translate } from "@/i18n";

import { CachedResourceImage } from "@/components/cached-resource-image";
import { Checkbox } from "@/components/ui/base/checkbox";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Select } from "@/components/ui/base/select";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { defaultDramaAdoptTarget, type DramaAdoptTarget } from "@/lib/canvas/drama-canvas-projection";
import { DRAMA_CAST_KIND_LABEL, dramaCastDisplayName } from "@/lib/drama/drama-format";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { adoptDramaSegmentVideo, previewDramaAction, DRAMA_ERROR_REASON, getDramaCastImpact, getDramaEpisode, type DramaCast, type DramaSegment, type DramaSummary, type DramaActionPreviewInput } from "@/services/api/drama";
import { setDramaCastImage } from "@/services/drama-asset-edit";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { WorkspaceCommandRecovery } from "@/pages/projects/studio/workspace-command-recovery";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

// 画布 → 短剧的唯一写入口：把画布上的图片采用为设定参考图，或把视频采用为剧情段视频，写成短剧的一个新版本。

type CanvasDramaAdoptModalProps = {
    node: CanvasNodeData;
    nodes: CanvasNodeData[];
    summary: DramaSummary;
    cast: DramaCast[] | undefined;
    onClose: () => void;
    onAdopted: (nodeId: string, target: DramaAdoptTarget, resourceId: string) => void;
};

const CAST_KIND_ORDER: DramaCast["kind"][] = ["character", "scene", "prop"];
// 画幅相差超过 3% 才提示，避免编码取整带来的误报。
const RATIO_TOLERANCE = 0.03;

function parseRatio(value: string | undefined) {
    const [width, height] = (value || "").split(":").map(Number);
    return width > 0 && height > 0 ? width / height : 0;
}

function formatSeconds(ms: number) {
    return translate("canvasA.approval.seconds", { count: Math.round(ms / 100) / 10 });
}

export function CanvasDramaAdoptModal({ node, nodes, summary, cast, onClose, onAdopted }: CanvasDramaAdoptModalProps) {
    const { t } = useTranslation();
    const { message } = App.useApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const adoptionPreviewSupported = useUserStore((state) => state.features.dramaEditor?.previewOperations?.includes("segment.adopt") === true);
    const dramaId = summary.project.id;
    const isVideo = node.type === CanvasNodeType.Video;
    const resourceId = resourceIdFromStorageKey(node.metadata?.storageKey);
    const source = useSuiteCanvasSource();
    const crossProduct = appProduct !== "drama" && source?.ref.ownerProduct === "drama" && source.ref.projectId === dramaId;
    const [preparedResource, setPreparedResource] = useState("");
    const [preparing, setPreparing] = useState(false);
    const resourcePrepared = !crossProduct || preparedResource === resourceId;
    const adoptionTaskId = crossProduct ? undefined : node.metadata?.taskId;
    const fallback = defaultDramaAdoptTarget(node, nodes);
    const firstEpisode = summary.episodes.find((episode) => episode.stats.segments > 0) || summary.episodes[0];
    const [castId, setCastId] = useState(fallback?.kind === "cast" ? fallback.castId : "");
    const [episodeId, setEpisodeId] = useState(fallback?.kind === "segment" ? fallback.episodeId : firstEpisode?.id || "");
    const [segmentIndex, setSegmentIndex] = useState<number | null>(fallback?.kind === "segment" ? fallback.segmentIndex : null);
    const [restyle, setRestyle] = useState(false);
    const [cascade, setCascade] = useState(false);
    const [submitting, setSubmitting] = useState(false);

    const episodeQuery = useQuery({
        queryKey: dramaKeys.episode(dramaId, episodeId),
        queryFn: ({ signal }) => getDramaEpisode(dramaId, episodeId, signal),
        enabled: isVideo && Boolean(episodeId),
    });
    const impactQuery = useQuery({
        queryKey: dramaKeys.castImpact(dramaId, castId),
        queryFn: ({ signal }) => getDramaCastImpact(dramaId, castId, signal),
        enabled: !isVideo && Boolean(castId),
    });
    const segments = useMemo(() => [...(episodeQuery.data?.segments || [])].sort((left, right) => left.index - right.index), [episodeQuery.data?.segments]);
    const segment = segmentIndex === null ? undefined : segments.find((item) => item.index === segmentIndex);
    const videoRead = useRef<{ episodeId: string; index: number; segmentId: string; segmentRevision: number; episodeRevision: number; productionRevision: number } | null>(null);
    if (segment && episodeQuery.data && (videoRead.current?.episodeId !== episodeId || videoRead.current.index !== segment.index))
        videoRead.current = { episodeId, index: segment.index, segmentId: segment.id, segmentRevision: segment.revision, episodeRevision: episodeQuery.data.episode.revision, productionRevision: summary.production.revision };
    const episode = summary.episodes.find((item) => item.id === episodeId);
    const targetCast = cast?.find((item) => item.id === castId);
    const castRead = useRef<{ id: string; revision: number } | null>(null);
    if (targetCast && castRead.current?.id !== targetCast.id) castRead.current = { id: targetCast.id, revision: targetCast.revision };
    const character = targetCast?.parentId ? cast?.find((item) => item.id === targetCast.parentId) : targetCast;
    const characterLooks = character?.kind === "character" ? (cast || []).filter((item) => item.parentId === character.id).sort((left, right) => left.position - right.position) : [];
    const laterWithVideo = segment ? segments.filter((item) => item.index > segment.index && item.videoResourceId).length : 0;
    // 并行出片的段不以上一段尾帧为首帧，换掉本段不影响后续段，不提供级联重生成。
    const parallelVideo = summary.production.settings.videoContinuity === "parallel";
    const basis = videoRead.current;
    const adoptionInput: DramaActionPreviewInput | null =
        basis && resourceId && segment?.id === basis.segmentId
            ? {
                  operation: "segment.adopt",
                  target: { episodeId: basis.episodeId, segments: [basis.index] },
                  input: { onlySelected: true, adopt: { resourceId, taskId: adoptionTaskId, cascade: cascade && !parallelVideo, expectedSegmentId: basis.segmentId, expectedRevision: basis.segmentRevision } },
                  expectedProductionRevision: basis.productionRevision,
                  expectedEpisodeRevision: basis.episodeRevision,
                  dispatchPolicy: "selected_only",
              }
            : null;
    const adoptionPreview = useQuery({
        queryKey: [...dramaKeys.resource(dramaId, "adoption-preview"), adoptionInput],
        queryFn: ({ signal }) => previewDramaAction(dramaId, adoptionInput!, signal),
        enabled: resourcePrepared && platformIdentity && isVideo && adoptionPreviewSupported && Boolean(adoptionInput),
        staleTime: 15_000,
        retry: false,
    });
    const rawAffected = adoptionPreview.data?.effects.affectedSegments;
    const affected =
        Array.isArray(rawAffected) && rawAffected.every((item) => item && typeof item.id === "string" && typeof item.index === "number" && typeof item.revision === "number")
            ? (rawAffected as Array<{ id: string; index: number; revision: number }>)
            : undefined;

    const castOptions = useMemo(
        () =>
            CAST_KIND_ORDER.map((kind) => ({
                label: DRAMA_CAST_KIND_LABEL[kind],
                options: (cast || [])
                    .filter((item) => item.kind === kind && !item.parentId)
                    .sort((left, right) => left.position - right.position)
                    .map((item) => ({ value: item.id, label: item.name })),
            })).filter((group) => group.options.length),
        [cast],
    );

    const blocker = !resourcePrepared
        ? "请先引用此文件并检查采用影响"
        : !resourceId
          ? node.metadata?.fileUpload === "uploading" || node.metadata?.status === "loading"
              ? t("canvasA.dramaAdopt.mediaPending")
              : t("canvasA.dramaAdopt.mediaNotStored")
          : isVideo
            ? !segment
                ? t("canvasA.dramaAdopt.chooseSegment")
                : platformIdentity && segment.id !== videoRead.current?.segmentId
                  ? "原片段已重新拆分，请重新选择目标片段"
                  : platformIdentity && !adoptionPreviewSupported && cascade
                    ? "暂时无法检查后续片段，请先仅采用本段"
                    : platformIdentity && adoptionPreviewSupported && (!adoptionPreview.data?.allowed || !adoptionPreview.data.previewId || adoptionPreview.isFetching || (cascade && !affected))
                      ? adoptionPreview.isError
                          ? "无法读取受影响的片段，请重试"
                          : adoptionPreview.data && !adoptionPreview.data.allowed
                            ? "暂时无法采用，请查看下方原因"
                            : "正在读取采用影响与费用"
                      : ""
            : !targetCast
              ? t("canvasA.dramaAdopt.chooseCast")
              : "";
    const warnings = isVideo && segment ? videoWarnings(node, segment, summary.production.settings.aspectRatio).map((warning) => t(warning.key, warning.values)) : [];

    const submit = async () => {
        if (blocker || submitting) return;
        setSubmitting(true);
        try {
            if (!isVideo && targetCast) {
                const result = await setDramaCastImage(dramaId, targetCast.id, resourceId, restyle, { source: "canvas", taskId: adoptionTaskId }, { expectedRevision: castRead.current?.revision });
                const name = dramaCastDisplayName(result.cast);
                if (result.unchanged) message.info(t("canvasA.dramaAdopt.castUnchanged", { name }));
                else message.success(result.affectedSegments ? t("canvasA.dramaAdopt.castReplacedRestyle", { name, count: result.affectedSegments }) : t("canvasA.dramaAdopt.castReplaced", { name }));
                onAdopted(node.id, { kind: "cast", castId: targetCast.id }, resourceId);
            } else if (isVideo && segment && episode) {
                if (platformIdentity) {
                    const basis = videoRead.current;
                    if (!basis || basis.segmentId !== segment.id) throw new Error("片段内容尚未加载完成，请重新选择");
                    if (adoptionPreviewSupported && adoptionPreview.data?.expiresAt && Date.parse(adoptionPreview.data.expiresAt) <= Date.now()) {
                        await adoptionPreview.refetch();
                        throw new Error("受影响的片段或费用已更新，请查看后再次确认");
                    }
                    const result = await submitDramaWorkspaceCommand(dramaId, {
                        operation: "segment.video.adopt",
                        id: basis.segmentId,
                        episodeId: basis.episodeId,
                        index: basis.index,
                        input: {
                            resourceId,
                            taskId: adoptionTaskId,
                            cascade: cascade && !parallelVideo,
                            expectedRevision: basis.segmentRevision,
                            expectedEpisodeRevision: basis.episodeRevision,
                            expectedSegmentId: basis.segmentId,
                            expectedProductionRevision: basis.productionRevision,
                            expectedSegments: cascade && !parallelVideo ? affected : undefined,
                            previewId: adoptionPreview.data?.previewId,
                            dispatchPolicy: "selected_only",
                        },
                    });
                    message.success(result.unchanged ? "本段已在使用该视频" : "已采用本段视频，可在任务中查看后续处理进度");
                    onAdopted(node.id, { kind: "segment", episodeId: basis.episodeId, segmentIndex: basis.index, segmentId: basis.segmentId }, result.resourceId);
                    onClose();
                    return;
                }
                const result = await adoptDramaSegmentVideo(dramaId, episode.id, segment.index, { resourceId, taskId: adoptionTaskId, cascade: cascade && !parallelVideo, expectedRevision: segment.revision });
                const label = t("canvasA.dramaAdopt.segmentLabel", { episode: episode.number, segment: segment.index + 1 });
                if (result.unchanged) {
                    message.info(t("canvasA.dramaAdopt.videoUnchanged", { label }));
                } else {
                    message.success(result.requeued ? t("canvasA.dramaAdopt.videoAdoptedRequeued", { label, count: result.requeued }) : t("canvasA.dramaAdopt.videoAdopted", { label }));
                    if (result.videoError) message.warning(result.videoError);
                    if (result.resumeError) message.warning(t("canvasA.dramaAdopt.resumeFailed", { reason: result.resumeError }));
                    else if (result.paused) message.info(t("canvasA.dramaAdopt.paused"));
                }
                onAdopted(node.id, { kind: "segment", episodeId: episode.id, segmentIndex: segment.index, segmentId: segment.id }, resourceId);
            }
            onClose();
        } catch (error) {
            if (error instanceof ApiError && error.reason === DRAMA_ERROR_REASON.segmentChanged) {
                message.warning(t("canvasA.dramaAdopt.segmentChanged"));
                void episodeQuery.refetch();
                return;
            }
            message.error(error instanceof Error && error.message ? error.message : t("canvasA.dramaAdopt.failed"));
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <AppModal open centered title={t(isVideo ? "canvasA.dramaAdopt.setVideoTitle" : "canvasA.dramaAdopt.setImageTitle")} width={520} onCancel={onClose} okText={t("canvasA.dramaAdopt.ok")} confirmLoading={submitting} okButtonProps={{ disabled: Boolean(blocker) }} onOk={() => void submit()}>
            {platformIdentity && isVideo ? (
                <WorkspaceCommandRecovery
                    projectId={dramaId}
                    operations={["segment.video.adopt"]}
                    onRecovered={(result, record) => {
                        if (record.intent.operation !== "segment.video.adopt" || !("resourceId" in result) || record.intent.input.resourceId !== resourceId) return;
                        onAdopted(node.id, { kind: "segment", episodeId: record.intent.episodeId, segmentIndex: record.intent.index, segmentId: result.segmentId }, result.resourceId);
                        onClose();
                    }}
                />
            ) : null}
            <p className="mb-4 text-sm text-muted-foreground">{isVideo ? t("canvasA.dramaAdopt.videoIntro") : t("canvasA.dramaAdopt.imageIntro")}</p>
            {crossProduct && !resourcePrepared ? (
                <div className="mb-4 grid gap-2">
                    <p className="text-sm text-muted-foreground">先把这份固定文件加入 Drama 的可用素材，再确认采用目标。关闭本窗口不会替换角色或片段。</p>
                    <Button
                        loading={preparing}
                        disabled={!resourceId}
                        onClick={() => {
                            setPreparing(true);
                            void prepareSuiteDramaResource(dramaId, resourceId)
                                .then(setPreparedResource)
                                .catch((e) => message.error(e instanceof Error ? e.message : "引用素材失败"))
                                .finally(() => setPreparing(false));
                        }}
                    >
                        引用此文件并检查采用
                    </Button>
                </div>
            ) : null}

            {isVideo ? (
                <div className="grid gap-3">
                    <label className="grid gap-1 text-xs text-muted-foreground">
                        {t("canvasA.dramaAdopt.episode")}
                        <Select
                            ariaLabel={t("canvasA.dramaAdopt.chooseEpisode")}
                            appearance="field"
                            value={episodeId || undefined}
                            options={summary.episodes.map((item) => ({ value: item.id, label: t("canvasA.dramaAdopt.episodeOption", { number: item.number, title: item.title }) }))}
                            onChange={(value: string) => {
                                setEpisodeId(value);
                                setSegmentIndex(null);
                                videoRead.current = null;
                            }}
                            placeholder={t("canvasA.dramaAdopt.chooseEpisode")}
                        />
                    </label>
                    <label className="grid gap-1 text-xs text-muted-foreground">
                        {t("canvasA.dramaAdopt.segment")}
                        <Select
                            ariaLabel={t("canvasA.dramaAdopt.chooseSegmentShort")}
                            appearance="field"
                            value={segment ? segment.index : undefined}
                            loading={episodeQuery.isLoading}
                            disabled={!segments.length}
                            options={segments.map((item) => ({ value: item.index, label: t("canvasA.dramaAdopt.segmentOption", { number: item.index + 1, title: item.title }) }))}
                            onChange={(value: number) => {
                                videoRead.current = null;
                                setSegmentIndex(value);
                            }}
                            placeholder={episodeQuery.isLoading ? t("canvasA.dramaAdopt.loadingSegments") : segments.length ? t("canvasA.dramaAdopt.chooseSegmentShort") : t("canvasA.dramaAdopt.noSegments")}
                        />
                    </label>
                    {segment && parallelVideo ? <p className="text-xs leading-5 text-muted-foreground">{t("canvasA.dramaAdopt.parallelNote")}</p> : null}
                    {segment && !parallelVideo ? (
                        <div className="grid gap-2">
                            <SegmentedControl
                                ariaLabel={t("canvasA.dramaAdopt.laterSegments")}
                                block
                                value={cascade ? "cascade" : "single"}
                                onChange={(value) => setCascade(value === "cascade")}
                                options={[
                                    { value: "single", label: t("canvasA.dramaAdopt.single") },
                                    { value: "cascade", label: t("canvasA.dramaAdopt.cascade"), disabled: (platformIdentity && !adoptionPreviewSupported) || !laterWithVideo },
                                ]}
                            />
                            <p className="text-xs leading-5 text-muted-foreground">
                                {cascade
                                    ? platformIdentity
                                        ? "将处理下方列出的后续片段，其他制作保持暂停。"
                                        : t("canvasA.dramaAdopt.cascadeNote", { count: laterWithVideo })
                                    : laterWithVideo
                                      ? t("canvasA.dramaAdopt.singleNote")
                                      : t("canvasA.dramaAdopt.lastSegmentNote")}
                            </p>
                            {platformIdentity && !adoptionPreviewSupported ? <p className="text-xs leading-5 text-muted-foreground">暂时无法检查后续片段；当前只采用本段，不生成后续视频。</p> : null}
                        </div>
                    ) : null}
                </div>
            ) : (
                <div className="grid gap-3">
                    <label className="grid gap-1 text-xs text-muted-foreground">
                        {t("canvasA.dramaAdopt.cast")}
                        <Select
                            ariaLabel={t("canvasA.dramaAdopt.chooseCastShort")}
                            appearance="field"
                            showSearch
                            optionFilterProp="label"
                            value={character?.id || undefined}
                            options={castOptions}
                            onChange={(value: string) => setCastId(value)}
                            placeholder={cast ? t("canvasA.dramaAdopt.castPlaceholder") : t("canvasA.dramaAdopt.loadingCast")}
                        />
                    </label>
                    {character?.kind === "character" ? (
                        <label className="grid gap-1 text-xs text-muted-foreground">
                            {t("canvasA.dramaAdopt.look")}
                            <Select
                                ariaLabel={t("canvasA.dramaAdopt.chooseLook")}
                                appearance="field"
                                showSearch
                                optionFilterProp="label"
                                value={targetCast?.id}
                                options={[{ value: character.id, label: t("canvasA.dramaAdopt.baseLook") }, ...characterLooks.map((item) => ({ value: item.id, label: item.lookName || item.name }))]}
                                onChange={(value: string) => setCastId(value)}
                            />
                            <span>{characterLooks.length ? t("canvasA.dramaAdopt.lookNote") : t("canvasA.dramaAdopt.noLooks")}</span>
                        </label>
                    ) : null}
                    {targetCast ? (
                        <div className="flex items-center gap-3">
                            <Thumb storageKey={targetCast.imageResourceId ? `resource:${targetCast.imageResourceId}` : undefined} label={t("canvasA.dramaAdopt.currentInDrama")} />
                            <ArrowRight className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                            <Thumb storageKey={node.metadata?.storageKey} label={t("canvasA.dramaAdopt.fromCanvas")} />
                        </div>
                    ) : null}
                    {targetCast ? (
                        <Checkbox checked={restyle} onChange={(event) => setRestyle(event.target.checked)}>
                            <span className="text-sm">
                                {t("canvasA.dramaAdopt.restyle")}
                                {impactQuery.data ? <span className="ml-1 text-xs text-muted-foreground">{t("canvasA.dramaAdopt.impact", { episodes: impactQuery.data.episodes, segments: impactQuery.data.segments })}</span> : null}
                            </span>
                        </Checkbox>
                    ) : null}
                    {targetCast ? <p className="text-xs leading-5 text-muted-foreground">{restyle ? t("canvasA.dramaAdopt.restyleNote") : t("canvasA.dramaAdopt.keepNote")}</p> : null}
                </div>
            )}
            {platformIdentity && isVideo && adoptionPreviewSupported ? (
                <div className="drama-sg-note" role="status">
                    {cascade && affected ? (
                        <ul>
                            {affected.map((item) => (
                                <li key={item.id}>
                                    第 {item.index + 1} 段 · {segments.find((candidate) => candidate.id === item.id)?.title || item.id}
                                </li>
                            ))}
                        </ul>
                    ) : null}
                    {adoptionPreview.data?.dependencies.map((item, index) => (
                        <p key={`${item.objectId}:${index}`}>{item.message}</p>
                    ))}
                    {adoptionPreview.isError ? (
                        <button type="button" onClick={() => void adoptionPreview.refetch()}>
                            重新检查影响范围
                        </button>
                    ) : null}
                </div>
            ) : null}

            {blocker && resourceId === "" ? (
                <Callout tone="warning" className="mt-4">
                    {blocker}
                </Callout>
            ) : null}
            {warnings.length ? (
                <Callout tone="warning" className="mt-4" title={t("canvasA.dramaAdopt.confirmTitle")}>
                    <ul className="grid list-disc gap-0.5 pl-4">
                        {warnings.map((warning) => (
                            <li key={warning}>{warning}</li>
                        ))}
                    </ul>
                </Callout>
            ) : null}
        </AppModal>
    );
}

/** 采用视频前的提示：画幅、音轨、时长与本段是否正在生成。只提示，不阻止。 */
function videoWarnings(node: CanvasNodeData, segment: DramaSegment, aspectRatio: string) {
    const warnings: Array<{ key: string; values?: Record<string, string | number> }> = [];
    const width = node.metadata?.naturalWidth || node.width;
    const height = node.metadata?.naturalHeight || node.height;
    const target = parseRatio(aspectRatio);
    if (target && width > 0 && height > 0 && Math.abs(width / height - target) / target > RATIO_TOLERANCE) warnings.push({ key: "canvasA.dramaAdopt.warnRatio", values: { ratio: aspectRatio } });
    if (node.metadata?.hasAudio === false) warnings.push({ key: "canvasA.dramaAdopt.warnNoAudio" });
    const planned = (segment.request.seconds || 0) * 1000 || segment.durationMs;
    const actual = node.metadata?.durationMs || 0;
    if (planned > 0 && actual > 0 && Math.abs(actual - planned) >= 1000) warnings.push({ key: "canvasA.dramaAdopt.warnDuration", values: { actual: formatSeconds(actual), planned: formatSeconds(planned) } });
    if (segment.videoStatus === "running" || segment.videoStatus === "queued") warnings.push({ key: "canvasA.dramaAdopt.warnRunning" });
    return warnings;
}

function Thumb({ storageKey, label }: { storageKey?: string; label: string }) {
    const { t } = useTranslation();
    return (
        <figure className="grid min-w-0 flex-1 gap-1">
            <span className="grid aspect-video place-items-center overflow-hidden rounded-md border border-border bg-surface-secondary text-muted-foreground">
                {storageKey ? (
                    <CachedResourceImage storageKey={storageKey} variant="thumbnail" alt={label} className="size-full object-contain" draggable={false} fallback={<ImageIcon className="size-4" />} />
                ) : (
                    <ImageIcon className="size-4" aria-label={t("canvasA.dramaAdopt.noReference")} />
                )}
            </span>
            <figcaption className="text-center text-xs text-muted-foreground">{label}</figcaption>
        </figure>
    );
}
