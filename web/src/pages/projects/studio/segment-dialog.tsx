import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp } from "./feedback-center";
import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { Button, Dropdown, Popover } from "antd";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import {
    AlertTriangle,
    Box,
    Brush,
    Check,
    ChevronDown,
    ChevronLeft,
    ChevronRight,
    Copy,
    Film,
    Info,
    Loader2,
    MessageCircle,
    Pencil,
    Play,
    Plus,
    RotateCcw,
    Trash2,
    X,
    PenLine,
    History,
    FileText,
    Settings2,
    Maximize2,
    Minimize2,
    Sparkles,
} from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { TRANSITION_LABEL } from "@/lib/drama/storyboard";
import type { DramaCast, DramaEpisodeDetail, DramaModelChoice, DramaSegment, DramaReferencePlan, DramaSegmentReferencePatch, DramaShot, DramaShotPatch, DramaTake, DramaShotEditBaseline, DramaEditBaseline } from "@/services/api/drama";
import { TakeReferenceImages } from "@/components/drama/take-reference-images";
import { getDramaChapter, listDramaTakes } from "@/services/api/drama";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { ReferenceBoard } from "./segment-references";
import { referenceStatus, referenceSummary, removeReference } from "@/lib/drama/reference-plan";

import { SegmentPromptRewrite } from "./segment-prompt-rewrite";
import { dramaChoiceKey, dramaVideoResolutionValue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";

import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { dramaSegmentUnsupported, dramaSegmentVideoRequirements, dramaVideoOptionFor, SEGMENT_UNSUPPORTED_HINT } from "./segment-quote";

import { CAST_KIND_LABEL, mediaBusy, MediaThumb } from "../drama-shared";
import { segmentTailWait } from "@/lib/drama/drama-format";
import { dramaSettledPoints } from "@/lib/drama/funds-display";
import { promptReady, referenceMissingReason, secondsLabel, segmentCutDurationLabel, SegmentStatus, SegmentVideo, videoWaitLabel } from "./segment-parts";
import { videoDependencySource } from "@/lib/drama/production-step";
import { DramaTakeList, shortModelName } from "./take-list";
import { DramaPromptEditor } from "./drama-prompt-editor";
import { useResolvedCanvasResourceReferences } from "@/components/canvas/use-resolved-canvas-resource-references";
import { buildDramaPromptReferences, DRAMA_ASSET_KIND_LABEL, DRAMA_IMAGE_REFERENCE_TOKEN } from "@/lib/drama/asset-references";
import "./asset-kind.css";
import { DramaEditContext, useDramaEditParticipant } from "./edit-guard";
import { useDramaActionPreview } from "./action-preview";
import { dramaSegmentGenerationInput, readSavedDramaSegmentGeneration } from "@/services/drama-generation-input";
import { useUserStore } from "@/stores/use-user-store";
import { useDramaLocalEdit } from "./local-edit-draft";
import { ShotEditor, type ShotSaveResult } from "./shot-editor";
import { VideoConsoleLayout } from "../original/video-console-layout";
import { EpisodeAssets } from "./episode-assets";
import { episodeAssetBlockReason } from "@/lib/drama/episode-asset-readiness";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
export { ShotEditor } from "./shot-editor";

const PROMPT_NOTICE: Record<DramaSegment["promptStatus"], string> = {
    none: "还没有撰写本段视频提示词",
    queued: "排队撰写中…",
    running: "正在撰写本段视频提示词…",
    ready: "",
    stale: "本段内容已变化，请核对并保存提示词，也可选择 AI 重新撰写",
    conflict: "分镜与提示词需要核对",
    review: "AI 新稿待采用",
    failed: "撰写失败",
    skipped: "已撤出撰写队列，可重新提交",
};

const OPERATION_LABEL: Record<DramaSegment["request"]["operation"], string> = {
    image_to_video: "首帧生成",
    reference_to_video: "多参考生成",
    text_to_video: "文生视频",
    "": "未确定",
};

type SelectedReferencePlan = { id: string; revision: number; plan?: DramaReferencePlan };

type Props = {
    productionRevision: number;
    onGenerated: () => void;
    inline?: boolean;
    filmstrip?: ReactNode;
    detail?: DramaEpisodeDetail;
    segmentIndex?: number;
    focusPrompt?: boolean;
    shotId?: string;
    castById: Map<string, DramaCast>;
    aspectRatio: string;
    busy: boolean;
    videoBlockedReason?: string;
    writing: boolean;
    onClose: () => void;
    onShowBudget?: () => void;
    onShowJobs?: () => void;
    onNavigate: (segmentIndex: number, shotId?: string) => void;
    onPatchShot: (shot: DramaShot, patch: DramaShotPatch) => Promise<ShotSaveResult>;
    /** 在镜头前后插入空镜头；不传时不显示插入入口。 */
    onInsertShot?: (shot: DramaShot, position: "before" | "after") => void;
    /** 删除镜头；剧情段唯一的镜头不能删。 */
    onDeleteShot?: (shot: DramaShot) => void;
    onDiscussShot?: (shot: DramaShot) => void;
    onSavePrompt: (segment: DramaSegment, override: string, baseline?: DramaEditBaseline) => Promise<DramaSegment | void>;
    /** 指定本段参考图；null 恢复按镜头自动取。 */
    onSaveReferences: (segment: DramaSegment, patch: DramaSegmentReferencePatch) => Promise<unknown>;
    onWritePrompt: (segment: DramaSegment) => void;
    onGenerate: (segment: DramaSegment, model?: DramaModelChoice) => void;
    reprocessing: boolean;
    onReprocess: (segment: DramaSegment) => void;
    defaultVideoModel: DramaModelChoice;
    promptModel?: DramaModelChoice;
    /** 作品指定的视频分辨率；换模型时给不出的置灰。 */
    videoResolution?: string;
    onOpenCast: (castId: string) => void;
    onOpenAssets: () => void;
    /** 把本段投送到精修画布（已投送则定位），在画布上换首尾帧、延长或重新生成后采用回来。 */
    onOpenCanvas: (segment: DramaSegment, target?: "canvas" | "previs" | "timeline") => void;
    canvasOpening: boolean;
};

/**
 * 剧情段弹窗（生成节点）：上方是本段的生成控制（视频模型、时长、画幅与操作），
 * 接着是本段使用的参考资产（可逐个勾选）、生成依据回执与按时间排开的镜头脚本，最后是提交时发送的完整提示词；
 * 右侧固定本段视频、处理状态与版本记录。
 */
export function SegmentDialog({
    productionRevision,
    onGenerated,
    inline = false,
    filmstrip,
    detail,
    segmentIndex,
    focusPrompt,
    shotId,
    castById,
    aspectRatio,
    busy,
    videoBlockedReason: providedVideoBlockedReason,
    writing,
    reprocessing,
    defaultVideoModel,
    promptModel,
    videoResolution,
    onClose,
    onShowBudget,
    onShowJobs,
    onNavigate,
    onPatchShot,
    onInsertShot,
    onDeleteShot,
    onDiscussShot,
    onSavePrompt,
    onSaveReferences,
    onWritePrompt,
    onGenerate,
    onReprocess,
    onOpenCast,
    onOpenAssets,
    onOpenCanvas,
    canvasOpening,
}: Props) {
    const assetsBlockedReason = episodeAssetBlockReason(detail?.assetReadiness);
    const canWritePrompt = useUserStore((state) => !state.platformIdentity || Boolean(state.features.dramaEditor?.scopedOperations?.includes("segment.prompts")));
    const videoBlockedReason = assetsBlockedReason || providedVideoBlockedReason;
    const segments = detail?.segments || [];
    const position = segments.findIndex((item) => item.index === segmentIndex);
    const segment = position >= 0 ? segments[position] : undefined;
    const [selection, setSelection] = useState<SelectedReferencePlan>();
    const activePlan = segment && selection?.id === segment.id && selection.revision === segment.revision ? selection : undefined;
    const referenceSegment = segment && activePlan?.plan ? { ...segment, request: { ...segment.request, ...activePlan.plan } } : segment;
    const summary = referenceSegment && referenceSummary(referenceSegment.request);
    const dependency = segment && videoDependencySource(segments, segment);
    const shots = segment ? (detail?.shots || []).filter((shot) => shot.segmentIndex === segment.index) : [];
    const [previewSelection, setPreviewSelection] = useState<{ segmentId: string; take: DramaTake }>();
    const previewTake = previewSelection?.segmentId === segment?.id ? previewSelection?.take : undefined;
    const setPreviewTake = (take?: DramaTake) => setPreviewSelection(take && segment ? { segmentId: segment.id, take } : undefined);
    const [mobilePane, setMobilePane] = useState<"assets" | "editor" | "preview">("editor");
    const [historyOpen, setHistoryOpen] = useState(false);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [scriptPreview, setScriptPreview] = useState(false);
    const [editing, setEditing] = useState(Boolean(focusPrompt));
    const [finishingEdit, setFinishingEdit] = useState(false);
    const finishingEditRef = useRef(false);
    const [rewriteOpen, setRewriteOpen] = useState(false);
    const [previewExpanded, setPreviewExpanded] = useState(false);
    const [promptExpanded, setPromptExpanded] = useState(false);
    const promptSave = useRef<(() => Promise<void>) | null>(null);
    const { message } = useDramaApp();
    const editBarrier = useContext(DramaEditContext);
    const [assetsCollapsed, setAssetsCollapsed] = useState(false);
    const contentRef = useRef<HTMLElement>(null);
    const activeSegmentId = useRef(segment?.id);
    activeSegmentId.current = segment?.id;
    const takes = useQuery({
        queryKey: dramaKeys.takes(detail?.episode.projectId || "", "video", segment?.id || ""),
        queryFn: ({ signal }) => listDramaTakes(detail!.episode.projectId, segment!.id, "video", signal),
        enabled: Boolean(historyOpen && detail && segment),
        staleTime: 10_000,
    });
    const historyTake = takes.data?.takes.find((take) => (previewTake && !previewTake.current ? take.id === previewTake.id : take.current));
    useEffect(() => {
        setPreviewTake(undefined);
        setEditing(Boolean(focusPrompt));
        setFinishingEdit(false);
        finishingEditRef.current = false;
        setRewriteOpen(false);
    }, [segment?.id]);
    useEffect(() => {
        if (focusPrompt) setEditing(true);
    }, [focusPrompt]);
    useEffect(() => {
        if (shotId) {
            setSettingsOpen(true);
        }
    }, [shotId]);
    const previewResourceId = previewTake && !previewTake.current ? previewTake.resourceId : undefined;
    const toolbar =
        segment && detail ? (
            <SegmentToolbar
                key={JSON.stringify([segment.id, dramaChoiceKey(segment.videoModel), dramaChoiceKey(defaultVideoModel)])}
                onReferencePlan={setSelection}
                compact={inline}
                onRewrite={() => setRewriteOpen((value) => !value)}
                projectId={detail.episode.projectId}
                episodeId={detail.episode.id}
                episodeRevision={detail.episode.revision}
                productionRevision={productionRevision}
                onGenerated={onGenerated}
                segment={segment}
                aspectRatio={aspectRatio}
                busy={busy}
                videoBlockedReason={videoBlockedReason}
                assetsBlocked={Boolean(assetsBlockedReason)}
                writing={writing}
                defaultVideoModel={defaultVideoModel}
                videoResolution={videoResolution}
                onGenerate={(model) => onGenerate(segment, model)}
                onWritePrompt={() => onWritePrompt(segment)}
                canWritePrompt={canWritePrompt}
                onShowBudget={onShowBudget}
                onOpenAssets={onOpenAssets}
            />
        ) : null;
    const content =
        segment && detail ? (
            <div className="drama-sd">
                {!inline ? (
                    <header className="drama-sd-head">
                        <div className="min-w-0">
                            <div className="drama-eyebrow">
                                第 {detail.episode.number} 集 · 第 {segment.index + 1} / {segments.length} 段 · 镜头 {shots.length ? `${shots[0].position + 1}–${shots[shots.length - 1].position + 1}` : "—"}
                            </div>
                            <div className="drama-sd-title">
                                <h2>{segment.title}</h2>
                                <span className="drama-sdx-total">总时长 {secondsLabel(segment.durationMs)}</span>
                                <SegmentStatus segment={segment} />
                            </div>
                        </div>
                        <div className="drama-sd-nav">
                            <Dropdown
                                trigger={["click"]}
                                menu={{
                                    items: [
                                        { key: "previs", label: "3D 导演台", icon: <Box className="size-4" />, onClick: () => onOpenCanvas(segment, "previs") },
                                        { key: "timeline", label: "动画时间轴", icon: <Film className="size-4" />, onClick: () => onOpenCanvas(segment, "timeline") },
                                        { key: "canvas", label: "自由画布", icon: <Brush className="size-4" />, onClick: () => onOpenCanvas(segment, "canvas") },
                                    ],
                                }}
                            >
                                <Button className="drama-segment-tools" aria-label="精修镜头" title="精修镜头" icon={<Brush className="size-4" />} loading={canvasOpening}>
                                    精修镜头 <ChevronDown className="size-3.5" />
                                </Button>
                            </Dropdown>
                            <Tooltip title="上一段">
                                <Button icon={<ChevronLeft className="size-4" />} aria-label="上一段" disabled={position <= 0} onClick={() => onNavigate(segments[position - 1].index)} />
                            </Tooltip>
                            <Tooltip title="下一段">
                                <Button icon={<ChevronRight className="size-4" />} aria-label="下一段" disabled={position >= segments.length - 1} onClick={() => onNavigate(segments[position + 1].index)} />
                            </Tooltip>
                            {!inline ? <Button type="text" icon={<X className="size-4" />} aria-label="关闭" onClick={onClose} /> : null}
                        </div>
                    </header>
                ) : null}
                {inline ? (
                    <nav className="drama-console-pane-tabs">
                        <SegmentedControl
                            ariaLabel="片段工作区"
                            value={mobilePane}
                            onChange={(value) => {
                                setMobilePane(value);
                                setPreviewExpanded(false);
                                setPromptExpanded(false);
                            }}
                            options={[
                                { value: "assets", label: "资产" },
                                { value: "editor", label: "提示词" },
                                { value: "preview", label: "预览" },
                            ]}
                        />
                    </nav>
                ) : null}
                <VideoConsoleLayout
                    active={inline}
                    previewRatio={aspectRatio === "9:16" ? 9 / 16 : aspectRatio === "1:1" ? 1 : 16 / 9}
                    pane={mobilePane}
                    assetsCollapsed={inline && assetsCollapsed}
                    previewExpanded={previewExpanded}
                    promptExpanded={promptExpanded}
                >
                    {inline ? (
                        <aside className="drama-console-assets ep-console-assets thin-scrollbar" aria-label="本集全部资产">
                            <EpisodeAssets detail={detail} currentSegment={segment} castById={castById} collapsed={assetsCollapsed} onCollapse={() => setAssetsCollapsed((value) => !value)} onOpenAssets={onOpenAssets} />
                        </aside>
                    ) : null}
                    <main className={`drama-sdx-main thin-scrollbar${inline ? " video-console-editor" : ""}`} ref={contentRef} key={`editor:${segment.id}`}>
                        {inline ? (
                            <>
                                <header className="drama-console-editor-head ep-console-editor-heading">
                                    <strong>片段 {segment.index + 1}</strong>
                                    <div>
                                        <Button type="text" icon={<History />} onClick={() => setHistoryOpen(true)}>
                                            版本历史
                                        </Button>
                                        <Button type="text" icon={<FileText />} aria-pressed={scriptPreview} onClick={() => setScriptPreview((value) => !value)}>
                                            剧本预览
                                        </Button>
                                        <Button
                                            type="text"
                                            icon={editing ? <Check /> : <Pencil />}
                                            disabled={!editing && (busy || segment.promptStatus === "running" || segment.promptStatus === "queued")}
                                            loading={finishingEdit}
                                            onClick={() => {
                                                if (!editing) setEditing(true);
                                                else if (!finishingEditRef.current) {
                                                    finishingEditRef.current = true;
                                                    setFinishingEdit(true);
                                                    void (editBarrier ? editBarrier.flush() : promptSave.current?.() || Promise.resolve())
                                                        .then(() => {
                                                            if (activeSegmentId.current === segment.id) setEditing(false);
                                                        })
                                                        .catch((reason) => {
                                                            message.error(reason instanceof Error ? reason.message : "保存失败");
                                                        })
                                                        .finally(() => {
                                                            if (activeSegmentId.current === segment.id) {
                                                                finishingEditRef.current = false;
                                                                setFinishingEdit(false);
                                                            }
                                                        });
                                                }
                                            }}
                                        >
                                            {editing ? "保存" : "编辑"}
                                        </Button>
                                    </div>
                                </header>
                                <div className="drama-console-reference-strip" aria-label="当前片段引用资产">
                                    <button type="button" className="drama-console-reference-count" aria-label="片段参考与设置" title={summary?.summary + " · 调整本段参考"} onClick={() => setSettingsOpen(true)}>
                                        <Settings2 size={14} />
                                        <span>
                                            {activePlan && !activePlan.plan ? "已保存模型" : summary?.counts}
                                            {summary && (summary.text > 0 || summary.reserved) && <small>{[summary.reserved ? "尾帧预留 1" : "", summary.text ? "仅文字 " + summary.text : ""].filter(Boolean).join(" · ")}</small>}
                                        </span>
                                    </button>
                                    {referenceSegment?.request.references.map((ref) => {
                                        const status = referenceStatus(referenceSegment.request, ref);
                                        const resourceId = ref.resourceId || castById.get(ref.castId)?.imageResourceId;
                                        return (
                                            <span
                                                className="drama-console-reference-thumb"
                                                key={ref.castId || ref.resourceId}
                                                title={`${ref.name} · ${ref.sent ? status : status + " · " + referenceMissingReason(referenceSegment, castById.get(ref.castId), ref.resourceId)}`}
                                            >
                                                <button type="button" aria-label={`查看引用 ${ref.name}`} onClick={() => setSettingsOpen(true)}>
                                                    <MediaThumb resourceId={resourceId} alt={ref.name} fallback={<Box />} />
                                                    {!ref.sent && <small>{status}</small>}
                                                </button>
                                                <button
                                                    className="drama-console-reference-remove"
                                                    type="button"
                                                    aria-label={`移除引用 ${ref.name}`}
                                                    disabled={busy}
                                                    onClick={() => void onSaveReferences(segment, removeReference(segment, ref)).catch((reason) => message.error(reason instanceof Error ? reason.message : "引用保存失败"))}
                                                >
                                                    <X />
                                                </button>
                                            </span>
                                        );
                                    })}
                                </div>
                            </>
                        ) : null}
                        {!inline ? toolbar : null}
                        {!inline ? (
                            <ReferenceBoard
                                projectId={detail.episode.projectId}
                                segment={referenceSegment ?? segment}
                                shots={shots}
                                castById={castById}
                                busy={busy}
                                onSave={(patch) => onSaveReferences(segment, patch)}
                                onOpenCast={onOpenCast}
                                onOpenAssets={onOpenAssets}
                            />
                        ) : null}
                        <div className={`drama-console-prompt-body${inline && scriptPreview ? " is-script-open" : ""}`}>
                            <div className="drama-console-prompt-shell">
                                {inline ? (
                                    <Button
                                        className="drama-console-prompt-expand"
                                        type="text"
                                        icon={promptExpanded ? <Minimize2 /> : <Maximize2 />}
                                        aria-label={promptExpanded ? "收起提示词" : "展开提示词"}
                                        title={promptExpanded ? "收起提示词" : "展开提示词"}
                                        onClick={() => {
                                            setPromptExpanded((value) => !value);
                                            setPreviewExpanded(false);
                                        }}
                                    />
                                ) : null}
                                <SegmentPrompt
                                    compact={inline}
                                    assetsBlocked={Boolean(assetsBlockedReason)}
                                    editing={!inline || editing}
                                    rewriteOpen={!inline || rewriteOpen}
                                    saveRef={promptSave}
                                    segment={referenceSegment ?? segment}
                                    projectId={detail.episode.projectId}
                                    episodeId={detail.episode.id}
                                    promptModel={promptModel}
                                    castById={castById}
                                    disabled={busy}
                                    writing={writing}
                                    onSave={(override, basis, candidateBaseline) => onSavePrompt(basis, override, candidateBaseline)}
                                    onWrite={() => onWritePrompt(segment)}
                                    canWritePrompt={canWritePrompt}
                                />
                            </div>
                            {inline && scriptPreview ? <ConsoleScriptPreview detail={detail} segment={segment} onClose={() => setScriptPreview(false)} /> : null}
                        </div>
                        {!inline ? <SegmentReceipt segment={referenceSegment ?? segment} blockedReason={videoBlockedReason} /> : null}
                        <ConsoleDrawer inline={inline} open={settingsOpen} onClose={() => setSettingsOpen(false)} title="片段设置">
                            {inline ? (
                                <ReferenceBoard
                                    projectId={detail.episode.projectId}
                                    segment={referenceSegment ?? segment}
                                    shots={shots}
                                    castById={castById}
                                    busy={busy}
                                    onSave={(patch) => onSaveReferences(segment, patch)}
                                    onOpenCast={onOpenCast}
                                    onOpenAssets={onOpenAssets}
                                />
                            ) : null}
                            <SegmentReceipt segment={referenceSegment ?? segment} blockedReason={videoBlockedReason} />
                            <section className="drama-console-advanced">
                                <h4>
                                    段内镜头 <span>{shots.length}</span>
                                </h4>
                                <ol className="drama-sdx-shots">
                                    {shots.map((item, index) => (
                                        <ShotCard
                                            key={item.id}
                                            shot={item}
                                            baseline={{ expectedEpisodeRevision: detail.episode.revision, expectedSegmentRevision: segment.revision, expectedSegmentId: segment.id }}
                                            number={index + 1}
                                            startMs={shots.slice(0, index).reduce((sum, previous) => sum + previous.durationMs, 0)}
                                            castById={castById}
                                            editing={item.id === shotId}
                                            busy={busy}
                                            deletable={shots.length > 1}
                                            onEdit={() => onNavigate(segment.index, item.id === shotId ? undefined : item.id)}
                                            onPatch={(patch) => onPatchShot(item, patch)}
                                            onInsert={onInsertShot ? (where) => onInsertShot(item, where) : undefined}
                                            onDelete={onDeleteShot ? () => onDeleteShot(item) : undefined}
                                            onDiscuss={onDiscussShot ? () => onDiscussShot(item) : undefined}
                                        />
                                    ))}
                                </ol>
                            </section>
                            <Dropdown
                                trigger={["click"]}
                                menu={{
                                    items: [
                                        { key: "previs", label: "3D 导演台", onClick: () => onOpenCanvas(segment, "previs") },
                                        { key: "timeline", label: "动画时间轴", onClick: () => onOpenCanvas(segment, "timeline") },
                                        { key: "canvas", label: "自由画布", onClick: () => onOpenCanvas(segment, "canvas") },
                                    ],
                                }}
                            >
                                <Button icon={<Brush />} loading={canvasOpening}>
                                    精修镜头
                                </Button>
                            </Dropdown>
                        </ConsoleDrawer>
                        {inline ? <div className="drama-console-generation">{toolbar}</div> : null}
                    </main>
                    <aside className={`drama-sdx-side thin-scrollbar${inline ? " video-source-monitor" : ""}`} aria-label="本段视频" key={`preview:${segment.id}`}>
                        {!inline ? (
                            <div className="drama-sdx-side-head">
                                <strong>第 {segment.index + 1} 段视频</strong>
                                <SegmentStatus segment={segment} />
                                <Button type="text" icon={<History />} onClick={() => setHistoryOpen(true)}>
                                    版本历史
                                </Button>
                            </div>
                        ) : (
                            <Button
                                className="drama-console-preview-expand"
                                type="text"
                                icon={previewExpanded ? <Minimize2 /> : <Maximize2 />}
                                aria-label={previewExpanded ? "恢复预览位置" : "放大预览（单独一列）"}
                                title={previewExpanded ? "恢复预览位置" : "放大预览（单独一列）"}
                                onClick={() => {
                                    setPreviewExpanded((value) => !value);
                                    setPromptExpanded(false);
                                }}
                            />
                        )}
                        <SegmentVideo segment={segment} aspectRatio={aspectRatio} previewResourceId={previewResourceId} />
                        {previewResourceId && previewTake ? (
                            <div className="drama-sdx-preview-banner" role="status">
                                <span>
                                    正在预览 V{previewTake.version}
                                    {previewTake.contentDurationMs ? ` · 正片标记 ${previewTake.contentDurationMs / 1000} 秒` : " · 全段素材"}
                                    {previewTake.model ? ` · ${shortModelName(previewTake.model)}` : ""}
                                    ，当前版本未改
                                </span>
                                <Button size="small" onClick={() => setPreviewTake(undefined)}>
                                    回到当前版本
                                </Button>
                            </div>
                        ) : null}
                        {segment.videoStatus === "failed" && segment.videoError ? (
                            <div className="drama-sd-error">
                                <strong>{segment.videoReprocessable ? "视频已生成，后处理失败" : "视频生成失败"}</strong>
                                <span>{segment.videoError}</span>
                                {segment.videoReprocessable ? (
                                    <>
                                        <span>重新处理只针对这条已生成的视频，不会重新生成或扣费。</span>
                                        <div className="drama-sd-error-actions">
                                            <Button size="small" icon={<RotateCcw className="size-3.5" />} loading={reprocessing} disabled={busy} onClick={() => onReprocess(segment)}>
                                                重新处理视频
                                            </Button>
                                        </div>
                                    </>
                                ) : null}
                            </div>
                        ) : null}
                        {segment.videoStatus === "queued" && (segment.videoWait || segment.videoJob?.queueState === "held") ? (
                            <div className="drama-sd-error is-wait" role="status">
                                <strong>视频尚未提交</strong>
                                <span>{segment.videoWait || "旧任务未放行，不会自动提交"}</span>
                                {dependency ? (
                                    <Button size="small" onClick={() => onNavigate(dependency.index)}>
                                        查看第 {dependency.index + 1} 段{dependency.videoStatus === "failed" ? "失败原因" : ""}
                                    </Button>
                                ) : (
                                    onShowJobs && (
                                        <Button size="small" onClick={onShowJobs}>
                                            查看本集任务
                                        </Button>
                                    )
                                )}
                            </div>
                        ) : null}
                        <AppDrawer open={historyOpen} onClose={() => setHistoryOpen(false)} title="版本历史" size="large" destroyOnHidden rootClassName="drama-root">
                            {takes.data?.takes.length ? (
                                <dl className="drama-sdx-facts">
                                    <div>
                                        <dt>当前版默认入片</dt>
                                        <dd>{segmentCutDurationLabel(segment)}</dd>
                                    </div>
                                    {segment.videoJob?.settledPoints != null ? (
                                        <div>
                                            <dt>上次花费</dt>
                                            <dd>{dramaSettledPoints(segment.videoJob?.settledPoints, segment.videoJob?.fundsState)}</dd>
                                        </div>
                                    ) : null}
                                </dl>
                            ) : takes.isSuccess ? (
                                <p className="drama-console-history-empty">暂无版本记录</p>
                            ) : null}
                            {takes.isPending && (
                                <p className="drama-console-history-empty" role="status">
                                    正在读取版本记录…
                                </p>
                            )}
                            {historyTake && !takes.isError && <TakeReferenceImages segment={segment} take={historyTake} />}
                            <DramaTakeList
                                projectId={detail.episode.projectId}
                                ownerId={segment.id}
                                kind="video"
                                previewTakeId={previewTake?.id}
                                onPreview={setPreviewTake}
                                switchCurrent={{ episodeId: detail.episode.id, segmentIndex: segment.index, expectedRevision: segment.revision, expectedEpisodeRevision: detail.episode.revision, expectedSegmentId: segment.id }}
                            />
                        </AppDrawer>
                    </aside>
                    {inline && filmstrip ? (
                        <>
                            <div className="drama-console-filmstrip video-console-timeline">{filmstrip}</div>
                        </>
                    ) : null}
                </VideoConsoleLayout>
            </div>
        ) : null;
    if (inline)
        return (
            <div className="drama-segment-console" aria-label="当前片段制作台">
                {content}
            </div>
        );
    return (
        <AppModal
            open={Boolean(segment)}
            afterOpenChange={(open) => {
                if (!open || !focusPrompt) return;
                const target = contentRef.current?.querySelector<HTMLElement>('.drama-sdx-editor [role="textbox"], .drama-sdx-editor textarea') ?? contentRef.current?.querySelector<HTMLElement>(".drama-sdx-prompt");
                target?.scrollIntoView({ block: "center" });
                target?.focus({ preventScroll: true });
            }}
            onCancel={onClose}
            footer={null}
            title={null}
            closable={false}
            flush
            centered
            width="min(1360px, calc(100vw - 48px))"
            rootClassName="drama-root drama-sd-root"
            aria-label={segment ? `第 ${segment.index + 1} 段` : "剧情段"}
        >
            {content}
        </AppModal>
    );
}

/** 生成控制条：本段视频模型（只对本段生效）、时长与画幅，以及撰写提示词、复制全文与生成视频。 */
function SegmentToolbar({
    onReferencePlan,
    compact = false,
    onRewrite,
    projectId,
    episodeId,
    episodeRevision,
    productionRevision,
    onGenerated,
    segment,
    aspectRatio,
    busy,
    videoBlockedReason,
    assetsBlocked,
    writing,
    defaultVideoModel,
    videoResolution,
    onGenerate,
    onWritePrompt,
    canWritePrompt,
    onShowBudget,
    onOpenAssets,
}: {
    onReferencePlan: (selection?: SelectedReferencePlan) => void;
    compact?: boolean;
    onRewrite?: () => void;
    projectId: string;
    episodeId: string;
    episodeRevision: number;
    productionRevision: number;
    onGenerated: () => void;
    segment: DramaSegment;
    aspectRatio: string;
    busy: boolean;
    videoBlockedReason?: string;
    assetsBlocked: boolean;
    writing: boolean;
    defaultVideoModel: DramaModelChoice;
    videoResolution?: string;
    onGenerate: (model?: DramaModelChoice) => void;
    onWritePrompt: () => void;
    canWritePrompt: boolean;
    onShowBudget?: () => void;
    onOpenAssets: () => void;
}) {
    const { message } = useDramaApp();
    const baseline = segment.videoModel?.logicalModelId || segment.videoModel?.modelKey ? segment.videoModel : defaultVideoModel;
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const barrier = useContext(DramaEditContext);
    const [choice, setChoice] = useState<DramaModelChoice>(baseline);
    const changed = dramaChoiceKey(choice) !== dramaChoiceKey(baseline);
    const config = useEffectiveConfig();
    const catalogQuery = useDramaModelCatalog(true, "video");
    const chosenOption = dramaVideoOptionFor(catalogQuery.data?.options.video, choice);
    const chosenAudioLimit = changed ? chosenOption?.maxAudios : segment.request.modelMaxAudios;
    // 本段实际出片分辨率：没换模型用服务端预演结果；换了模型且新模型给不出作品分辨率时，按模型默认。
    const supportedResolution = dramaVideoResolutionValue(chosenOption, videoResolution);
    const effectiveResolution = changed ? supportedResolution || chosenOption?.defaultVideoResolution || "" : segment.request.resolution || supportedResolution || chosenOption?.defaultVideoResolution || "";
    const resolutionFallback = Boolean(changed && videoResolution && chosenOption && !supportedResolution);
    // 受管作品由同一段预演校验素材、模式和价格。通用画布默认规格可能是另一种输入模式。
    const requirements = platformIdentity ? undefined : dramaSegmentVideoRequirements(segment.request, chosenOption, changed, videoResolution);
    const quoteMissing = dramaSegmentUnsupported(config, choice, requirements);
    const capabilityIssue = catalogQuery.isPending
        ? "正在读取视频模型能力"
        : catalogQuery.isError
          ? "视频模型目录读取失败，请重试"
          : !chosenOption
            ? "当前账号没有可用的所选视频模型"
            : !(platformIdentity && changed) && (!segment.request.operation || segment.request.seconds <= 0)
              ? "本段实际生成参数尚未就绪，请先核对模型与引用"
              : undefined;
    const action = useDramaActionPreview(
        projectId,
        `segment:${segment.id}`,
        platformIdentity && !segment.videoJob?.preparingTail && !videoBlockedReason && !capabilityIssue && !barrier?.changed() ? dramaSegmentGenerationInput(productionRevision, episodeId, episodeRevision, [segment], changed ? choice : undefined) : null,
        onGenerated,
        compact && segmentTailWait(segment) ? "previous_tail_pending" : undefined,
    );
    // 使用当前单段询价返回的参考分配，不另发请求，也不覆盖已保存的模型。
    const plan = changed && platformIdentity ? action.preview?.effects?.referencePlan : undefined;
    useEffect(() => {
        onReferencePlan(changed && platformIdentity ? { id: segment.id, revision: segment.revision, plan } : undefined);
        return () => onReferencePlan(undefined);
    }, [onReferencePlan, changed, platformIdentity, plan, segment.id, segment.revision]);
    const generationKey = JSON.stringify({ projectId, episodeId, id: segment.id, index: segment.index, choice });
    const latestGenerationKey = useRef(generationKey);
    latestGenerationKey.current = generationKey;
    const generate = async () => {
        try {
            if (videoBlockedReason) return;
            if (platformIdentity) {
                if (barrier?.changed()) {
                    const clickedKey = latestGenerationKey.current;
                    let saved = false;
                    const assertCurrent = () => {
                        if (latestGenerationKey.current !== clickedKey || (saved && barrier.changed())) throw new Error("片段或编辑内容已变化，本次未提交生成");
                    };
                    await action.execute({
                        assertCurrent,
                        prepare: async () => {
                            const savedSegments = await barrier.flush();
                            saved = true;
                            return readSavedDramaSegmentGeneration(projectId, episodeId, [{ id: segment.id, index: segment.index, revision: segment.revision }], changed ? choice : undefined, assertCurrent, savedSegments);
                        },
                    });
                } else await action.execute();
                message.success("本段视频已提交，可在任务中查看进度");
            } else {
                await barrier?.flush();
                onGenerate(changed ? choice : undefined);
            }
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "提交失败");
        }
    };
    const running = segment.videoJob?.preparingTail || mediaBusy(segment.videoStatus);
    const writingNow = segment.promptStatus === "queued" || segment.promptStatus === "running";
    const sent = [segment.request.header, segment.videoPrompt.trim()].filter(Boolean).join("\n\n");
    const unsupportedNumbers = (plan?.referenceAttachmentsOnly ?? segment.request.referenceAttachmentsOnly) && referenceUsage(segment.videoPrompt, 0).unknown.length > 0;
    const quote = barrier?.changed() ? "保存后估价" : action.quoteLabel;
    const generateLabel = running
        ? segment.videoStatus === "queued" && segment.videoWait
            ? videoWaitLabel(segment.videoWait)
            : segment.request.firstFramePending
              ? `排队中 · 等第 ${segment.index} 段`
              : "视频生成中"
        : segment.videoResourceId && segment.videoStatus !== ""
          ? "重新生成视频"
          : "生成本段视频";
    return (
        <section className={`drama-sdx-toolbar${compact ? " is-console-toolbar" : ""}`} aria-label="生成设置">
            <div className="drama-sdx-toolbar-row">
                <DramaModelPicker capability="video" size="sm" value={choice} onChange={setChoice} placeholder="视频模型" showPrice={!platformIdentity && !compact} className="drama-sdx-model" aspectRatio={aspectRatio} requirements={requirements} />
                <Tooltip title={segment.request.maxVideoSeconds ? `按本段镜头时长生成；模型单次最长 ${segment.request.maxVideoSeconds} 秒` : "按本段镜头时长生成"}>
                    <span className="drama-sdx-chip">{segment.request.seconds ? `${segment.request.seconds}s` : secondsLabel(segment.durationMs)}</span>
                </Tooltip>
                <Tooltip title="画幅随作品设置，开工后不能修改">
                    <span className={`drama-sdx-chip${compact ? " drama-console-ratio-duplicate" : ""}`}>{aspectRatio}</span>
                </Tooltip>
                <Tooltip title="本段实际出片分辨率">
                    <span className="drama-sdx-chip">{effectiveResolution ? formatVideoResolutionLabel(effectiveResolution) : "模型默认"}</span>
                </Tooltip>
                {changed ? <span className="drama-sdx-chip is-accent">本段换模型</span> : null}
                {platformIdentity && quote && (
                    <span className="drama-sdx-chip drama-console-quote" title={quote}>
                        {quote}
                    </span>
                )}
            </div>
            <div className="drama-sdx-toolbar-row">
                <Button
                    size="small"
                    className="drama-console-ai"
                    icon={compact ? <Sparkles className="size-3.5" /> : <PenLine className="size-3.5" />}
                    title={!canWritePrompt ? "当前环境未开启模型生成，可手工编辑提示词" : segment.videoPrompt ? "AI 改写提示词" : "AI 撰写提示词"}
                    loading={writing}
                    disabled={busy || writingNow || !canWritePrompt}
                    onClick={compact && segment.videoPrompt ? onRewrite : onWritePrompt}
                >
                    {compact ? (segment.videoPrompt ? "改写" : "撰写") : segment.promptStatus === "none" ? "AI 撰写提示词" : "AI 重新撰写（可选）"}
                </Button>
                <Button
                    size="small"
                    className={compact ? "drama-console-copy" : undefined}
                    icon={<Copy className="size-3.5" />}
                    disabled={!segment.videoPrompt}
                    onClick={() =>
                        void navigator.clipboard.writeText(sent).then(
                            () => message.success("已复制提示词"),
                            () => message.error("复制失败"),
                        )
                    }
                >
                    复制提示词
                </Button>
                <span className="drama-sdx-spacer" />
                <Button
                    type={videoBlockedReason ? "default" : "primary"}
                    className="drama-console-generate"
                    size="small"
                    icon={running ? <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" /> : <Play className="size-3.5" />}
                    disabled={
                        busy ||
                        Boolean(videoBlockedReason || capabilityIssue) ||
                        !promptReady(segment) ||
                        running ||
                        (!(platformIdentity && changed) && Boolean(segment.request.unknownReferences?.length)) ||
                        (!changed && unsupportedNumbers) ||
                        quoteMissing ||
                        (platformIdentity && !(barrier?.changed() ? action.canPrepare : action.canExecute))
                    }
                    loading={action.busy}
                    onClick={() => void generate()}
                >
                    {segment.videoJob?.preparingTail ? "准备尾帧中" : compact && !running ? "生成视频" : generateLabel}
                </Button>
            </div>
            {videoBlockedReason ? (
                <p className="drama-sdx-hint flex items-center gap-2">
                    {videoBlockedReason}
                    {assetsBlocked ? (
                        <button type="button" className="drama-text-action" onClick={onOpenAssets}>
                            查看本集资产
                        </button>
                    ) : onShowBudget ? (
                        <button type="button" className="drama-text-action" onClick={onShowBudget}>
                            查看整剧预算
                        </button>
                    ) : null}
                </p>
            ) : !promptReady(segment) && !running ? (
                <p className="drama-sdx-hint">提示词就绪后才能生成视频</p>
            ) : null}
            {capabilityIssue && !videoBlockedReason ? (
                <p role="status" className="drama-sg-note">
                    {capabilityIssue}
                    {catalogQuery.isError ? (
                        <Button size="small" onClick={() => void catalogQuery.refetch()}>
                            重新读取
                        </Button>
                    ) : null}
                </p>
            ) : null}
            {platformIdentity && ((!videoBlockedReason && !capabilityIssue) || action.pending) ? action.notice : null}
            {changed && chosenAudioLimit !== undefined ? <p className="drama-sdx-hint">所选模型{chosenAudioLimit ? `最多支持 ${chosenAudioLimit} 个参考音色` : "不支持参考音色"}；参考面板的发送状态在模型应用后更新。</p> : null}
            {resolutionFallback ? (
                <p className="drama-sdx-hint">
                    新模型不支持 {videoResolution ? formatVideoResolutionLabel(videoResolution) : ""}，本段按模型默认{chosenOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(chosenOption.defaultVideoResolution)}` : ""}出片。
                </p>
            ) : null}
            {quoteMissing && !running && !videoBlockedReason && !capabilityIssue ? <p className="drama-sdx-hint is-error">{SEGMENT_UNSUPPORTED_HINT}</p> : null}
            {!segment.request.referenceAttachmentsOnly && segment.request.unknownReferences?.length ? <p className="drama-sdx-hint is-error">提示词里的 {segment.request.unknownReferences.join("、")} 不是本段的参考图，改正编号后才能生成视频</p> : null}
        </section>
    );
}

function ConsoleDrawer({ inline, open, onClose, title, children }: { inline: boolean; open: boolean; onClose: () => void; title: string; children: ReactNode }) {
    return inline ? (
        <AppDrawer open={open} onClose={onClose} title={title} size="large" forceRender destroyOnHidden={false} rootClassName="drama-root">
            {children}
        </AppDrawer>
    ) : (
        <>{children}</>
    );
}

function ConsoleScriptPreview({ detail, segment, onClose }: { detail: DramaEpisodeDetail; segment: DramaSegment; onClose: () => void }) {
    const sources = useQueries({
        queries: (detail.chapters || []).map((chapter) => ({
            queryKey: dramaKeys.resource(detail.episode.projectId, "chapter", chapter.id),
            queryFn: ({ signal }: { signal: AbortSignal }) => getDramaChapter(detail.episode.projectId, chapter.id, signal),
            staleTime: 300_000,
        })),
    });
    const quotes = detail.shots
        .filter((shot) => segment.shotIds.includes(shot.id))
        .map((shot) => shot.sourceQuote.trim())
        .filter(Boolean);
    return (
        <aside className="drama-console-script-preview thin-scrollbar" aria-label="本集剧本预览">
            <header>
                <strong>剧本预览</strong>
                <Button type="text" size="small" icon={<X />} aria-label="关闭剧本预览" onClick={onClose} />
            </header>
            {sources.length ? (
                sources.map((source, index) => (
                    <section key={detail.chapters[index].id}>
                        <h3>{detail.chapters[index].title}</h3>
                        {source.isPending ? (
                            <DramaContentSkeleton kind="document" />
                        ) : source.isError ? (
                            <Button type="text" onClick={() => void source.refetch()}>
                                重新读取原文
                            </Button>
                        ) : (
                            source.data.chapter.sourceText
                                .split(/\n\s*\n/)
                                .filter((text) => text.trim())
                                .map((text, paragraph) => (
                                    <article key={paragraph} data-current={quotes.some((quote) => text.includes(quote))}>
                                        {text}
                                    </article>
                                ))
                        )}
                    </section>
                ))
            ) : (
                <>
                    <h3>{detail.episode.title}</h3>
                    {detail.shots.map((shot) => (
                        <article key={shot.id}>
                            <strong>{shot.scene || `镜头 ${shot.position + 1}`}</strong>
                            {shot.action ? <p>{shot.action}</p> : null}
                            {shot.dialogue ? (
                                <p>
                                    {shot.speaker ? `${shot.speaker}：` : ""}
                                    {shot.dialogue}
                                </p>
                            ) : null}
                        </article>
                    ))}
                </>
            )}
        </aside>
    );
}

type ReceiptRow = { tone: "ok" | "warn" | "info"; label: string; value: ReactNode };

/** 生成依据回执：本段实际会发送什么、按什么方式生成；与提交时同一函数计算。 */
function SegmentReceipt({ segment, blockedReason }: { segment: DramaSegment; blockedReason?: string }) {
    const { request } = segment;
    const references = request.references.length;
    const sent = request.references.filter((ref) => ref.sent).length;
    const promptText =
        segment.promptStatus === "conflict" || segment.promptStatus === "review"
            ? "需要核对"
            : segment.custom
              ? "已手动改写"
              : { none: "未撰写", queued: "排队撰写", running: "撰写中", ready: "已就绪", stale: "需要核对", failed: "撰写失败", skipped: "已撤出撰写队列" }[segment.promptStatus];
    // 读到视频模型能力时才有画面与声音参数（aspectRatio 与它们一起填写）。
    const outputRows: ReceiptRow[] = request.aspectRatio
        ? [
              {
                  tone: request.size || request.resolution ? "ok" : "warn",
                  label: "画面",
                  value: request.resolution ? `${request.aspectRatio}（按 ${request.resolution} 出片）` : request.size ? request.aspectRatio : `${request.aspectRatio}（所选模型给不出这个画幅）`,
              },
              { tone: request.generateAudio ? "ok" : "warn", label: "声音", value: request.generateAudio ? "模型同步生成对白与音效" : "所选模型不出声，本段视频没有对白与音效" },
          ]
        : [];
    const rows: ReceiptRow[] = [
        { tone: sent === references ? "ok" : "warn", label: "参考图实发", value: `${sent}/${references} 张` },
        ...(request.firstFrameResourceId
            ? [
                  {
                      tone: "ok" as const,
                      label: request.tailFrameAsReference ? "开场参考" : "首帧",
                      value: `第 ${segment.index} 段正片尾帧`,
                  },
              ]
            : []),
        { tone: "info", label: "生成方式", value: OPERATION_LABEL[request.operation] },
        { tone: "info", label: "时长", value: `${request.seconds || Math.round(segment.durationMs / 1000)} 秒${request.maxVideoSeconds ? `（模型单次最长 ${request.maxVideoSeconds} 秒）` : ""}` },
        ...outputRows,
        { tone: "info", label: "视频模型", value: segment.videoModel?.label || "作品默认" },
        { tone: promptReady(segment) ? "ok" : "warn", label: "提示词", value: promptText },
    ];
    return (
        <section className="drama-sdx-receipt" aria-label="本段生成设置">
            <strong>本段生成设置</strong>
            <ul>
                {rows.map((row) => (
                    <li key={row.label} className={`is-${row.tone}`}>
                        {row.tone === "ok" ? <Check className="size-3.5" aria-hidden /> : row.tone === "warn" ? <AlertTriangle className="size-3.5" aria-hidden /> : <Info className="size-3.5" aria-hidden />}
                        <span>{row.label}：</span>
                        <b>{row.value}</b>
                    </li>
                ))}
                {request.reviewNotes?.map((note) => (
                    <li key={note} className="is-info">
                        <Info className="size-3.5" aria-hidden />
                        <span>审片提示</span>
                        <b>{note}</b>
                    </li>
                ))}
                {blockedReason || request.warning ? (
                    <li className="is-warn">
                        <AlertTriangle className="size-3.5" aria-hidden />
                        <b>{blockedReason || request.warning}</b>
                    </li>
                ) : null}
            </ul>
        </section>
    );
}

/** 文本里出现的设定名高亮显示，方便核对镜头里的人物、道具与场景。 */
function HighlightCast({ text, names }: { text: string; names: string[] }) {
    if (!text || !names.length) return <>{text}</>;
    const pattern = new RegExp(`(${names.map((name) => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "g");
    return (
        <>
            {text.split(pattern).map((part, index) =>
                names.includes(part) ? (
                    <mark key={index} className="drama-sdx-mention">
                        {part}
                    </mark>
                ) : (
                    part
                ),
            )}
        </>
    );
}

/** 一个镜头：类型、时间段与操作，下面直接列出景别、运镜、画面、动作与台词；编辑时展开表单。 */
function ShotCard({
    shot,
    baseline,
    number,
    startMs,
    castById,
    editing,
    busy,
    deletable,
    onEdit,
    onPatch,
    onInsert,
    onDelete,
    onDiscuss,
}: {
    shot: DramaShot;
    baseline: DramaShotEditBaseline;
    number: number;
    startMs: number;
    castById: Map<string, DramaCast>;
    editing: boolean;
    busy: boolean;
    deletable: boolean;
    onEdit: () => void;
    onPatch: (patch: DramaShotPatch) => Promise<ShotSaveResult>;
    onInsert?: (where: "before" | "after") => void;
    onDelete?: () => void;
    onDiscuss?: () => void;
}) {
    const { modal } = useDramaApp();
    const names = useMemo(
        () =>
            [...castById.values()]
                .map((cast) => cast.name)
                .filter((name) => name.length >= 2)
                .sort((left, right) => right.length - left.length),
        [castById],
    );
    const rows: Array<[string, string]> = [
        ["景别", [shot.shotSize, shot.camera ? `运镜 ${shot.camera}` : "", shot.transition && shot.transition !== "cut" && shot.position > 0 ? `转场 ${TRANSITION_LABEL[shot.transition]}` : ""].filter(Boolean).join(" · ")],
        ["场景", shot.scene],
        ["画面", shot.imagePrompt],
        ["动作", shot.action],
        ["运动", shot.videoPrompt],
        ["对白", shot.dialogue ? `${shot.speaker || "旁白"}：${shot.dialogue}` : "无"],
    ];
    return (
        <li className={`drama-sdx-shot ${editing ? "is-editing" : ""}`}>
            <div className="drama-sdx-shot-head">
                <b className="drama-sdx-shot-index">{number}</b>
                <span className="drama-sdx-chip">{shot.dialogue ? "对话镜头" : "动作镜头"}</span>
                <span className="drama-sdx-shot-time">
                    {secondsLabel(startMs)}–{secondsLabel(startMs + shot.durationMs)}
                </span>
                <span className="drama-sdx-shot-duration">{secondsLabel(shot.durationMs)}</span>
                <span className="drama-sdx-spacer" />
                {onDiscuss ? (
                    <Button size="small" type="text" icon={<MessageCircle className="size-3.5" />} disabled={busy} onClick={onDiscuss}>
                        与 Studio 助手讨论
                    </Button>
                ) : null}
                {onInsert ? (
                    <Tooltip title="在后面插入空镜头">
                        <Button size="small" icon={<Plus className="size-3.5" />} disabled={busy} onClick={() => onInsert("after")}>
                            镜
                        </Button>
                    </Tooltip>
                ) : null}
                {onDelete ? (
                    <Tooltip title={deletable ? "删除镜头" : "剧情段唯一的镜头不能删"}>
                        <Button
                            size="small"
                            icon={<Trash2 className="size-3.5" />}
                            aria-label="删除镜头"
                            disabled={busy || !deletable}
                            onClick={() =>
                                modal.confirm({
                                    title: `删除镜头 ${number}？`,
                                    content: "删除后本段提示词与视频需要重新生成。",
                                    okText: "删除",
                                    okButtonProps: { danger: true },
                                    cancelText: "取消",
                                    centered: true,
                                    onOk: onDelete,
                                })
                            }
                        />
                    </Tooltip>
                ) : null}
                <Button size="small" type={editing ? "primary" : "default"} icon={<Pencil className="size-3.5" />} aria-pressed={editing} onClick={onEdit}>
                    {editing ? "完成" : "编辑"}
                </Button>
            </div>
            {editing ? (
                <ShotEditor key={shot.id} shot={shot} baseline={baseline} onPatch={onPatch} />
            ) : (
                <dl className="drama-sdx-shot-body">
                    {rows
                        .filter(([, value]) => value)
                        .map(([label, value]) => (
                            <div key={label}>
                                <dt>{label}</dt>
                                <dd>
                                    <HighlightCast text={value} names={names} />
                                </dd>
                            </div>
                        ))}
                </dl>
            )}
        </li>
    );
}

/** 正文里引用到的参考图编号，以及不属于本段的编号（超出参考图数量）。 */
function referenceUsage(text: string, count: number) {
    const used = new Set<number>();
    const unknown: string[] = [];
    for (const match of text.matchAll(DRAMA_IMAGE_REFERENCE_TOKEN)) {
        const number = Number(match[1]);
        if (number >= 1 && number <= count) used.add(number);
        else if (!unknown.includes(`参考图${match[1]}`)) unknown.push(`参考图${match[1]}`);
    }
    return { used, unknown };
}

/**
 * 完整视频提示词：与画布视频节点的提示词面板一致，正文里的“参考图N”显示为带缩略图的引用，输入 @ 可插入本段参考图。
 * 提交时按所选模型的实际图片顺序编译引用编号；编辑内容保留本段的资产编号。
 */
function SegmentPrompt({
    compact = false,
    assetsBlocked,
    editing = true,
    rewriteOpen = true,
    saveRef,
    segment,
    projectId,
    episodeId,
    promptModel,
    castById,
    disabled,
    writing,
    onSave,
    onWrite,
    canWritePrompt,
}: {
    compact?: boolean;
    assetsBlocked: boolean;
    editing?: boolean;
    rewriteOpen?: boolean;
    saveRef?: { current: (() => Promise<void>) | null };
    segment: DramaSegment;
    projectId: string;
    episodeId: string;
    promptModel?: DramaModelChoice;
    castById: Map<string, DramaCast>;
    disabled: boolean;
    writing: boolean;
    onSave: (override: string, baseline: DramaSegment, candidateBaseline?: DramaEditBaseline) => Promise<DramaSegment | void>;
    onWrite: () => void;
    canWritePrompt: boolean;
}) {
    const [draft, setDraft] = useState(segment.videoPrompt);
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState("");
    const baseline = useRef(segment.videoPrompt);
    const baselineSegment = useRef(segment);
    const currentDraft = useRef(draft);
    const currentSegment = useRef(segment);
    const pendingSave = useRef<Promise<void> | null>(null);
    const savedSegmentVersion = useRef<{ id: string; revision: number } | undefined>(undefined);
    const [conflict, setConflict] = useState(false);
    currentDraft.current = draft;
    currentSegment.current = segment;
    useEffect(() => {
        if (pendingSave.current) return;
        if (currentDraft.current.trim() === baseline.current.trim()) {
            baseline.current = segment.videoPrompt;
            baselineSegment.current = segment;
            setDraft(segment.videoPrompt);
            setConflict(false);
        } else if (segment.videoPrompt !== baseline.current || segment.revision !== baselineSegment.current.revision) {
            setConflict(true);
        }
    }, [segment.videoPrompt, segment.revision]);
    const busy = segment.promptStatus === "queued" || segment.promptStatus === "running";
    const editingDisabled = disabled || busy || writing || saving;
    const notice = segment.promptJob?.queueState === "held" && !segment.videoPrompt ? "原提示词任务未放行，可手工编辑或明确选择补齐提示词。" : segment.custom && segment.promptStatus === "stale" ? "" : PROMPT_NOTICE[segment.promptStatus];
    const dirty = draft.trim() !== baseline.current.trim();
    const localDraft = useDramaLocalEdit(
        projectId,
        `segment:${segment.id}:prompt`,
        { segmentId: segment.id, index: segment.index, revision: baselineSegment.current.revision, text: baseline.current },
        { segmentId: segment.id, index: segment.index, revision: baselineSegment.current.revision, text: draft },
        dirty,
        (saved) => {
            if (saved.baseline.segmentId !== segment.id || typeof saved.value.text !== "string" || typeof saved.baseline.text !== "string" || typeof saved.baseline.revision !== "number") throw new Error("invalid draft");
            baseline.current = saved.baseline.text;
            baselineSegment.current = { ...segment, revision: saved.baseline.revision, videoPrompt: saved.baseline.text };
            currentDraft.current = saved.value.text;
            setDraft(saved.value.text);
            setConflict(saved.baseline.revision !== segment.revision || saved.baseline.text !== segment.videoPrompt);
        },
    );
    const { request } = segment;
    const attachmentsOnly = request.referenceAttachmentsOnly;
    const references = useMemo(() => buildDramaPromptReferences(request.references, castById, { attachmentsOnly }), [attachmentsOnly, castById, request.references]);
    const resolvedReferences = useResolvedCanvasResourceReferences(references);
    const usage = useMemo(() => referenceUsage(draft, attachmentsOnly ? 0 : request.references.length), [attachmentsOnly, draft, request.references.length]);
    // 与服务端一致按字符（码点）计入请求头、分隔空行和正文。
    const sentChars = Array.from([request.header, draft.trim()].filter(Boolean).join("\n\n")).length;
    const overLimit = Boolean(request.promptMaxChars && sentChars > request.promptMaxChars);
    const unmentioned = request.references.filter((ref, index) => ref.sent && !usage.used.has(index + 1));
    const saveOverride = (override: string, candidateBaseline?: DramaEditBaseline) => {
        if (pendingSave.current) return pendingSave.current;
        if (conflict) return Promise.reject(new Error("服务端提示词已变化，请先比较当前版本。你的修改仍保留。"));
        setSaving(true);
        setSaveError("");
        const operation = (async () => {
            try {
                const saved = await onSave(override, baselineSegment.current, candidateBaseline);
                savedSegmentVersion.current = saved ? { id: saved.id, revision: saved.revision } : undefined;
                const value = saved?.videoPrompt ?? (override || currentSegment.current.generated);
                baseline.current = value;
                baselineSegment.current = saved ?? currentSegment.current;
                currentDraft.current = value;
                setDraft(value);
                setConflict(false);
                void localDraft.clear().catch(() => {});
            } finally {
                setSaving(false);
                pendingSave.current = null;
            }
        })();
        pendingSave.current = operation;
        return operation;
    };
    const savePrompt = (next: string) => saveOverride(next === segment.generated.trim() ? "" : next);
    const reportSaveError = (reason: unknown) => setSaveError(reason instanceof Error ? reason.message : "保存失败，请重试");
    const commit = () => {
        const next = draft.trim();
        if (!dirty || editingDisabled) return;
        if (!next) {
            setDraft(segment.videoPrompt);
            return;
        }
        void savePrompt(next).catch(reportSaveError);
    };
    const saveCurrent = async () => {
        if (pendingSave.current) return pendingSave.current;
        if (currentDraft.current.trim() === baseline.current.trim()) return;
        if (busy) throw new Error("提示词暂不能保存，请等待当前文字任务完成");
        if (!currentDraft.current.trim() || overLimit || usage.unknown.length) throw new Error("请先修正提示词正文或引用，再保存");
        try {
            await savePrompt(currentDraft.current.trim());
        } catch (reason) {
            reportSaveError(reason);
            throw reason;
        }
    };
    useEffect(() => {
        if (!saveRef) return;
        saveRef.current = saveCurrent;
        return () => {
            saveRef.current = null;
        };
    });
    useDramaEditParticipant(`segment-prompt:${projectId}:${episodeId}:${segment.id}`, {
        changed: () => Boolean(pendingSave.current) || currentDraft.current.trim() !== baseline.current.trim(),
        savedSegments: () => (savedSegmentVersion.current ? [savedSegmentVersion.current] : []),
        save: saveCurrent,
        discard: () => {
            baseline.current = currentSegment.current.videoPrompt;
            baselineSegment.current = currentSegment.current;
            currentDraft.current = baseline.current;
            setDraft(baseline.current);
            setConflict(false);
            setSaveError("");
            void localDraft.clear().catch(() => {});
        },
        preserve: localDraft.preserve,
    });
    return (
        <section className="drama-sdx-section drama-sdx-prompt post-prompt-composer" aria-label="完整视频提示词" data-editing={editing} tabIndex={-1}>
            {localDraft.notice}
            {!compact ? (
                <div className="drama-sdx-section-head">
                    <strong>完整视频提示词</strong>
                    {segment.custom ? <span className="drama-sdx-chip is-accent">已手动改写</span> : null}
                    {!compact ? <small>{attachmentsOnly ? "用人物、造型或道具名称描述画面，所选图片随段发送。" : "输入 @ 按名称引用资产，双击引用查看原图；资产名称对应当前参考图编号"}</small> : null}
                    {segment.custom ? (
                        <Button size="small" type="text" icon={<RotateCcw className="size-3.5" />} disabled={editingDisabled} onClick={() => void saveOverride("").catch(reportSaveError)}>
                            {segment.promptStatus === "review" ? "采用 AI 版本" : "恢复模型版本"}
                        </Button>
                    ) : null}
                </div>
            ) : null}
            {!compact ? (
                <div className="drama-asset-legend" aria-label="资产类型颜色">
                    {Object.entries(DRAMA_ASSET_KIND_LABEL).map(([kind, label]) => (
                        <span key={kind} className="drama-asset-kind" data-asset-kind={kind}>
                            {label}
                        </span>
                    ))}
                    <small>正文可直接修改</small>
                </div>
            ) : null}
            {segment.videoPrompt || draft || !busy ? (
                <div className="drama-sdx-editor">
                    <DramaPromptEditor
                        value={draft}
                        references={resolvedReferences}
                        readOnly={editingDisabled || !editing}
                        onChange={(next) => {
                            setDraft(next);
                        }}
                        onSubmit={commit}
                        maxDurationSeconds={request.maxVideoSeconds}
                        className="drama-sdx-editor-input thin-scrollbar"
                        aria-label="完整视频提示词"
                        onBlur={commit}
                    />
                </div>
            ) : (
                <div className="drama-sd-empty">
                    {segment.promptStatus === "running" && <Loader2 className="size-5 animate-spin" aria-hidden />}
                    <span>{segment.promptJob?.wait || notice}</span>
                    {segment.promptStatus === "running" && <small>写好后自动显示</small>}
                </div>
            )}
            {promptModel && rewriteOpen ? (
                <SegmentPromptRewrite projectId={projectId} episodeId={episodeId} segment={segment} prompt={draft} model={promptModel} disabled={editingDisabled} onApply={(value, candidateBaseline) => saveOverride(value, candidateBaseline)} />
            ) : null}
            {notice && segment.videoPrompt ? <PromptNotice segment={segment} text={notice} /> : null}
            {segment.promptStatus === "review" ? (
                <section className="drama-sdx-prefix">
                    <h4>AI 新稿</h4>
                    <pre>{segment.generated}</pre>
                </section>
            ) : null}
            {segment.promptStatus === "conflict" || segment.promptStatus === "review" || (segment.promptStatus === "stale" && !segment.custom) ? (
                <Button size="small" disabled={!draft.trim() || overLimit || usage.unknown.length > 0 || editingDisabled} onClick={() => void saveOverride(draft.trim()).catch(reportSaveError)}>
                    确认使用当前提示词
                </Button>
            ) : null}
            {request.header && !compact && !assetsBlocked ? (
                <section className="drama-sdx-prefix" aria-label="提交时附上的作品设定、声音和素材说明">
                    <h4>作品设定与素材说明</h4>
                    <div className="drama-sdx-prefix-head">
                        <span>{attachmentsOnly ? "提交时附上作品设定、声音策略及图片说明" : "提交时附上作品设定、声音策略与参考编号"}</span>
                    </div>
                    <div className="drama-sdx-prefix-refs">
                        {request.firstFrameResourceId ? <span className="drama-sdx-prefix-ref is-frame">{request.tailFrameAsReference ? "开场参考" : "首帧"} · 上一段正片尾帧</span> : null}
                        {request.references.map((ref, index) => {
                            const resourceId = ref.resourceId || castById.get(ref.castId)?.imageResourceId;
                            const caption = `${attachmentsOnly ? ref.name : `${ref.label}：${ref.name}`} · ${ref.sent ? "随请求发送" : `未附图：${referenceMissingReason(segment, castById.get(ref.castId), ref.resourceId)}`}`;
                            const chip = (
                                <span
                                    key={ref.castId || ref.resourceId}
                                    className={`drama-sdx-prefix-ref drama-asset-reference ${ref.sent ? "" : "is-missing"} ${attachmentsOnly || usage.used.has(index + 1) ? "" : "is-unused"}`}
                                    data-asset-kind={ref.kind}
                                    title={resourceId ? undefined : caption}
                                    tabIndex={resourceId ? 0 : undefined}
                                    aria-label={caption}
                                >
                                    <span className="drama-sdx-prefix-thumb">{resourceId ? <MediaThumb resourceId={resourceId} alt="" /> : null}</span>
                                    <b>{DRAMA_ASSET_KIND_LABEL[ref.kind]}</b>
                                    {attachmentsOnly ? ref.name : references.find((reference) => reference.mentionToken === ref.label)?.displayLabel || ref.name}
                                    <small>{!ref.sent ? referenceStatus(request, ref) : attachmentsOnly ? "随请求发送" : ref.label}</small>
                                </span>
                            );
                            if (!resourceId) return chip;
                            return (
                                <Popover
                                    key={ref.castId || ref.resourceId}
                                    trigger={["hover", "focus"]}
                                    mouseEnterDelay={0.2}
                                    placement="bottom"
                                    content={
                                        <figure className="drama-sdx-prefix-preview">
                                            <CachedResourceImage storageKey={`resource:${resourceId}`} alt={caption} eager draggable={false} />
                                            <figcaption>{caption}</figcaption>
                                        </figure>
                                    }
                                >
                                    {chip}
                                </Popover>
                            );
                        })}
                    </div>
                    <pre>{request.header}</pre>
                </section>
            ) : null}
            {!segment.videoPrompt && !draft && !busy ? (
                <div className="drama-sd-write">
                    <span>
                        {notice}
                        {segment.promptStatus === "failed" && segment.promptError ? `：${segment.promptError}` : ""}
                    </span>
                    {canWritePrompt && (
                        <Button size="small" type="primary" icon={<PenLine className="size-3.5" />} loading={writing} onClick={onWrite}>
                            {segment.promptStatus === "none" ? "让模型撰写" : "重新撰写"}
                        </Button>
                    )}
                </div>
            ) : null}
            {usage.unknown.length ? (
                <p className="drama-sg-note is-error" role="alert">
                    {attachmentsOnly
                        ? `当前协议按附件发送图片，请将正文里的 ${usage.unknown.join("、")} 改为对应的人物、造型或素材名称。`
                        : `正文里的 ${usage.unknown.join("、")} 不是本段的参考图（本段共 ${request.references.length} 张），生成视频前请改成正确的编号或用 @ 重新插入。`}
                </p>
            ) : !compact && !attachmentsOnly && draft && unmentioned.length ? (
                <p className="drama-sg-note">正文还没有引用 {unmentioned.map((ref) => `${ref.label}（${ref.name}）`).join("、")}；参考图仍会随请求发送，在正文里写明谁是谁，视频模型才不会认错。</p>
            ) : null}
            {overLimit ? (
                <p className="drama-sg-note is-error" role="alert">
                    加上作品设定、声音和素材说明共 {sentChars} 个字符，超过视频模型上限 {request.promptMaxChars} 个字符。
                    {segment.custom ? "手动改写的版本需要精简后才能生成视频。" : "生成视频时会按上限自动重新撰写，不会截断。"}
                </p>
            ) : null}
            {saveError ? (
                <p className="drama-sg-note is-error" role="alert">
                    {saveError}
                </p>
            ) : null}
            {conflict ? (
                <div className="drama-sg-note is-error" role="alert">
                    <p>服务端提示词已变化，当前修改尚未覆盖。</p>
                    <section>
                        <h4>服务端当前版本</h4>
                        <pre>{segment.videoPrompt}</pre>
                    </section>
                    <Button
                        size="small"
                        onClick={() => {
                            baseline.current = segment.videoPrompt;
                            baselineSegment.current = segment;
                            setConflict(false);
                        }}
                    >
                        保留我的修改，继续核对
                    </Button>
                    <Button
                        size="small"
                        onClick={() => {
                            baseline.current = segment.videoPrompt;
                            baselineSegment.current = segment;
                            setDraft(segment.videoPrompt);
                            setConflict(false);
                        }}
                    >
                        载入当前版本
                    </Button>
                </div>
            ) : null}
            {!compact || dirty || saving ? (
                <div className="drama-sd-pane-foot">
                    {saving ? <span role="status">正在保存提示词…</span> : dirty ? <span className="is-dirty">未保存 · 失焦或 ⌘↵ 保存，Esc 放弃</span> : <span>直接修改正文，失焦自动保存</span>}
                    <span className={overLimit ? "is-over" : undefined} title="包含正文及实际提交的作品设定、声音和素材说明">
                        提示词 {sentChars}
                        {request.promptMaxChars ? ` / ${request.promptMaxChars}` : ""} 字
                    </span>
                </div>
            ) : null}
        </section>
    );
}

function PromptNotice({ segment, text }: { segment: DramaSegment; text: ReactNode }) {
    const busy = segment.promptStatus === "queued" || segment.promptStatus === "running";
    return (
        <div className={`drama-sd-notice is-${segment.promptStatus === "conflict" || segment.promptStatus === "review" ? "stale" : segment.promptStatus}`}>
            {busy ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
            <span>
                {text}
                {(segment.promptStatus === "failed" || segment.promptStatus === "conflict" || segment.promptStatus === "review") && segment.promptError ? `：${segment.promptError}` : ""}
            </span>
        </div>
    );
}
