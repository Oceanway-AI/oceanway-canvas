import { useChangingPriceKey, useDramaPriceScope } from "./studio/price-query";
import { DramaContentSkeleton, DramaCreateSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp, DramaFeedbackProvider } from "./studio/feedback-center";
import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Button, Input, InputNumber, Select, Tooltip } from "antd";
import { AlertTriangle, ArrowLeft, BookOpenText, SlidersHorizontal, Play, Clapperboard, FileText, WandSparkles, Palette, ContactRound, Cpu, ChevronRight, X, Check, Volume2, VolumeX, Music2, Link2, Layers, Hand, ListChecks } from "lucide-react";
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from "react-router";

import { WorkspacePage } from "@/components/layout/workspace-page";
import { createClientUUID } from "@/lib/client-id";
import { WorkspaceErrorState } from "@/components/layout/workspace-state";
import { DEFAULT_DRAMA_STYLE_ID, findDramaStyle } from "@/lib/drama/drama-styles";
import { decodeNovelText } from "@/lib/canvas/canvas-document";
import { analyzeNovel, EPISODE_GROUP_CHARS, EPISODE_SOURCE_CHARS, sourceChars, titleFromFileName, type NovelAnalysis } from "@/lib/drama/novel-parse";
import { defaultChapterSelection, groupChapterEpisodes } from "@/lib/drama/chapter-selection";
import { dramaSummaryQuery } from "@/lib/drama/drama-summary-query";
import { useRecommendedDramaSettingsPreset } from "@/lib/drama/platform-preset";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { ApiError } from "@/services/api/request";
import { linkCanvasToDrama } from "@/services/drama-canvas";
import { useUserStore } from "@/stores/use-user-store";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { dramaCreationCommandKey, readDramaCreationCommand, makeDramaCreationCommand, submitDramaCreationCommand, observeDramaCreationCommand, isRejectedDramaCreationCommand, type DramaCreationCommand } from "@/services/drama-creation-command";
import { useDramaLocalEdit } from "./studio/local-edit-draft";
import { dramaEditDraftKey, dramaEditDraftStore } from "@/lib/drama/edit-draft-store";
import { dramaFeedback } from "./studio/command-feedback";
import { dramaChoiceKey, dramaResolutionAfterModelChange, dramaVideoOptionFits, dramaVideoRatioIssue, dramaVideoResolutionIssue, dramaVideoResolutionValue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import type { DramaRecommendedSettingsPreset } from "@/services/api/drama-settings-presets";
import {
    createDrama,
    estimateDrama,
    getDramaDraft,
    getDramaCommand,
    saveDramaDraft,
    type DramaAssetSettings,
    type DramaCapability,
    type DramaDraft,
    type DramaEpisodeMode,
    type DramaMediaMode,
    type DramaNovelDialogueMode,
    type DramaModels,
    type DramaReviewMode,
    type DramaSkillRef,
    type DramaSourceFormat,
    type DramaTextThinking,
    type DramaStoryboardSettings,
    type DramaVideoContinuity,
    type DramaSoundMode,
} from "@/services/api/drama";

import { EpisodeGroupField, formatCount, NovelDialogueField, SOURCE_FORMAT_LABEL, VIDEO_CONTINUITY_LABEL } from "./drama-shared";
import { AssetSchemePicker, SchemeGlyph, defaultAssetSettings, useAssetSchemes } from "./asset-scheme";
import { DramaModelPicker, useDramaModelCatalog } from "./drama-model-picker";
import { DramaAssetImageModels, DramaTextSteps, VideoResolutionField } from "./step-settings";
import { WorldNotesField } from "./drama-shared";
import { EpisodeDurationInput, StoryboardRules } from "./storyboard-rules";
import { DramaStylePicker } from "./style-picker";
import { ChapterPickList } from "./chapter-pick-list";
import { AppModal } from "@/components/ui/product/app-modal";
import { ConfigStyleSelector } from "./config-style-selector";
import { ConfigOptionGrid } from "./config-option-grid";
import "./drama.css";
import "./create-config.css";

const CONFIG_PANELS = { route: "制作路线", style: "视觉风格", references: "参考配置", models: "模型选择" };
type ConfigPanel = keyof typeof CONFIG_PANELS;
const PANEL_SECTIONS: Record<ConfigPanel, string[]> = {
    route: ["素材与分集", "制作方式", "声音与衔接", "分镜规则"],
    style: ["风格与预设", "世界设定"],
    references: ["参考图方案"],
    models: ["文字步骤", "参考图模型", "视频参数"],
};
const PANEL_ICONS = { route: Clapperboard, style: Palette, references: ContactRound, models: Cpu };
const ROUTE_ICONS = [FileText, Clapperboard, WandSparkles];

const MAX_FILE_BYTES = 40 * 1024 * 1024;

/** 从画布“交给短剧自动制作”带来的预填内容；canvasId 是创建后要关联的原画布（已关联项目的画布不带）。 */
type DramaCreatePrefill = { name?: string; sourceFormat?: DramaSourceFormat; text: string; canvasId?: string };
type DramaCreateHandoff = { file?: File; prefill?: DramaCreatePrefill };
function validateCreationLocalValue(value: { sourceText?: unknown; pasteText?: unknown; name?: unknown; selectedIndexes?: unknown; sourceFormat?: unknown; storyboard?: unknown; models?: unknown; styleOverride?: unknown } | null | undefined) {
    if (
        !value ||
        typeof value.sourceText !== "string" ||
        typeof value.pasteText !== "string" ||
        typeof value.name !== "string" ||
        !Array.isArray(value.selectedIndexes) ||
        typeof value.sourceFormat !== "string" ||
        !["novel", "script", "storyboard"].includes(value.sourceFormat) ||
        !value.storyboard ||
        !value.models
    )
        throw new Error("本机草稿格式无效，未应用到当前内容");
    if (value.styleOverride !== undefined) {
        const style = value.styleOverride as { name?: unknown; prompt?: unknown } | null;
        if (!style || typeof style.name !== "string" || typeof style.prompt !== "string") throw new Error("本机草稿风格格式无效，未应用到当前内容");
    }
}
async function readDramaSourceFile(file: File): Promise<DramaCreatePrefill> {
    if (!/\.(txt|md|markdown)$/i.test(file.name)) throw new Error("目前支持 TXT 与 Markdown 文件");
    if (file.size > MAX_FILE_BYTES) throw new Error("文件超过 40MB，请拆分后上传");
    const text = decodeNovelText(await file.arrayBuffer());
    if (!analyzeNovel(text).chapters.length) throw new Error("没有读取到正文，请检查文件内容");
    return { text, name: titleFromFileName(file.name) };
}
const RATIOS = [
    { value: "9:16", label: "竖屏 9:16", w: 9, h: 16 },
    { value: "16:9", label: "横屏 16:9", w: 16, h: 9 },
    { value: "1:1", label: "方形 1:1", w: 12, h: 12 },
];
const LANGUAGES = ["中文普通话", "粤语", "英语", "日语"];
const PRODUCTION_ROUTES: { media: DramaMediaMode; review: DramaReviewMode; title: string; detail: string; start: string }[] = [
    { media: "manual", review: "auto", title: "分步制作", detail: "先整理剧本和本集资产。准备好资产后，再生成分镜与提示词，最后生成视频。", start: "准备作品与资产清单" },
    { media: "auto", review: "auto", title: "全自动制作", detail: "按已选分集范围，依次准备资产、分镜与提示词、视频，使用当前预算。", start: "开始全自动制作" },
];
const REVIEW_LABELS: Record<DramaReviewMode, string> = { every: "逐集审阅", sample: "确认首集样片", auto: "自动通过" };
const CAPABILITY_LABEL: Record<DramaCapability, string> = { text: "默认文本", image: "默认图片", video: "剧情段视频" };
const EPISODE_MODES: Array<{ value: DramaEpisodeMode; title: string; detail: string }> = [
    { value: "chapter", title: "按章分集", detail: "按章节顺序固定分集，默认每章一集，也可以每 2–12 章合成一集；可以只放第 1 集，之后在制作台追加。单章不超过 1.2 万字。" },
    { value: "auto", title: "整本导入，自动分集", detail: "由模型按剧情把章节规划成集（可合并或拆分章节），适合一次导入整本小说；章节多时耗时更长。" },
];

export default function DramaCreatePage() {
    const scope = useUserStore((state) => `${state.user?.id || "guest"}:${state.workspaceContext?.workspaceId || ""}`);
    return (
        <DramaFeedbackProvider scope={scope}>
            <DramaCreateContent />
        </DramaFeedbackProvider>
    );
}
function DramaCreateContent() {
    const location = useLocation();
    const [handoff] = useState(() => location.state as DramaCreateHandoff | null);
    const [handoffSession] = useState(captureUserSession);
    const [handoffWorkspace] = useState(() => useUserStore.getState().workspaceContext?.workspaceId || "");
    const [handoffId] = useState(createClientUUID);
    const [searchParams] = useSearchParams();
    const draftId = searchParams.get("draft") || "";
    const userId = useUserStore((state) => state.user?.id);
    const workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const session = useMemo(captureUserSession, [userId, workspaceId]);
    const currentHandoff = !handoffSession.signal.aborted && handoffSession.userId === userId && handoffWorkspace === workspaceId ? handoff : null;
    const recommendation = useRecommendedDramaSettingsPreset(!draftId);
    useDramaModelCatalog();
    // Read the default image specifications alongside the creation preset.
    useAssetSchemes();
    const file = useQuery({ queryKey: ["drama-create-file", handoffId], queryFn: () => readDramaSourceFile(handoff!.file!), enabled: !draftId && Boolean(currentHandoff?.file), staleTime: Infinity, gcTime: 0, retry: false });
    const handedSource = currentHandoff?.file ? file.data : currentHandoff?.prefill;
    const importing = !draftId && Boolean(currentHandoff?.file || currentHandoff?.prefill?.text);
    const recovery = useQuery({
        queryKey: ["drama-create-recovery", session.scope, workspaceId, handoffId],
        enabled: !draftId && !importing && Boolean(userId),
        staleTime: Infinity,
        gcTime: 0,
        retry: false,
        queryFn: async () => {
            const localKey = dramaEditDraftKey(session.scope, workspaceId, "new", "creation-form");
            const commandKey = dramaCreationCommandKey(session, workspaceId, "");
            const local = localKey ? await dramaEditDraftStore.read<{ sourceText?: unknown; pasteText?: unknown; name?: unknown; sourceFormat?: DramaSourceFormat }>(localKey) : null;
            const command = commandKey ? await readDramaCreationCommand(commandKey, session, workspaceId) : null;
            assertCurrentUserSession(session);
            if (workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
            if (local) {
                const value = local.value;
                validateCreationLocalValue(value);
                const text = typeof value.sourceText === "string" && value.sourceText.trim() ? value.sourceText : typeof value.pasteText === "string" ? value.pasteText : "";
                if (text.trim()) return { source: { text, name: typeof value.name === "string" ? value.name : undefined, sourceFormat: value.sourceFormat }, restoreLocal: true, command };
                if (value.sourceText !== "" || value.pasteText !== "") throw new Error("本机草稿格式无效，请保留原记录后重试");
            }
            if (command) {
                const input = command.input;
                const text = input.draft?.sourceText || input.chapters.map((chapter) => `${chapter.title}\n${chapter.text}`).join("\n\n");
                if (!text.trim()) throw new Error("原提交内容暂时无法恢复，请稍后重试");
                return { source: { text, name: input.name, sourceFormat: input.sourceFormat }, restoreLocal: false, command };
            }
            return { source: undefined, restoreLocal: false, command: null };
        },
    });
    const initialSource = handedSource || (!importing ? recovery.data?.source : undefined);
    const draft = useQuery({ queryKey: ["drama-draft", userId, workspaceId, draftId], queryFn: ({ signal }) => getDramaDraft(draftId, signal), enabled: Boolean(draftId), staleTime: Infinity, gcTime: 0 });
    if (draftId && draft.data) return <DramaCreateForm key={`${userId}/${workspaceId}/draft/${draftId}`} draft={draft.data} />;
    if (!draftId && !importing && recovery.isSuccess && !recovery.data.source) return <Navigate to={searchParams.get("paste") === "1" ? "/projects?paste=1" : "/projects"} replace />;
    if (!draftId && recommendation.data && initialSource)
        return <DramaCreateForm key={`${userId}/${workspaceId}/new`} recommendation={recommendation.data} initialSource={initialSource} restoreLocal={recovery.data?.restoreLocal} initialCommand={recovery.data?.command || undefined} />;
    const source = draftId ? draft : recommendation;
    const errorSource = recovery.isError && !importing && !draftId ? recovery : file.isError ? file : source;
    if (!draftId)
        return (
            <WorkspacePage fluid scroll={false} className="drama-compose-page">
                <div className="drama-root drama-compose" aria-busy={!errorSource.isError}>
                    <aside className="drama-compose-novel">
                        <header className="drama-compose-head">
                            <Link to="/projects">
                                <Button type="text" shape="circle" icon={<ArrowLeft className="size-4" />} aria-label="返回作品列表" />
                            </Link>
                            <h1>新建短剧</h1>
                        </header>
                        <DramaContentSkeleton kind="document" />
                    </aside>
                    <main className="drama-compose-main thin-scrollbar">
                        {errorSource.isError ? (
                            <WorkspaceErrorState
                                title={file.isError ? "文件读取失败" : recovery.isError ? "未保存内容暂时不可用" : "平台推荐方案暂时不可用"}
                                description={errorSource.error?.message}
                                actionLabel="重新读取"
                                onRetry={() => void errorSource.refetch()}
                            />
                        ) : (
                            <>
                                <span className="sr-only" role="status">
                                    {handoff?.file && !file.data ? "正在读取文件…" : "正在载入配置…"}
                                </span>
                                <section aria-label="制作路线">
                                    <DramaContentSkeleton kind="settings" />
                                </section>
                                <section aria-label="视觉风格">
                                    <DramaContentSkeleton kind="assets" />
                                </section>
                            </>
                        )}
                    </main>
                    <aside className="drama-compose-side">
                        <DramaContentSkeleton kind="settings" />
                    </aside>
                </div>
            </WorkspacePage>
        );
    return (
        <WorkspacePage fluid scroll={false}>
            {source.isError ? <WorkspaceErrorState title={draftId ? "草稿不可用" : "平台推荐方案暂时不可用"} description={source.error.message} actionLabel="重新读取" onRetry={() => void source.refetch()} /> : <DramaCreateSkeleton />}
        </WorkspacePage>
    );
}

function DramaCreateForm({
    draft,
    recommendation,
    initialSource,
    restoreLocal = false,
    initialCommand,
}: ({ draft: DramaDraft; recommendation?: never } | { draft?: never; recommendation: DramaRecommendedSettingsPreset }) & { initialSource?: DramaCreatePrefill; restoreLocal?: boolean; initialCommand?: DramaCreationCommand }) {
    const navigate = useNavigate();
    const { message } = useDramaApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const userId = useUserStore((state) => state.user?.id);
    const workspaceContext = useUserStore((state) => state.workspaceContext);
    const runBudgetEnabled = useUserStore((state) => state.features.dramaRunBudgetEnabled === true);
    const commandOperations = useUserStore((state) => state.features.dramaEditor?.commandOperations);
    const canUseSkills = useSkillLibraryAccess();
    const initial = draft ? draft.settings : { ...recommendation.settings, ...initialCommand?.input.settings };
    const location = useLocation();
    const [pasteMode, setPasteMode] = useState(false);
    const [pasteText, setPasteText] = useState("");
    const draftId = draft?.projectId;
    const creationSession = useMemo(() => captureUserSession(), [userId, workspaceContext?.workspaceId]);
    const commandKey = dramaCreationCommandKey(creationSession, workspaceContext?.workspaceId || "", draftId || "");
    const [pendingCommand, setPendingCommand] = useState<DramaCreationCommand | null>(null);
    const [commandReady, setCommandReady] = useState(!platformIdentity);
    const [commandError, setCommandError] = useState("");
    const [recovering, setRecovering] = useState(false);
    const [recoveryAttempt, setRecoveryAttempt] = useState(0);
    const recoveryRunning = useRef(false);
    const [commandReadAttempt, setCommandReadAttempt] = useState(0);
    const unresolvedDraftStart = useRef(false);
    const submittingCommand = useRef<DramaCreationCommand | null>(null);
    const submittedFormSnapshot = useRef<string | null>(null);
    const commandMounted = useRef(true);
    const commandIdentity = useRef({ key: commandKey, generation: 0 });
    if (commandIdentity.current.key !== commandKey) commandIdentity.current = { key: commandKey, generation: commandIdentity.current.generation + 1 };
    const commandGeneration = commandIdentity.current.generation;
    const currentCommandScope = () => commandMounted.current && commandIdentity.current.key === commandKey && commandIdentity.current.generation === commandGeneration;
    useEffect(() => {
        let active = true;
        commandMounted.current = true;
        setPendingCommand(null);
        setCommandReady(!platformIdentity);
        setCommandError("");
        setRecovering(false);
        setRecoveryAttempt(0);
        recoveryRunning.current = false;
        submittingCommand.current = null;
        submittedFormSnapshot.current = null;
        if (platformIdentity && commandKey)
            void readDramaCreationCommand(commandKey, creationSession, workspaceContext?.workspaceId || "")
                .then(async (record) => {
                    if (!record && draftId && active) {
                        const stableCommandId = draft?.form.startCommandId || draftId;
                        try {
                            const receipt = await getDramaCommand(stableCommandId, draftId, AbortSignal.timeout(8000));
                            assertCurrentUserSession(creationSession);
                            if (
                                active &&
                                currentCommandScope() &&
                                receipt.commandId === stableCommandId &&
                                receipt.projectId === draftId &&
                                receipt.product &&
                                receipt.operation === "production.start" &&
                                receipt.workspaceId === (workspaceContext?.workspaceId || "")
                            ) {
                                unresolvedDraftStart.current = receipt.state !== "rejected";
                                if (receipt.state === "accepted" || receipt.state === "applied") {
                                    void leaveCreation(`/projects/${encodeURIComponent(draftId)}`);
                                    return;
                                }
                                if (receipt.state === "admitting") {
                                    setCommandError("原开工请求正在确认，请稍后检查");
                                    return;
                                }
                                record = await readDramaCreationCommand(commandKey, creationSession, workspaceContext?.workspaceId || "");
                                if (active && currentCommandScope() && !record && !submittingCommand.current && startCommand.current === stableCommandId) startCommand.current = createClientUUID();
                            }
                        } catch {
                            // An unavailable original receipt never authorizes replacing its stable command.
                        }
                        if (active && unresolvedDraftStart.current) {
                            setCommandError("暂未确认原开工请求，请稍后检查");
                            return;
                        }
                    }
                    if (active) {
                        setPendingCommand(record);
                        setCommandReady(true);
                    }
                })
                .catch((reason) => {
                    if (active) setCommandError("暂时无法读取提交结果，请稍后重试");
                });
        return () => {
            active = false;
            commandMounted.current = false;
        };
    }, [commandKey, creationSession, platformIdentity, workspaceContext?.workspaceId, commandReadAttempt]);
    const [sourceText, setSourceText] = useState(draft?.form.sourceText ?? initialSource?.text ?? "");
    const [sourceFormat, setSourceFormat] = useState<DramaSourceFormat>(draft?.sourceFormat ?? initialSource?.sourceFormat ?? "novel");
    const [chapterMode, setChapterMode] = useState<DramaEpisodeMode>(initial.episodeMode ?? "chapter");
    const [novelDialogueMode, setNovelDialogueMode] = useState<DramaNovelDialogueMode>(initial.novelDialogueMode ?? "verbatim");
    const [groupSize, setGroupSize] = useState(initial.chaptersPerEpisode ?? 1);
    const episodeMode: DramaEpisodeMode = sourceFormat === "novel" ? chapterMode : "chapter";
    const perEpisode = episodeMode === "chapter";
    // 剧本与分镜每个标题就是一集；小说按章分集时可每 N 章合成一集。
    const chaptersPerEpisode = sourceFormat === "novel" && perEpisode ? groupSize : 1;
    const analysis = useMemo(() => (sourceText ? analyzeNovel(sourceText, { perEpisode }) : null), [perEpisode, sourceText]);
    // 选章跟随这一次的拆章结果：换素材或切换分集方式会重新拆章，选择回到默认（长篇只选前几章）。
    const [picked, setPicked] = useState<{ source: NovelAnalysis; chapters: Set<number> } | null>(() => {
        if (draft && analysis?.chapters.length === draft.chapterCount) return { source: analysis, chapters: new Set(draft.selectedChapters) };
        if (initialCommand && analysis) return { source: analysis, chapters: new Set(initialCommand.input.selectedChapters || analysis.chapters.map((_chapter, index) => index)) };
        return null;
    });
    const selection = useMemo(() => (analysis ? (picked?.source === analysis ? picked.chapters : defaultChapterSelection(analysis.chapters.length)) : new Set<number>()), [analysis, picked]);
    const selectedIndexes = useMemo(() => [...selection].filter((index) => analysis && index < analysis.chapters.length).sort((left, right) => left - right), [analysis, selection]);
    const selectedWords = useMemo(() => selectedIndexes.reduce((sum, index) => sum + (analysis?.chapters[index]?.words || 0), 0), [analysis, selectedIndexes]);
    const allSelected = Boolean(analysis) && selectedIndexes.length === analysis?.chapters.length;
    const episodeGroups = useMemo(
        () =>
            analysis && perEpisode
                ? groupChapterEpisodes(
                      selectedIndexes.map((index) => ({ position: index, chars: sourceChars(analysis.chapters[index].text) })),
                      chaptersPerEpisode,
                  )
                : [],
        [analysis, chaptersPerEpisode, perEpisode, selectedIndexes],
    );
    const oversizedGroup = episodeGroups.find((group) => group.chars > EPISODE_GROUP_CHARS);
    // 单章原文上限只约束选中的章节；预留章节加入制作时再检查。
    const longChapters = useMemo(() => (analysis && perEpisode ? analysis.chapters.flatMap((chapter, index) => (sourceChars(chapter.text) > EPISODE_SOURCE_CHARS ? [index] : [])) : []), [analysis, perEpisode]);
    const longSelected = longChapters.filter((index) => selection.has(index)).length;
    const [name, setName] = useState(() => draft?.name ?? (initialSource ? initialSource.name?.trim().slice(0, 80) || analysis?.chapters[0]?.title.slice(0, 20) || "未命名短剧" : ""));
    const [aspectRatio, setAspectRatio] = useState(initial.aspectRatio ?? "9:16");
    const [episodeSeconds, setEpisodeSeconds] = useState(initial.episodeSeconds);
    const [styleId, setStyleId] = useState(() => {
        const savedStyle = draft?.form.styleId || initialCommand?.input.draft?.styleId;
        return savedStyle && findDramaStyle(savedStyle) ? savedStyle : DEFAULT_DRAMA_STYLE_ID;
    });
    const [styleOverride, setStyleOverride] = useState<{ name: string; prompt: string } | undefined>(() =>
        initialCommand && !restoreLocal && !initialCommand.input.draft?.styleId ? { name: initial.styleName || "", prompt: initial.stylePrompt || "" } : undefined,
    );
    const [language, setLanguage] = useState(initial.language ?? LANGUAGES[0]);
    const [reviewMode, setReviewMode] = useState<DramaReviewMode>("auto");
    const [mediaMode, setMediaMode] = useState<DramaMediaMode>(initial.mediaMode);
    const [videoContinuity, setVideoContinuity] = useState<DramaVideoContinuity>(initial.videoContinuity ?? "scene_tail");
    const [soundMode, setSoundMode] = useState<DramaSoundMode>(initial.soundMode ?? "as_written");
    const [worldNotes, setWorldNotes] = useState(initial.worldNotes ?? "");
    const [storyboard, setStoryboard] = useState<DramaStoryboardSettings>(initial.storyboard);
    const [promptSkill, setPromptSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.promptSkill : undefined);
    const [bibleSkill, setBibleSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.bibleSkill : undefined);
    const [planSkill, setPlanSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.planSkill : undefined);
    const [scriptSkill, setScriptSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.scriptSkill : undefined);
    const [textThinking, setTextThinking] = useState<DramaTextThinking>(initial.textThinking ?? {});
    const [videoResolution, setVideoResolution] = useState<string | undefined>(initial.videoResolution);
    const [models, setModels] = useState<Partial<DramaModels>>(initial.models ?? {});
    const [manualBudget, setManualBudget] = useState<number | null>(draft ? draft.budgetMicrocredits / 1_000_000 : initialCommand ? initialCommand.input.budgetMicrocredits / 1_000_000 : null);
    const assetCatalog = useAssetSchemes();
    const [assetDraft, setAssetDraft] = useState<DramaAssetSettings | undefined>(initial.assets);
    const assets = assetDraft || defaultAssetSettings(assetCatalog.data);
    const [previewIndex, setPreviewIndex] = useState(0);
    const startCommand = useRef(draft?.form.startCommandId || draft?.projectId || createClientUUID());
    const draftRevision = useRef(draft?.productionRevision);
    const restoredSelection = useRef<number[] | null>(null);
    useEffect(() => {
        if (analysis && restoredSelection.current) {
            setPicked({ source: analysis, chapters: new Set(restoredSelection.current) });
            restoredSelection.current = null;
        }
    }, [analysis]);
    const localValue = {
        sourceText,
        sourceFormat,
        pasteText,
        pasteMode,
        selectedIndexes,
        name,
        aspectRatio,
        episodeSeconds,
        styleId,
        styleOverride,
        language,
        reviewMode,
        mediaMode,
        videoContinuity,
        soundMode,
        worldNotes,
        storyboard,
        promptSkill,
        bibleSkill,
        planSkill,
        scriptSkill,
        textThinking,
        videoResolution,
        models,
        budgetCredits: manualBudget,
        assetDraft,
        chapterMode,
        groupSize,
        novelDialogueMode,
        startCommandId: startCommand.current,
        productionRevision: draftRevision.current,
    };
    const localBaseline = useRef(initialSource && !draft && !initialCommand ? { ...localValue, sourceText: "", name: "" } : localValue);
    const currentFormSnapshot = useRef("");
    currentFormSnapshot.current = JSON.stringify(localValue);
    const locallyChanged = Boolean(sourceText || pasteText) && JSON.stringify(localValue) !== JSON.stringify(localBaseline.current);
    const localForm = useDramaLocalEdit(
        draftId || "new",
        "creation-form",
        localBaseline.current,
        localValue,
        locallyChanged,
        async (saved) => {
            const value = saved.value;
            validateCreationLocalValue(value);
            if (!draftId && !restoreLocal && initialSource && value.sourceText.trim() !== initialSource.text.trim()) {
                const archiveKey = dramaEditDraftKey(creationSession.scope, workspaceContext?.workspaceId || "", "new", `creation-form-history-${saved.updatedAt}`);
                if (!archiveKey) throw new Error("无法保留上一份本机稿");
                await dramaEditDraftStore.write(archiveKey, saved.baseline, value);
                return;
            }
            localBaseline.current = saved.baseline;
            if (analysis && value.sourceText === sourceText && value.chapterMode === chapterMode && value.sourceFormat === sourceFormat) setPicked({ source: analysis, chapters: new Set(value.selectedIndexes) });
            else restoredSelection.current = value.sourceText.trim() ? value.selectedIndexes : null;
            setSourceText(value.sourceText.trim() ? value.sourceText : value.pasteText);
            setSourceFormat(value.sourceFormat);
            setPasteText(value.pasteText);
            setPasteMode(value.pasteMode);
            setName(value.name);
            setAspectRatio(value.aspectRatio);
            setEpisodeSeconds(value.episodeSeconds);
            setStyleId(value.styleId);
            setStyleOverride(value.styleOverride);
            setLanguage(value.language);
            setReviewMode("auto");
            setMediaMode(value.mediaMode);
            setVideoContinuity(value.videoContinuity);
            setSoundMode(value.soundMode);
            setWorldNotes(value.worldNotes);
            setStoryboard(value.storyboard);
            setPromptSkill(value.promptSkill);
            setBibleSkill(value.bibleSkill);
            setPlanSkill(value.planSkill);
            setScriptSkill(value.scriptSkill);
            setTextThinking(value.textThinking);
            setVideoResolution(value.videoResolution);
            setModels(value.models);
            setManualBudget(value.budgetCredits);
            setAssetDraft(value.assetDraft);
            setChapterMode(value.chapterMode);
            setGroupSize(value.groupSize);
            setNovelDialogueMode(value.novelDialogueMode);
            draftRevision.current = value.productionRevision;
        },
        { quietStatus: true, autoRestore: true },
    );
    useEffect(() => {
        const guard = (event: BeforeUnloadEvent) => {
            if (locallyChanged) {
                event.preventDefault();
                event.returnValue = "";
            }
        };
        window.addEventListener("beforeunload", guard);
        return () => window.removeEventListener("beforeunload", guard);
    }, [locallyChanged]);
    const leaveCreation = async (target = "/projects") => {
        try {
            if (locallyChanged) await localForm.preserve();
            if (currentCommandScope()) navigate(target);
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "本机保存失败，请先保存草稿");
        }
    };

    const style = findDramaStyle(styleId);
    const catalogQuery = useDramaModelCatalog();
    const resolvedModels = useMemo<DramaModels | undefined>(() => {
        const catalog = catalogQuery.data;
        if (!catalog) return undefined;
        const { defaults } = catalog;
        // Studio 保留明确选择，即使不兼容也只提示，不自动替换型号。
        if (platformIdentity)
            return {
                ...models,
                text: dramaChoiceKey(models.text) ? models.text! : defaults.text,
                image: dramaChoiceKey(models.image) ? models.image! : defaults.image,
                video: dramaChoiceKey(models.video) ? models.video! : defaults.video,
            };
        // 分辨率不参与挑选：先选模型，模型给不出旧分辨率时按模型默认出片。
        const videoOptions = catalog.options.video || [];
        const fitting = videoOptions.filter((option) => dramaVideoOptionFits(option, aspectRatio, videoContinuity));
        const video = models.video || fitting.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(defaults.video))?.choice || fitting[0]?.choice || {};
        return { ...models, text: models.text || defaults.text, image: models.image || defaults.image, video };
    }, [aspectRatio, catalogQuery.data, models, platformIdentity, videoContinuity]);
    const videoOption = catalogQuery.data?.options.video?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(resolvedModels?.video));
    // 角色参考图用单独指定的模型，没有就用默认图片模型；参考图方案按它检查角色画幅。
    const characterImage = dramaChoiceKey(resolvedModels?.characterImage) ? resolvedModels?.characterImage : resolvedModels?.image;
    const imageOption = catalogQuery.data?.options.image?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(characterImage));
    const videoResolutionProblem = dramaVideoResolutionIssue(videoOption, videoResolution);
    // 目录已加载时把旧项目里模型给不出的分辨率换成模型默认，报价与提交用同一个有效值。
    const effectiveVideoResolution = videoResolution && catalogQuery.data ? dramaVideoResolutionValue(videoOption, videoResolution) || undefined : videoResolution;
    const missingCapabilities = (Object.keys(CAPABILITY_LABEL) as DramaCapability[]).filter((capability) => {
        if (!catalogQuery.data) return false;
        const key = dramaChoiceKey(resolvedModels?.[capability]);
        return !key || (platformIdentity && !catalogQuery.data.options[capability]?.some((row) => dramaChoiceKey(row.choice) === key));
    });
    // 目录里有视频模型、但没有一个能按当前画幅与衔接方式出片：说清原因，不笼统说“没有可用模型”。
    const noFittingVideo = !platformIdentity && missingCapabilities.includes("video") && Boolean(catalogQuery.data?.options.video?.length);
    const unavailableCapabilities = missingCapabilities.filter((capability) => !(capability === "video" && noFittingVideo));
    const videoRatioProblem = dramaVideoRatioIssue(videoOption, aspectRatio);
    // 续接能力由剧情段预演决定，多参考模型无需独立的首帧输入。
    const tailFrameProblem = videoContinuity !== "parallel" && Boolean(videoOption) && !videoOption?.tailFrameChain;
    const settings = {
        aspectRatio,
        episodeSeconds,
        stylePrompt: styleOverride?.prompt ?? style?.prompt ?? "",
        styleName: styleOverride?.name ?? style?.name ?? "",
        language,
        reviewMode,
        mediaMode,
        videoContinuity,
        soundMode,
        worldNotes,
        storyboard,
        promptSkill,
        bibleSkill,
        planSkill,
        scriptSkill,
        novelDialogueMode,
        ...(Object.keys(textThinking).length ? { textThinking } : {}),
        ...(effectiveVideoResolution ? { videoResolution: effectiveVideoResolution } : {}),
        concurrency: initial.concurrency ?? 4,
        referenceLimit: initial.referenceLimit ?? 0,
        models: resolvedModels,
        episodeMode,
        chaptersPerEpisode,
        ...(assets ? { assets } : {}),
    };
    const estimateScope = useDramaPriceScope();
    const estimateKey = JSON.stringify([
        catalogQuery.data?.catalogRevision,
        selectedIndexes.length,
        selectedWords,
        episodeMode,
        chaptersPerEpisode,
        episodeSeconds,
        aspectRatio,
        soundMode,
        storyboard,
        assets?.resolution,
        assets?.propResolution,
        assets?.sceneResolution,
        assets?.characterRatio,
        effectiveVideoResolution,
        resolvedModels,
    ]);
    const awaitingAssetDefaults = !assetDraft && assetCatalog.isPending;
    const estimateReady = Boolean(analysis && resolvedModels && !missingCapabilities.length && selectedIndexes.length && localForm.ready && !awaitingAssetDefaults);
    const editingPrice = useChangingPriceKey(estimateReady ? estimateKey : null);
    const estimateQuery = useQuery({
        queryKey: ["drama-estimate", estimateScope, estimateKey],
        queryFn: ({ signal }) => estimateDrama({ chapterCount: selectedIndexes.length, wordCount: selectedWords, settings, episodeMode }, signal),
        enabled: estimateReady && !editingPrice,
        retry: false,
        placeholderData: (previous, query) => (query?.queryKey[1] === estimateScope && estimateReady ? previous : undefined),
        staleTime: 30_000,
    });
    const estimate = estimateReady && !estimateQuery.isError ? estimateQuery.data : undefined;
    const updatingEstimate = awaitingAssetDefaults || editingPrice || estimateQuery.isFetching || estimateQuery.isPlaceholderData;
    const suggestedBudget = estimate?.priced && !estimateQuery.isError && !updatingEstimate && Number.isSafeInteger(estimate.maxMicrocredits) && estimate.maxMicrocredits > 0 ? Math.ceil(estimate.maxMicrocredits / 1_000_000) : null;
    const budgetCredits = manualBudget ?? (suggestedBudget && Number.isSafeInteger(suggestedBudget * 1_000_000) ? suggestedBudget : null);
    const estimateBreakdown = estimate?.breakdown;
    const costHint =
        estimate && estimateBreakdown
            ? `文字约 ${estimate.textCalls} 次，${estimateBreakdown.text} 积分 · 参考图约 ${estimate.images} 张，${estimateBreakdown.images} 积分 · 视频约 ${estimate.videos} 段${estimate.sampleVideoSeconds ? ` × ${estimate.sampleVideoSeconds} 秒` : ""}，${estimateBreakdown.videos} 积分。区间含返工余量，执行前按实际请求报价。`
            : estimate?.note;

    const handedRef = useRef(false);
    // 画布分镜带过来的原画布：作品创建后关联过去，成为它的精修画布。
    const linkCanvasRef = useRef(initialSource?.canvasId);
    useEffect(() => {
        if (handedRef.current || !initialSource || !location.state) return;
        handedRef.current = true;
        // 文件与预填内容只用于首次进入，清掉路由状态避免刷新或返回时重复解析。
        navigate(".", { replace: true, state: null });
    }, [initialSource, location.state, navigate]);

    // start=false 保存为草稿（status=draft），连同原始正文与画风一起保存，之后从作品列表回到这里继续编辑。
    const create = useMutation({
        mutationFn: async (start: boolean) => {
            if (pendingCommand || submittingCommand.current) throw new Error("提交结果待确认");
            setCommandError("");
            setRecoveryAttempt(0);
            const operation = start ? "production.start" : draftId ? "draft.save" : "draft.create";
            if (platformIdentity && (!commandKey || !commandOperations?.includes(operation))) throw new Error("暂时无法保存或开始制作，请稍后重试");
            const input = {
                ...(draftId ? { expectedRevision: draftRevision.current } : {}),
                ...(start ? { commandId: startCommand.current } : platformIdentity ? { commandId: createClientUUID() } : {}),
                name: name.trim(),
                chapters: analysis!.chapters.map((chapter) => ({ title: chapter.title, text: chapter.text })),
                settings: { ...settings, models: resolvedModels || { ...models, text: models.text || {}, image: models.image || {}, video: models.video || {} } },
                budgetMicrocredits: Math.max(0, Math.round((budgetCredits || 0) * 1_000_000)),
                start,
                sourceFormat,
                episodeMode,
                // 没选中的章节照常上传，保存为预留章节，之后在制作台加入。
                ...(allSelected ? {} : { selectedChapters: selectedIndexes }),
                ...(start ? {} : { draft: { sourceText, styleId, startCommandId: startCommand.current } }),
            };
            if (!platformIdentity) return draftId ? saveDramaDraft(draftId, input) : createDrama(input);
            const record = makeDramaCreationCommand(draftId || "", workspaceContext?.workspaceId || "", input);
            submittingCommand.current = record;
            submittedFormSnapshot.current = currentFormSnapshot.current;
            setPendingCommand(record);
            const summary = await submitDramaCreationCommand(commandKey!, creationSession, record);
            if (!currentCommandScope()) throw new DOMException("作品已切换", "AbortError");
            submittingCommand.current = null;
            setPendingCommand(null);
            return summary;
        },
        onSuccess: async (summary, start) => {
            if (!currentCommandScope()) return;
            draftRevision.current = summary.production.revision;
            if (!platformIdentity || submittedFormSnapshot.current === currentFormSnapshot.current) {
                localBaseline.current = { ...localValue, productionRevision: summary.production.revision };
                await localForm.clear().catch(() => {});
            }
            if (!currentCommandScope()) return;
            const canvasId = linkCanvasRef.current;
            if (canvasId) {
                linkCanvasRef.current = undefined;
                const { warning } = await linkCanvasToDrama(canvasId, summary.project.id);
                if (warning) message.warning(warning);
            }
            if (start) {
                navigate(`/projects/${summary.project.id}`, { replace: true });
                return;
            }
            message.success("已保存为草稿，可在作品列表里继续编辑");
            // 新建的草稿换成草稿地址，再次保存时替换同一个草稿而不是再建一个。
            if (!draftId) {
                navigate(`/projects/new?draft=${encodeURIComponent(summary.project.id)}`, { replace: true });
            }
        },
        onError: async (error) => {
            if (!currentCommandScope()) return;
            const record = submittingCommand.current;
            submittingCommand.current = null;
            if (record && commandKey) {
                try {
                    const saved = await readDramaCreationCommand(commandKey, creationSession, record.workspaceId);
                    if (!currentCommandScope()) return;
                    if (!saved) {
                        setPendingCommand(null);
                        if (isRejectedDramaCreationCommand(error, record) && record.input.start) startCommand.current = createClientUUID();
                        setCommandError(dramaFeedback(error, "未能提交，请稍后重试"));
                    }
                } catch {
                    // The original record stays protected while its storage state is unknown.
                }
            } else message.error(dramaFeedback(error, "创建失败，请稍后重试"));
        },
    });
    const draftSummary = useQuery({ ...dramaSummaryQuery(draftId || ""), enabled: false, retry: false });
    const tooLong = longSelected > 0 || Boolean(oversizedGroup);
    // 保存原文与选择不依赖模型目录或后续视频规格；执行时再检查所需能力。
    const canSaveDraft = Boolean(
        analysis &&
        selectedIndexes.length &&
        name.trim() &&
        !tooLong &&
        !create.isPending &&
        !draftSummary.isFetching &&
        commandReady &&
        localForm.ready &&
        !pendingCommand &&
        (!platformIdentity || commandOperations?.includes(draftId ? "draft.save" : "draft.create")),
    );
    const generationUnavailable = platformIdentity && !runBudgetEnabled && !pendingCommand?.input.start;
    const canStart =
        canSaveDraft &&
        resolvedModels &&
        !missingCapabilities.includes("text") &&
        (mediaMode === "manual" || (missingCapabilities.length === 0 && !videoRatioProblem && !tailFrameProblem)) &&
        (!platformIdentity || (commandOperations?.includes("production.start") && runBudgetEnabled && budgetCredits != null && budgetCredits > 0 && Number.isSafeInteger(budgetCredits * 1_000_000)));
    useEffect(() => {
        if (!commandKey || !pendingCommand || create.isPending) return;
        let active = true;
        const controller = new AbortController();
        recoveryRunning.current = true;
        setRecovering(true);
        setCommandError("");
        // 无回执不能证明请求未被接纳。自动恢复和“检查提交结果”都只回读原命令。
        void observeDramaCreationCommand(commandKey, creationSession, pendingCommand, { signal: controller.signal })
            .then(async (result) => {
                if (!active || !currentCommandScope()) return;
                if (result?.summary) {
                    draftRevision.current = result.summary.production.revision;
                    if (submittedFormSnapshot.current === currentFormSnapshot.current || (initialCommand && !restoreLocal && JSON.stringify(localBaseline.current) === currentFormSnapshot.current)) {
                        localBaseline.current = { ...localValue, productionRevision: result.summary.production.revision };
                        await localForm.clear().catch(() => {});
                    }
                    if (!active || !currentCommandScope()) return;
                    setPendingCommand(null);
                    navigate(result.summary.production.hasDraftForm ? `/projects/new?draft=${encodeURIComponent(result.summary.project.id)}` : `/projects/${result.summary.project.id}`, { replace: true });
                } else if (result?.receipt?.state === "rejected") {
                    if (pendingCommand.input.start) startCommand.current = createClientUUID();
                    setPendingCommand(null);
                    const failure = result.receipt.result as { error?: string; message?: string; reason?: string } | undefined;
                    setCommandError(dramaFeedback(new ApiError(failure?.message || failure?.error || "未能提交，请检查设置后重试", { reason: failure?.reason }), "未能提交，请检查设置后重试"));
                } else setCommandError("暂未确认提交结果，已保留原提交，请稍后检查");
            })
            .catch(() => {
                if (active && currentCommandScope()) setCommandError("暂时无法读取提交结果，已保留原提交，请稍后检查");
            })
            .finally(() => {
                if (active && currentCommandScope()) {
                    recoveryRunning.current = false;
                    setRecovering(false);
                }
            });
        return () => {
            active = false;
            controller.abort();
        };
    }, [commandKey, commandGeneration, creationSession, pendingCommand, create.isPending, recoveryAttempt]);
    const checkOriginalCommand = () => {
        if (recoveryRunning.current || create.isPending) return;
        recoveryRunning.current = true;
        setRecovering(true);
        setRecoveryAttempt((value) => value + 1);
    };
    const commandNotice =
        commandError && !create.isPending && !recovering ? (
            <p role="status" className="drama-composer-notice">
                {commandError}
                {!commandReady || (!analysis && pendingCommand) ? (
                    <Button type="link" onClick={() => (commandReady ? checkOriginalCommand() : setCommandReadAttempt((value) => value + 1))}>
                        检查提交结果
                    </Button>
                ) : null}
            </p>
        ) : null;
    const productionRoute = PRODUCTION_ROUTES.find((route) => route.media === mediaMode);
    const startLabel = generationUnavailable ? "模型生成未开启" : (productionRoute?.start ?? (mediaMode === "manual" ? "准备作品与资产清单" : "开始全自动制作"));
    const reservedCount = analysis ? analysis.chapters.length - selectedIndexes.length : 0;
    // 超长章节的提示按选择拆开：选中的必须拆开才能开工，没选中的只提醒加入制作前要拆。
    const issues = useMemo(() => {
        if (!analysis) return [];
        const list: Array<{ key: string; message: string; blocking: boolean }> = analysis.issues.filter((issue) => issue.kind !== "too_long").map((issue) => ({ key: issue.kind, message: issue.message, blocking: false }));
        const limit = `${EPISODE_SOURCE_CHARS / 10_000} 万字`;
        if (longSelected) list.push({ key: "too_long_selected", message: `选中的 ${longSelected} ${perEpisode && chaptersPerEpisode === 1 ? "集" : "章"}原文超过 ${limit}，请用“第 N 集”标题拆开，或先取消选中`, blocking: true });
        const longReserved = longChapters.length - longSelected;
        if (longReserved) list.push({ key: "too_long_reserved", message: `另有 ${longReserved} 章原文超过 ${limit}，暂未选中；加入制作前需要拆开`, blocking: false });
        return list;
    }, [analysis, chaptersPerEpisode, longChapters.length, longSelected, perEpisode]);
    const chapterItems = useMemo(
        () =>
            (analysis?.chapters || []).map((chapter, index) => ({
                key: `${index}-${chapter.title}`,
                title: chapter.title,
                words: chapter.words,
                warn: perEpisode ? sourceChars(chapter.text) > EPISODE_SOURCE_CHARS : chapter.words < 200,
            })),
        [analysis, perEpisode],
    );

    const [sourceOpen, setSourceOpen] = useState(false);
    const [configPanel, setConfigPanel] = useState<ConfigPanel | null>(null);
    const [panelSections, setPanelSections] = useState<Record<ConfigPanel, number>>({ route: 0, style: 0, references: 0, models: 0 });
    const panelIndex = configPanel ? panelSections[configPanel] : 0;
    const [choosingEpisode, setChoosingEpisode] = useState(false);
    const openDraftEpisode = (id: string) => {
        if (draftId && id) void leaveCreation(`/projects/${encodeURIComponent(draftId)}/e/${encodeURIComponent(id)}?tab=board&layout=table`);
    };
    const openDraftStoryboard = async () => {
        if (!draftId || draftSummary.isFetching) return;
        const { data, isError } = await draftSummary.refetch();
        if (!currentCommandScope()) return;
        if (isError || !data || data.project.id !== draftId) {
            message.error("无法读取已保存的分集，请稍后再试");
            return;
        }
        if (data.episodes.length === 1) return openDraftEpisode(data.episodes[0].id);
        if (data.episodes.length > 1) return setChoosingEpisode(true);
        if (data.production.planDone) return leaveCreation(`/projects/${encodeURIComponent(draftId)}?view=studio`);
        message.info("草稿尚未分集，请先选择按章分集并保存草稿");
        setPanelSections((current) => ({ ...current, route: 0 }));
        setConfigPanel("route");
    };
    const advancedButton = (panel: ConfigPanel) => (
        <Tooltip title={`${CONFIG_PANELS[panel]}高级配置`}>
            <Button type="text" shape="circle" aria-label={`${CONFIG_PANELS[panel]}高级配置`} icon={<SlidersHorizontal className="size-4" />} onClick={() => setConfigPanel(panel)} />
        </Tooltip>
    );
    const previewChapter = analysis?.chapters[previewIndex];
    if (!localForm.ready)
        return (
            <WorkspacePage fluid scroll={false} className="drama-compose-page">
                <div className="drama-root drama-compose">
                    <aside className="drama-compose-novel">
                        <header className="drama-compose-head">
                            <h1>新建短剧</h1>
                        </header>
                    </aside>
                    <main className="drama-compose-main thin-scrollbar">
                        {localForm.notice}
                        <DramaContentSkeleton kind="settings" />
                    </main>
                    <aside className="drama-compose-side">
                        <DramaContentSkeleton kind="settings" />
                    </aside>
                </div>
            </WorkspacePage>
        );
    if (!analysis) return <Navigate to="/projects" replace />;

    return (
        <WorkspacePage fluid scroll={false} className="drama-compose-page">
            <div className="drama-root drama-compose drama-compose-focused">
                <header className="drama-create-toolbar">
                    <div className="drama-create-title">
                        <Button type="text" shape="circle" icon={<ArrowLeft size={18} />} aria-label="返回作品列表" onClick={() => void leaveCreation()} />
                        <h1>{draftId ? "编辑草稿" : "新建短剧"}</h1>
                    </div>
                    <div className="drama-create-source-actions">
                        <span>
                            {selectedIndexes.length} / {analysis.chapters.length} 章 · {formatCount(selectedWords)} 字
                        </span>
                        <Button icon={<BookOpenText size={15} />} onClick={() => setSourceOpen(true)}>
                            查看原文
                        </Button>
                        {platformIdentity && draftId ? (
                            <Button loading={draftSummary.isFetching} disabled={!commandReady || create.isPending || recovering || Boolean(pendingCommand)} onClick={() => void openDraftStoryboard()}>
                                打开已保存的分镜表
                            </Button>
                        ) : null}
                    </div>
                </header>
                <div className="drama-create-notices">
                    {commandNotice}
                    {!pendingCommand ? localForm.notice : null}
                    {issues.length ? (
                        <div className="drama-issues">
                            {issues.map((issue) => (
                                <div key={issue.key} className={`drama-issue ${issue.blocking ? "is-blocking" : ""}`} role={issue.blocking ? "alert" : undefined}>
                                    <AlertTriangle className="size-3.5" />
                                    {issue.message}
                                </div>
                            ))}
                        </div>
                    ) : null}
                </div>
                <div className="drama-create-basics">
                    <label className="block">
                        <div className="drama-option-label">作品名称</div>
                        <Input size="large" value={name} maxLength={80} onChange={(event) => setName(event.target.value)} placeholder="作品名称" />
                    </label>
                    <div>
                        <div className="drama-option-label">画幅</div>
                        <div className="drama-ratio-group" role="group" aria-label="画幅">
                            {RATIOS.map((ratio) => (
                                <button key={ratio.value} type="button" className="drama-ratio" aria-pressed={aspectRatio === ratio.value} onClick={() => setAspectRatio(ratio.value)}>
                                    <span className="drama-ratio-shape" style={{ width: ratio.w, height: ratio.h }} />
                                    {ratio.label}
                                </button>
                            ))}
                        </div>
                    </div>
                    <div className="grid grid-cols-2 gap-3">
                        <div className="block">
                            <div className="drama-option-label">单集时长</div>
                            <EpisodeDurationInput creationDraft value={episodeSeconds} onChange={setEpisodeSeconds} />
                        </div>
                        <label className="block">
                            <div className="drama-option-label">对白语言</div>
                            <Select className="w-full" value={language} onChange={setLanguage} options={LANGUAGES.map((value) => ({ value, label: value }))} />
                        </label>
                    </div>
                </div>
                {/* 常用配置 */}
                <main className="drama-compose-main drama-config-main thin-scrollbar">
                    <section className="drama-config-section" aria-label="制作路线">
                        <div className="drama-config-heading">
                            <h2>制作路线</h2>
                            {advancedButton("route")}
                        </div>
                        <div className="drama-review-modes" role="group" aria-label="选择制作路线">
                            {PRODUCTION_ROUTES.map((route, index) => (
                                <button
                                    key={route.title}
                                    type="button"
                                    className="drama-review-mode"
                                    aria-pressed={route === productionRoute}
                                    onClick={() => {
                                        setMediaMode(route.media);
                                        setReviewMode(route.review);
                                    }}
                                >
                                    <span className="drama-route-icon">
                                        {(() => {
                                            const Icon = ROUTE_ICONS[index];
                                            return <Icon size={21} />;
                                        })()}
                                    </span>
                                    <span className="drama-route-copy">
                                        <strong>{route.title}</strong>
                                        <small>{route.media === "manual" ? "资产 → 分镜与提示词 → 视频" : "仅自动制作本次选中的内容"}</small>
                                    </span>
                                    {route === productionRoute && <Check size={15} className="drama-route-check" />}
                                </button>
                            ))}
                        </div>

                        <p className="drama-config-summary">
                            {SOURCE_FORMAT_LABEL[sourceFormat].title} · {perEpisode ? `每 ${chaptersPerEpisode} 章一集` : "自动分集"}
                            {!productionRoute ? ` · ${REVIEW_LABELS[reviewMode]}` : ""}
                            <span className="drama-summary-dot">·</span>
                            {VIDEO_CONTINUITY_LABEL[videoContinuity].title}
                        </p>
                    </section>
                    <section className="drama-config-section" aria-label="视觉风格">
                        <div className="drama-config-heading">
                            <h2>视觉风格</h2>
                            {advancedButton("style")}
                        </div>
                        <ConfigStyleSelector
                            value={styleId}
                            selectedName={styleOverride?.name}
                            onChange={(value) => {
                                setStyleOverride(undefined);
                                setStyleId(value);
                            }}
                            disabled={create.isPending}
                        />
                    </section>
                    <section className="drama-config-section" aria-label="参考配置">
                        <div className="drama-config-heading">
                            <h2>参考配置</h2>
                            {advancedButton("references")}
                        </div>
                        <button type="button" className="drama-reference-selector" onClick={() => setConfigPanel("references")} aria-label="选择参考图方案">
                            <span className="drama-reference-glyph" aria-hidden>
                                <SchemeGlyph mode={assets?.mode || "fourview"} />
                            </span>
                            <span>
                                <strong>{assetCatalog.data?.schemes.find((scheme) => scheme.mode === assets?.mode)?.name || (assets?.mode === "custom" ? "自定义" : "默认方案")}</strong>
                                <small>{assetCatalog.data?.schemes.find((scheme) => scheme.mode === assets?.mode)?.description || "自定义角色、场景与道具参考"}</small>
                            </span>
                            <span className="drama-reference-ratio">{assets?.characterRatio || "16:9"}</span>
                            <ChevronRight size={17} />
                        </button>
                    </section>
                    <section className="drama-config-section" aria-label="模型选择">
                        <div className="drama-config-heading">
                            <h2>模型选择</h2>
                            {advancedButton("models")}
                        </div>
                        <div className="drama-config-models">
                            {(Object.keys(CAPABILITY_LABEL) as DramaCapability[]).map((capability) => (
                                <div key={capability} className="drama-compose-model-row">
                                    <span>{CAPABILITY_LABEL[capability]}</span>
                                    <DramaModelPicker
                                        capability={capability}
                                        size="sm"
                                        showPrice={false}
                                        aspectRatio={aspectRatio}
                                        value={resolvedModels?.[capability] || models[capability]}
                                        placeholder={`选择${CAPABILITY_LABEL[capability]}模型`}
                                        onChange={(choice) => {
                                            setModels((current) => ({ ...current, [capability]: choice }));
                                            if (capability !== "video") return;
                                            const next = catalogQuery.data?.options.video?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(choice));
                                            // 模型与分辨率一起更新：新模型支持就保留，不支持就回到它的默认档。
                                            setVideoResolution((current) => dramaResolutionAfterModelChange(next, current));
                                        }}
                                    />
                                </div>
                            ))}
                        </div>
                    </section>
                </main>

                <div className="drama-create-submit">
                    {tailFrameProblem ? (
                        <p className="drama-cfg-note" role="alert">
                            当前模型无法使用上段尾帧，请改用并行出片或更换模型。
                        </p>
                    ) : null}
                    {videoRatioProblem ? (
                        <p className="drama-cfg-note" role="alert">
                            当前视频模型{videoRatioProblem}，请换模型或改画幅。
                        </p>
                    ) : null}
                    {unavailableCapabilities.length ? (
                        <p className="flex items-start gap-2 text-[var(--fs-tiny)] leading-5 text-[var(--status-error)]">
                            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                            {unavailableCapabilities.map((capability) => CAPABILITY_LABEL[capability]).join("、")}模型未设置或不可用，请重新选择，或联系管理员配置默认模型。
                        </p>
                    ) : null}
                    {noFittingVideo ? (
                        <p className="flex items-start gap-2 text-[var(--fs-tiny)] leading-5 text-[var(--status-error)]">
                            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                            {videoContinuity !== "parallel" ? `没有能按 ${aspectRatio} 尾帧续接出片的视频模型，请换画幅、改用并行出片或联系管理员。` : `没有能按 ${aspectRatio} 出片的视频模型，请换画幅或联系管理员。`}
                        </p>
                    ) : null}

                    <footer className="drama-compose-launch drama-create-launch">
                        <div className="drama-compose-estimate">
                            <span>{estimate?.episodes ?? "—"} 集</span>
                            <span aria-hidden="true">·</span>
                            <span>约 {estimate?.durationMinutes ?? "—"} 分钟</span>
                            <span aria-hidden="true">·</span>
                            <span>{estimate ? formatCount(estimate.shots) : "—"} 镜头</span>
                            <span aria-hidden="true">·</span>
                            <Tooltip title={costHint}>
                                <span aria-live="polite" aria-busy={updatingEstimate} tabIndex={0}>
                                    {reservedCount ? "已选章节预估" : "整剧预估"} <strong>{estimate?.priced ? `${Math.floor(estimate.minMicrocredits / 1_000_000)}–${Math.ceil(estimate.maxMicrocredits / 1_000_000)}` : "—"}</strong> 积分
                                    {catalogQuery.isError ? (
                                        <Tooltip title={catalogQuery.error.message}>
                                            <button type="button" onClick={() => void catalogQuery.refetch()}>
                                                模型目录读取失败，重新读取
                                            </button>
                                        </Tooltip>
                                    ) : catalogQuery.isPending ? (
                                        "（读取模型中）"
                                    ) : (
                                        updatingEstimate && (estimate?.priced ? "（上次估价，更新中）" : "（估算中）")
                                    )}
                                </span>
                            </Tooltip>
                        </div>
                        <label className="drama-create-budget">
                            <span title={manualBudget === null ? "按所选章节估算，手动填写后保留原值" : "已保留填写或保存的整剧预算，实际费用按请求结算"}>{manualBudget === null ? "建议上限" : "整剧预算上限"}</span>
                            <InputNumber size="large" min={0} precision={0} value={budgetCredits} onChange={(value) => setManualBudget(value ?? 0)} suffix="积分" aria-label="预算上限" />
                        </label>
                        {!updatingEstimate && estimate && !estimate.priced && estimate.note ? (
                            <p role="alert" className="drama-cfg-note">
                                {estimate.note}
                            </p>
                        ) : null}
                        {estimateQuery.isError ? (
                            <div role="alert" className="text-[var(--fs-tiny)] text-[var(--status-error)]">
                                费用预估失败：{estimateQuery.error.message}
                            </div>
                        ) : null}
                        {!selectedIndexes.length ? <div className="text-[var(--fs-tiny)] text-[var(--status-error)]">请至少选择 1 章</div> : null}
                        <Button
                            type={generationUnavailable ? "default" : "primary"}
                            size="large"
                            block
                            icon={!generationUnavailable && <Play className="size-4" />}
                            disabled={pendingCommand?.input.start ? create.isPending || recovering : !canStart}
                            loading={(create.isPending && create.variables === true) || (recovering && pendingCommand?.input.start)}
                            onClick={() => (pendingCommand ? checkOriginalCommand() : create.mutate(true))}
                        >
                            {pendingCommand?.input.start && !create.isPending ? (recovering ? "正在检查提交结果" : "检查提交结果") : startLabel}
                            {!generationUnavailable && !pendingCommand && reservedCount && selectedIndexes.length ? `（${formatCount(selectedIndexes.length)} 章）` : ""}
                        </Button>
                        <Button
                            size="large"
                            block
                            disabled={pendingCommand && !pendingCommand.input.start ? create.isPending || recovering : !canSaveDraft}
                            loading={(create.isPending && create.variables === false) || (recovering && Boolean(pendingCommand && !pendingCommand.input.start))}
                            onClick={() => (pendingCommand ? checkOriginalCommand() : create.mutate(false))}
                        >
                            {pendingCommand && !pendingCommand.input.start && !create.isPending ? (recovering ? "正在检查提交结果" : "检查提交结果") : "保存为草稿"}
                        </Button>
                    </footer>
                </div>
            </div>

            {choosingEpisode && (
                <AppModal open onCancel={() => setChoosingEpisode(false)} title="选择分集查看分镜表" footer={null} centered>
                    <div className="thin-scrollbar grid max-h-[60vh] gap-2 overflow-y-auto">
                        {draftSummary.data?.episodes.map((episode) => (
                            <Button key={episode.id} block onClick={() => openDraftEpisode(episode.id)}>
                                <span className="truncate">
                                    第 {episode.number} 集{episode.title ? ` · ${episode.title}` : ""}
                                </span>
                            </Button>
                        ))}
                    </div>
                </AppModal>
            )}
            <AppModal open={sourceOpen} onCancel={() => setSourceOpen(false)} title="原文与章节" footer={null} centered width={1040} rootClassName="drama-source-modal">
                <div className="drama-root drama-source-window">
                    <aside className="drama-source-chapters">
                        <div className="drama-stats">
                            <div className="drama-stat">
                                <div className="drama-stat-value">
                                    {formatCount(selectedIndexes.length)}
                                    {reservedCount ? <small className="drama-stat-total"> / {formatCount(analysis.chapters.length)}</small> : null}
                                </div>
                                <div className="drama-stat-label">{perEpisode ? "选中段落" : "选中章节"}</div>
                            </div>
                            <div className="drama-stat">
                                <div className="drama-stat-value">{formatCount(selectedWords)}</div>
                                <div className="drama-stat-label">字</div>
                            </div>
                            <div className="drama-stat">
                                <div className="drama-stat-value">{estimate && selectedIndexes.length ? `≈${estimate.episodes}` : "—"}</div>
                                <div className="drama-stat-label">集</div>
                            </div>
                        </div>
                        <ChapterPickList items={chapterItems} selected={selection} onChange={(next) => setPicked({ source: analysis, chapters: next })} previewIndex={previewIndex} onPreview={setPreviewIndex} />
                    </aside>
                    <main className="drama-source-content">
                        {" "}
                        {previewChapter ? (
                            <section className="drama-compose-preview">
                                <header className="drama-section-title">
                                    <span>{previewChapter.title}</span>
                                    <span>原文预览 · {formatCount(previewChapter.words)} 字</span>
                                </header>
                                <div className="drama-compose-text thin-scrollbar">{previewChapter.text}</div>
                            </section>
                        ) : null}
                    </main>
                </div>
            </AppModal>
            <AppModal open={configPanel !== null} onCancel={() => setConfigPanel(null)} title={null} footer={null} centered width={1040} flush closable={false} rootClassName="drama-config-modal" aria-labelledby="drama-config-title">
                <div className="drama-config-window">
                    <header className="drama-config-window-head">
                        <div>
                            <SlidersHorizontal size={18} />
                            <strong id="drama-config-title">制作配置</strong>
                        </div>
                        <Button type="text" shape="circle" aria-label="关闭配置" icon={<X size={18} />} onClick={() => setConfigPanel(null)} />
                    </header>
                    <nav className="drama-config-tabs" role="tablist" aria-label="配置区域">
                        {(Object.keys(CONFIG_PANELS) as ConfigPanel[]).map((key) => {
                            const Icon = PANEL_ICONS[key];
                            return (
                                <button type="button" role="tab" aria-selected={configPanel === key} key={key} onClick={() => setConfigPanel(key)}>
                                    <Icon size={16} />
                                    {CONFIG_PANELS[key]}
                                </button>
                            );
                        })}
                    </nav>
                    <div className="drama-config-window-body">
                        <nav className="drama-config-subnav" aria-label="参数分组">
                            {configPanel &&
                                PANEL_SECTIONS[configPanel].map((name, index) => (
                                    <button key={name} type="button" aria-pressed={panelIndex === index} onClick={() => setPanelSections((current) => ({ ...current, [configPanel]: index }))}>
                                        {name}
                                        <ChevronRight size={14} />
                                    </button>
                                ))}
                        </nav>
                        <div className="drama-root drama-config-panel thin-scrollbar" role="region" aria-label={configPanel ? CONFIG_PANELS[configPanel] + "参数" : undefined}>
                            {configPanel === "route" && (
                                <>
                                    <section hidden={panelIndex !== 0}>
                                        <div className="drama-section-title">
                                            <h2>素材与分集</h2>
                                            <span>{sourceFormat === "novel" ? "选择章节组织和对白处理方式" : "剧本与分镜每个标题就是一集，台词逐字保留"}</span>
                                        </div>
                                        <div className="grid gap-3">
                                            <ConfigOptionGrid
                                                label="素材类型"
                                                value={sourceFormat}
                                                onChange={setSourceFormat}
                                                options={[
                                                    { value: "novel", label: "小说原文", detail: "从原文改编，灵活组织对白与镜头", icon: BookOpenText },
                                                    { value: "script", label: "剧本", detail: "保留剧情与台词，拆解为镜头", icon: FileText },
                                                    { value: "storyboard", label: "分镜", detail: "导入现有镜头表，沿用原分镜", icon: Clapperboard },
                                                ]}
                                            />
                                            {sourceFormat === "novel" && <NovelDialogueField value={novelDialogueMode} onChange={setNovelDialogueMode} />}
                                            {sourceFormat === "novel" ? (
                                                <div className="drama-media-modes is-row is-two" role="radiogroup" aria-label="分集方式">
                                                    {EPISODE_MODES.map((mode) => (
                                                        <button key={mode.value} type="button" role="radio" aria-checked={chapterMode === mode.value} className="drama-media-mode" onClick={() => setChapterMode(mode.value)}>
                                                            <span className="drama-radio" />
                                                            <span>
                                                                <strong>
                                                                    {mode.title}
                                                                    {mode.value === "chapter" ? <em>推荐</em> : null}
                                                                </strong>
                                                                <span>{mode.detail}</span>
                                                            </span>
                                                        </button>
                                                    ))}
                                                </div>
                                            ) : null}
                                            {sourceFormat === "novel" && perEpisode ? (
                                                <EpisodeGroupField
                                                    value={groupSize}
                                                    onChange={setGroupSize}
                                                    chapterCount={analysis.chapters.length}
                                                    error={oversizedGroup ? `${oversizedGroup.label}合计 ${formatCount(oversizedGroup.chars)} 字，每集原文不超过 ${formatCount(EPISODE_GROUP_CHARS)} 字，请减少每集章数` : undefined}
                                                />
                                            ) : null}
                                        </div>
                                    </section>
                                    <section hidden={panelIndex !== 1}>
                                        <h3>制作方式</h3>
                                        <p className="drama-config-summary">{productionRoute?.detail}</p>
                                        <h4>媒体生成</h4>
                                        <ConfigOptionGrid
                                            label="媒体生成"
                                            value={mediaMode}
                                            onChange={setMediaMode}
                                            options={[
                                                { value: "manual", label: "分步制作", detail: "每个阶段完成后，点击下一步继续", icon: Hand },
                                                { value: "auto", label: "全自动制作", detail: "资产就绪后连续完成分镜与视频", icon: WandSparkles },
                                            ]}
                                        />
                                    </section>
                                    <section hidden={panelIndex !== 2}>
                                        <h3>声音与衔接</h3>
                                        <div className="drama-create-advanced-fields">
                                            <h4>视频声音</h4>
                                            <ConfigOptionGrid
                                                label="视频声音"
                                                value={soundMode}
                                                onChange={setSoundMode}
                                                options={[
                                                    { value: "on_set", label: "同期原声", detail: "保留人声与环境声，配乐后期统一", icon: Volume2 },
                                                    { value: "as_written", label: "跟随导演稿", detail: "按剧本安排对白、配乐与音效", icon: Music2 },
                                                    { value: "silent", label: "静音画面", detail: "先完成画面，再独立配音", icon: VolumeX },
                                                ]}
                                            />
                                            {videoOption?.generateAudio === false && <p className="drama-cfg-note">当前视频模型输出静音画面。</p>}
                                            <div className="drama-option-label">段落衔接</div>
                                            <ConfigOptionGrid
                                                label="段落衔接"
                                                value={videoContinuity}
                                                onChange={setVideoContinuity}
                                                options={[
                                                    { value: "scene_tail", label: VIDEO_CONTINUITY_LABEL.scene_tail.title, detail: VIDEO_CONTINUITY_LABEL.scene_tail.detail, icon: Clapperboard },
                                                    { value: "tail_frame", label: VIDEO_CONTINUITY_LABEL.tail_frame.title, detail: VIDEO_CONTINUITY_LABEL.tail_frame.detail, icon: Link2 },
                                                    { value: "parallel", label: VIDEO_CONTINUITY_LABEL.parallel.title, detail: VIDEO_CONTINUITY_LABEL.parallel.detail, icon: Layers },
                                                ]}
                                            />
                                        </div>
                                    </section>
                                    <section hidden={panelIndex !== 3}>
                                        <div className="drama-section-title">
                                            <h2>分镜规则</h2>
                                            <span>决定剧情段多长、段内镜头节奏、台词密度、表演与运镜</span>
                                        </div>
                                        <StoryboardRules
                                            value={storyboard}
                                            onChange={setStoryboard}
                                            episodeSeconds={episodeSeconds}
                                            maxVideoSeconds={videoOption?.maxVideoSeconds}
                                            videoDuration={videoOption?.videoDuration}
                                            videoModelLabel={resolvedModels?.video?.label}
                                        />
                                    </section>
                                    {panelIndex === 1 && estimate?.priced && estimate.note ? <p className="drama-config-summary">{estimate.note}</p> : null}
                                </>
                            )}
                            {configPanel === "style" && (
                                <>
                                    <section hidden={panelIndex !== 0}>
                                        <DramaStylePicker
                                            value={styleId}
                                            onChange={(value) => {
                                                setStyleOverride(undefined);
                                                setStyleId(value);
                                            }}
                                            disabled={create.isPending}
                                        />
                                    </section>
                                    <section hidden={panelIndex !== 1}>
                                        <h3>世界设定</h3>
                                        <WorldNotesField value={worldNotes} onChange={setWorldNotes} />
                                    </section>
                                </>
                            )}
                            {configPanel === "references" && (
                                <>
                                    <AssetSchemePicker value={assets} onChange={setAssetDraft} sample={{ style: style?.prompt || "", characterName: "主角", sceneName: "主场景" }} layout="compact" imageModel={imageOption} />
                                </>
                            )}
                            {configPanel === "models" && (
                                <>
                                    <section hidden={panelIndex !== 0}>
                                        <div className="drama-section-title">
                                            <h2>文字步骤</h2>
                                            <span>每一步可以单独设置思考意图、文本模型和写作技能；思考档位按实际使用模型归一</span>
                                        </div>
                                        <DramaTextSteps
                                            models={resolvedModels}
                                            onModelsChange={(patch) => setModels((current) => ({ ...current, ...patch }))}
                                            skills={{ bible: bibleSkill, plan: planSkill, script: scriptSkill, prompt: promptSkill }}
                                            onSkillChange={(step, value) => ({ bible: setBibleSkill, plan: setPlanSkill, script: setScriptSkill, prompt: setPromptSkill })[step](value)}
                                            onDirectorPreset={(preset) => {
                                                setBibleSkill(preset.bible);
                                                setPlanSkill(preset.plan);
                                                setScriptSkill(preset.script);
                                                setPromptSkill(preset.prompt);
                                            }}
                                            textThinking={textThinking}
                                            onThinkingChange={(step, level) => setTextThinking((current) => ({ ...current, [step]: level === "auto" ? undefined : level }))}
                                        />
                                    </section>
                                    <section hidden={panelIndex !== 1}>
                                        <h3>参考图模型</h3>
                                        <DramaAssetImageModels
                                            models={resolvedModels}
                                            onModelsChange={(patch) => setModels((current) => ({ ...current, ...patch }))}
                                            resolutions={assets ? { resolution: assets.resolution, propResolution: assets.propResolution, sceneResolution: assets.sceneResolution } : undefined}
                                            onResolutionChange={(field, value) => {
                                                if (assets) setAssetDraft({ ...assets, [field]: value });
                                            }}
                                        />
                                    </section>
                                    <section hidden={panelIndex !== 2}>
                                        <h3>视频参数</h3>
                                        <div className="drama-compose-model-row">
                                            <span>视频分辨率</span>
                                            <VideoResolutionField option={videoOption} value={videoResolution} onChange={setVideoResolution} />
                                        </div>
                                        {videoRatioProblem ? (
                                            <p className="drama-cfg-note" role="alert">
                                                当前视频模型{videoRatioProblem}，请换模型或改画幅。
                                            </p>
                                        ) : null}
                                        {videoResolutionProblem ? (
                                            <p className="drama-cfg-note">
                                                当前视频模型{videoResolutionProblem}，实际按模型默认{videoOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(videoOption.defaultVideoResolution)}` : ""}出片。
                                            </p>
                                        ) : null}
                                        {videoOption?.generateAudio === false ? <p className="drama-cfg-note">当前视频模型不同步生成声音，剧情段视频没有对白与音效。</p> : null}
                                    </section>
                                </>
                            )}
                        </div>
                    </div>
                    <footer className="drama-config-window-footer">
                        <span>{configPanel ? CONFIG_PANELS[configPanel] : ""}</span>
                        <Button type="primary" onClick={() => setConfigPanel(null)}>
                            完成
                        </Button>
                    </footer>
                </div>
            </AppModal>
        </WorkspacePage>
    );
}
