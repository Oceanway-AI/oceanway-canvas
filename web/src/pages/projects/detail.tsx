import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp, DramaFeedbackProvider } from "./studio/feedback-center";
import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, Select } from "antd";
import { ArrowLeft, ArrowUpRight, CheckCheck, Clapperboard, FileDown, FileUp, Film, Inbox, Layers, List, Pause, Pencil, Play, RotateCcw } from "lucide-react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";

import { WorkspacePage } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { WorkspaceErrorState } from "@/components/layout/workspace-state";
import {
    deleteDramaShot,
    generateDramaSegments,
    getDrama,
    getDramaEpisode,
    insertDramaShot,
    reprocessDramaSegmentVideo,
    releaseDramaMedia,
    rescriptDramaEpisode,
    retryFailedDrama,
    regenerateTruncatedBible,
    listDramaJobs,
    updateDramaSegment,
    updateDramaSegmentReferences,
    writeDramaSegmentPrompts,
    updateDramaShot,
    type DramaEpisodeRow,
    type DramaInboxItem,
    type DramaJob,
    type DramaModelChoice,
    type DramaRetryScope,
    type DramaSegment,
    type DramaShot,
    type DramaShotPatch,
    type DramaShotEditBaseline,
    type DramaEditBaseline,
} from "@/services/api/drama";

import { formatDuration, sourceFormatOf, StagePips } from "./drama-shared";
import { dramaProductionStep } from "@/lib/drama/production-step";
import { CastPanel, SettingsPanel } from "./studio/panels";
import { InboxPanel } from "./studio/inbox-panel";
import { DramaAttention } from "./studio/attention-panel";
import { EpisodeDeleteModal } from "./studio/episode-delete-modal";
import { EpisodeRail } from "./studio/episode-rail";
import { EpisodeAssetPreparation } from "./studio/episode-asset-preparation";
import { EpisodeRenameModal } from "./studio/episode-rename-modal";
import { FirstShotModal } from "./studio/first-shot-modal";
import { SuiteSourceCandidates } from "@/components/suite/source-candidates";
import { useOpenStudioDramaCanvas } from "@/pages/drama/studio-canvas-action";
import { DramaViewSwitch } from "@/components/drama/view-switch";
import { EpisodeRewriteModal, type EpisodeRewriteTarget } from "./studio/episode-rewrite-modal";
import { AddEpisodeModal, type EpisodePlacement } from "./studio/episode-source";
import { StudioOpening } from "./studio/studio-opening";
import { StudioGenesis } from "./studio/genesis";
import { SegmentDialog } from "./studio/segment-dialog";
import { SegmentFilmstrip } from "./studio/segment-filmstrip";
import { QueueBar } from "./studio/queue-bar";
import { ScriptView } from "./studio/script-view";
import { StudioSegmentFocus } from "./studio/segment-focus";
import { promptReady, segmentState } from "./studio/segment-parts";
import { Storyboard, type EpisodeEmpty } from "./studio/storyboard";
import { ProjectAssetAudit } from "./studio/project-asset-audit";
import { AppModal } from "@/components/ui/product/app-modal";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { ProjectScript } from "./studio/project-script";
import { DramaLiveContent } from "@/components/drama/live-content";
import { DramaEditContext, useDramaEditGuard } from "./studio/edit-guard";
import { useDramaTextCommand } from "./studio/text-command";
import { EditCommandRecovery } from "./studio/edit-command-recovery";
import { WorkspaceCommandRecovery } from "./studio/workspace-command-recovery";
import { ProductionActionPreview, type DramaProductionPreview } from "./studio/production-action-preview";
import { DramaProductionControls } from "@/components/drama/production-controls";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { reprocessStudioDramaVideo, type DramaVideoReprocessBasis } from "@/services/drama-video-reprocess";
import { submitDramaEdit, requireCurrentEditResult, saveDramaReferenceSelection } from "@/services/drama-edit-command";
import { dramaWorkspaceRoute, normalizeDramaWorkspaceParams, resolveDramaWorkspaceSegment } from "@/lib/drama/workspace-route";
import { episodeAssetBlockReason, episodeConsoleReadiness } from "@/lib/drama/episode-asset-readiness";
import { dramaKeys, isTypingTarget, useDramaCast, useDramaEpisode, useDramaInvalidate, useDramaSummary, useOpenDramaCanvas } from "./studio/use-studio";
import { agentPageContextKey, dramaAgentViewLabels, type AgentPageContext } from "@/lib/agent-page-context";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { ProjectOverview } from "./project-overview";
import { PostWorkflowFrame, ProductionHeader } from "./original/production-workspace";
import "./drama.css";
import "./workspace.css";
import "./original/migration.css";

type Tab = "board" | "script" | "final";
type StudioView = "production" | "script" | "cast" | "inbox" | "settings";

const AssetImportModal = lazy(() => import("./studio/asset-transfer").then((module) => ({ default: module.AssetImportModal })));
const FinalView = lazy(() => import("./studio/final-view").then((module) => ({ default: module.FinalView })));
const AssetPackageModal = lazy(() => import("./studio/asset-transfer").then((module) => ({ default: module.AssetPackageModal })));
const ChapterPickerModal = lazy(() => import("./studio/chapter-picker").then((module) => ({ default: module.ChapterPickerModal })));

export default function DramaStudioPage() {
    const scope = useUserStore((state) => `${state.user?.id || "guest"}:${state.workspaceContext?.workspaceId || ""}`);
    const { projectId } = useParams();
    return (
        <DramaFeedbackProvider key={`${scope}:${projectId}`} scope={projectId}>
            <DramaStudioWorkspace />
        </DramaFeedbackProvider>
    );
}

function DramaStudioWorkspace() {
    const { projectId = "", episodeId: routeEpisodeId = "" } = useParams();
    const navigate = useNavigate();
    const { message, modal } = useDramaApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const scopedOperations = useUserStore((state) => state.features.dramaEditor?.scopedOperations);
    const [searchParams, setSearchParams] = useSearchParams();
    const workspaceRoute = dramaWorkspaceRoute(searchParams);
    const { view: requestedView, panel, layout } = workspaceRoute;
    const view = routeEpisodeId && requestedView === "studio" ? "production" : requestedView;
    const tab: Tab = workspaceRoute.tab === "final" ? "final" : layout === "table" ? "script" : "board";
    const shotParam = searchParams.get("shot") || "";
    const editGuard = useDramaEditGuard(projectId);
    useEffect(() => {
        const next = normalizeDramaWorkspaceParams(searchParams);
        if (next.toString() !== searchParams.toString()) setSearchParams(next, { replace: true });
    }, [searchParams, setSearchParams]);
    const castFocus = searchParams.get("cast") || "";
    const assetView = searchParams.get("assets") === "episodes" ? "episodes" : "library";
    const [renaming, setRenaming] = useState<DramaEpisodeRow | null>(null);
    const [firstShotOpen, setFirstShotOpen] = useState(false);
    const [rewriting, setRewriting] = useState<EpisodeRewriteTarget | null>(null);
    const [adding, setAdding] = useState(false);
    // 有值时“添加一集”弹窗插到这一集前后，否则追加到末尾。
    const [placement, setPlacement] = useState<EpisodePlacement>();
    const [deleting, setDeleting] = useState<DramaEpisodeRow | null>(null);
    const [pickingChapters, setPickingChapters] = useState(false);
    const [readySelection, setReadySelection] = useState<{ episodeId: string; request: number }>();
    const [filmstripBatch, setFilmstripBatch] = useState<{ episodeId: string; request: number; ids: string[] }>();
    const [readingTruncatedJob, setReadingTruncatedJob] = useState(false);
    const [productionPreview, setProductionPreview] = useState<DramaProductionPreview>();
    const [assetProductionEpisodeId, setAssetProductionEpisodeId] = useState<string>();
    const [assetDialog, setAssetDialog] = useState<"export" | "import" | null>(null);
    const [candidatesOpen, setCandidatesOpen] = useState(false);
    // 窄屏只显示一栏：集列表与制作区用分段切换（宽屏两栏并排，不受影响）。
    const [mobilePane, setMobilePane] = useState<"episodes" | "production">("production");
    const [railOpen, setRailOpen] = useState(false);
    const queryClient = useQueryClient();
    const invalidate = useDramaInvalidate(projectId);
    const handleAssetsChanged = useCallback(() => void invalidate(undefined, { assetsChanged: true }), [invalidate]);

    const summaryQuery = useDramaSummary(projectId);
    const summary = summaryQuery.data;
    const studioCanvas = useOpenStudioDramaCanvas({ id: projectId, name: summary?.project.name || "" });
    const canvas = useOpenDramaCanvas(summary);
    const episodes = summary?.episodes || [];
    const fallbackEpisodeId = (episodes.find((episode) => episode.stage === "review") || episodes.find((episode) => episode.stage !== "done") || episodes[0])?.id || "";
    const episodeId = routeEpisodeId || fallbackEpisodeId;
    useEffect(() => {
        setFilmstripBatch((current) => (current?.episodeId === episodeId ? current : undefined));
        setReadySelection((current) => (current?.episodeId === episodeId ? current : undefined));
    }, [episodeId]);
    const isOverview = !routeEpisodeId && view === "production";
    const isStudioDirectory = view === "studio";
    const isEpisodeWorkspace = Boolean(routeEpisodeId && view === "production");
    const isFinal = !isOverview && view === "production" && tab === "final";
    const [agentLauncherHost, setAgentLauncherHost] = useState<HTMLSpanElement | null>(null);
    const episodeRow = episodes.find((episode) => episode.id === episodeId);
    const awaitingCount = summary?.workflow.awaitingMediaCount ?? 0;
    const running = summary?.production.status === "running";
    const episodeQuery = useDramaEpisode(projectId, routeEpisodeId && view === "production" ? episodeRow : undefined, Boolean(running || (summary?.jobCounts.running || 0) > 0));
    const detail = episodeQuery.data?.episode.id === episodeId ? episodeQuery.data : undefined;
    const readiness = episodeConsoleReadiness(episodeRow?.assetReadiness, detail?.assetReadiness);
    const preparingEpisodeAssets = isEpisodeWorkspace && tab === "board" && !readiness?.ready;
    const needsCast = view === "cast" || view === "settings" || (view === "production" && !isOverview && tab === "board");
    const castQuery = useDramaCast(needsCast ? projectId : "", summary);
    const { cast, byId: castById } = castQuery;
    const isAssetDetailWorkspace = view === "cast" && assetView === "library" && Boolean(castFocus);
    const shots = useMemo(() => detail?.shots || [], [detail]);
    const currentShot = shots.find((shot) => shot.id === shotParam);

    // 短剧制作台向全局小影助手发布当前页面的资源身份。正文始终由服务端读取，
    // 页面只冻结项目、集和镜头 ID，避免助手拿到切页前的旧脚本继续写入。
    const agentView = panel === "inbox" ? panel : preparingEpisodeAssets ? "cast" : isStudioDirectory ? "overview" : view === "production" ? (isOverview ? "overview" : tab) : view;
    const agentShot = routeEpisodeId && (agentView === "script" || agentView === "board") ? shotParam : "";
    const pageContext = useMemo<AgentPageContext | null>(() => {
        if (summary?.project.id !== projectId || (routeEpisodeId && routeEpisodeId !== episodeRow?.id) || (agentShot && currentShot?.id !== agentShot)) return null;
        const segment = preparingEpisodeAssets ? undefined : detail?.segments.find((item) => item.id === searchParams.get("segmentId"));
        return {
            kind: "drama",
            projectId,
            view: agentView,
            ...(routeEpisodeId && !isStudioDirectory ? { episodeId: routeEpisodeId } : {}),
            ...(agentShot ? { shotId: agentShot } : {}),
            ...(routeEpisodeId && segment ? { segmentId: segment.id } : {}),
            ...(view === "cast" && castById.has(castFocus) ? { castId: castFocus } : {}),
        };
    }, [summary?.project.id, projectId, agentView, routeEpisodeId, episodeRow?.id, agentShot, currentShot?.id, isStudioDirectory, preparingEpisodeAssets, detail?.segments, searchParams, view, castById, castFocus]);
    useEffect(() => {
        const store = useGlobalAgentStore.getState();
        if (!pageContext) {
            if (store.page?.context.projectId === projectId) store.setPage(null);
            return;
        }
        store.setPage({
            context: pageContext,
            label: `${summary?.project.name} · ${dramaAgentViewLabels[agentView]}${pageContext.episodeId ? ` · 第 ${episodeRow?.number} 集` : ""}${pageContext.shotId && currentShot ? ` · 镜头 ${currentShot.position + 1}` : ""}`,
            launcherHost: agentLauncherHost,
            hideLauncher: false,
            navigate,
            flushContent: () => editGuard.barrier.flush().then(() => {}),
        });
        const publishedKey = agentPageContextKey(pageContext);
        return () => {
            const current = useGlobalAgentStore.getState().page?.context;
            if (agentPageContextKey(current) === publishedKey) useGlobalAgentStore.getState().setPage(null);
        };
    }, [agentLauncherHost, isAssetDetailWorkspace, currentShot?.position, episodeRow?.number, pageContext, projectId, summary?.project.name, agentView, navigate]);

    const setParams = useCallback(
        (patch: Record<string, string | null>) => {
            const next = new URLSearchParams(searchParams);
            for (const [key, value] of Object.entries(patch)) {
                if (value) next.set(key, value);
                else next.delete(key);
            }
            if (patch.tab === "board" && !("layout" in patch)) next.set("layout", "console");
            if ("segment" in patch && !("segmentId" in patch)) {
                const segment = patch.segment === null ? undefined : detail?.segments.find((item) => item.index === Number(patch.segment));
                if (segment) next.set("segmentId", segment.id);
                else next.delete("segmentId");
            }
            setSearchParams(normalizeDramaWorkspaceParams(next));
        },
        [detail?.segments, searchParams, setSearchParams],
    );
    const discussShot = useCallback(
        (shot: DramaShot) => {
            const context: AgentPageContext = { kind: "drama", view: "script", projectId, episodeId, shotId: shot.id };
            useGlobalAgentStore.getState().setPage({ context, label: `短剧 · 第 ${episodeRow?.number || "—"} 集 · 镜头 ${shot.position + 1}` });
            setParams({ tab: "script", shot: shot.id, segment: null });
            useGlobalAgentStore.getState().requestPrefill({
                text: `请优化当前短剧制作台的这个分镜。先读取最新镜头内容，再根据我的要求提出或执行修改。项目 ID：${projectId}；集 ID：${episodeId}；镜头 ID：${shot.id}。`,
                displayText: `讨论镜头 ${shot.position + 1}`,
            });
        },
        [episodeId, episodeRow?.number, projectId, setParams],
    );
    const selectEpisode = useCallback(
        (id: string) => {
            navigate({ pathname: `/projects/${projectId}/e/${id}`, search: tab === "final" ? "?tab=final" : `?tab=board&layout=${layout}` });
        },
        [navigate, projectId, tab, layout],
    );
    const openStage = useCallback(
        (stage: "overview" | "script" | "assets" | "studio" | "final") => {
            setMobilePane("production");
            if (stage === "overview") {
                navigate(`/projects/${projectId}`);
                return;
            }
            if (stage === "assets") {
                navigate({ pathname: `/projects/${projectId}`, search: "?view=cast" });
                return;
            }
            if (stage === "script") {
                navigate({ pathname: `/projects/${projectId}`, search: "?view=script" });
                return;
            }
            if (stage === "studio") {
                navigate({ pathname: `/projects/${projectId}`, search: "?view=studio" });
                return;
            }
            if (!episodeId) return;
            if (stage === "final") {
                navigate({ pathname: `/projects/${projectId}/e/${episodeId}`, search: "?tab=final" });
                return;
            }
        },
        [episodeId, navigate, projectId],
    );
    const selectedSegment = resolveDramaWorkspaceSegment(preparingEpisodeAssets ? [] : (detail?.segments ?? []), workspaceRoute, Boolean(detail && view === "production" && tab === "board"));
    const promptPreviewSegment = selectedSegment.segment;
    const textCommand = useDramaTextCommand(
        projectId,
        "prompt-slots",
        (id) => void invalidate(id),
        platformIdentity && summary && detail && promptPreviewSegment
            ? {
                  operation: "segment.prompts",
                  episodeId,
                  input: {
                      expectedProductionRevision: summary.production.revision,
                      expectedEpisodeRevision: detail.episode.revision,
                      segments: [promptPreviewSegment.index],
                      expectedSegments: [{ id: promptPreviewSegment.id, index: promptPreviewSegment.index, revision: promptPreviewSegment.revision }],
                  },
              }
            : null,
    );
    const openSegmentIndex = selectedSegment.segment?.index;
    useEffect(() => {
        if (!detail || !selectedSegment.segment || (workspaceRoute.segmentId === selectedSegment.segment.id && workspaceRoute.segmentIndex === selectedSegment.segment.index)) return;
        const next = normalizeDramaWorkspaceParams(searchParams);
        next.set("segment", String(selectedSegment.segment.index));
        next.set("segmentId", selectedSegment.segment.id);
        setSearchParams(next, { replace: true });
    }, [detail, searchParams, selectedSegment.segment, setSearchParams, workspaceRoute.segmentId, workspaceRoute.segmentIndex]);
    // 剧情段弹窗的打开状态放在地址里，刷新或从待处理跳转都能直接回到同一段、同一镜头。
    const openSegment = useCallback(
        (index: number | null, shotId?: string, target?: "prompt") => {
            setParams({
                tab: "board",
                layout: "console",
                segment: index === null ? null : String(index),
                segmentId: index === null ? null : detail?.segments.find((item) => item.index === index)?.id || null,
                shot: index === null ? null : shotId || null,
                edit: target || null,
            });
        },
        [detail?.segments, setParams],
    );
    const openView = useCallback(
        (next: StudioView, extra: Record<string, string | null> = {}) => {
            if (next === "inbox") setParams({ panel: next, ...extra });
            else if (next === "settings") setParams({ view: "settings", panel: null, returnView: view === "settings" ? searchParams.get("returnView") : view, ...extra });
            else setParams({ view: next === "production" ? null : next, panel: null, cast: null, ...extra });
        },
        [setParams, view, searchParams],
    );
    const openEpisodeAssets = (targetId: string) => navigate(`/projects/${projectId}/e/${targetId}?view=cast&assets=episodes`);

    // [ / ] 切换上一集 / 下一集。
    useEffect(() => {
        if (!isEpisodeWorkspace) return;
        const onKey = (event: KeyboardEvent) => {
            if (isTypingTarget(event.target) || event.metaKey || event.ctrlKey || event.altKey) return;
            if (event.key !== "[" && event.key !== "]") return;
            const index = episodes.findIndex((episode) => episode.id === episodeId);
            const next = episodes[index + (event.key === "]" ? 1 : -1)];
            if (next) selectEpisode(next.id);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [episodeId, episodes, selectEpisode, isEpisodeWorkspace]);

    const errorMessage = (error: unknown, fallback: string) => message.error(error instanceof Error ? error.message : fallback);
    const confirmTruncatedBible = async () => {
        if (!summary || readingTruncatedJob) return;
        const revision = summary.production.revision;
        setReadingTruncatedJob(true);
        try {
            const result = platformIdentity ? await listDramaJobs(projectId, { limit: 120, status: "failed" }) : undefined;
            const job = result?.jobs.filter((item) => item.kind === "bible").sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
            if (platformIdentity && (!job?.taskId || job.status !== "failed")) throw new Error("原截断作业已变化，请在任务记录中核对");
            modal.confirm({
                title: "重新生成截断的改编结果？",
                content: "只重新生成本次截断的作品设定，其他制作步骤不会启动。",
                okText: "重新生成本次设定",
                cancelText: "取消",
                onOk: async () => {
                    try {
                        if (platformIdentity)
                            await submitDramaWorkspaceCommand(projectId, {
                                operation: "bible.regenerate_truncated",
                                id: projectId,
                                input: { expectedProductionRevision: revision, expectedJobId: job!.id, expectedTaskId: job!.taskId!, dispatchPolicy: "selected_only" },
                            });
                        else await regenerateTruncatedBible(projectId);
                        await invalidate(episodeId);
                    } catch (reason) {
                        errorMessage(reason, "恢复失败");
                        throw reason;
                    }
                },
            });
        } catch (reason) {
            errorMessage(reason, "原作业读取失败");
        } finally {
            setReadingTruncatedJob(false);
        }
    };
    const patchShot = useMutation({
        mutationFn: async ({ shot, patch }: { shot: DramaShot; patch: DramaShotPatch }) => {
            if (!platformIdentity) return updateDramaShot(projectId, shot.id, patch);
            const result = requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "shot.edit", id: shot.id, input: patch }));
            if (!result.shot || result.episodeRevision === undefined) throw new Error("原保存已受理，镜头回读未完成");
            return { shot: result.shot, episodeRevision: result.episodeRevision, segmentRevision: result.segmentRevision, segmentId: result.segmentId };
        },
        onSuccess: async () => {
            await invalidate(episodeId);
            message.success("分镜已保存；可安全同步的对白已更新到提示词");
        },
        onError: (error) => errorMessage(error, "保存失败"),
    });
    const insertShot = useMutation({
        mutationFn: async ({ shot, position }: { shot: DramaShot; position: "before" | "after" }) => {
            if (!platformIdentity) return (await insertDramaShot(projectId, shot.id, position, shotBaseline(shot))).shot.id;
            const result = await submitDramaWorkspaceCommand(projectId, { operation: "shot.insert", id: shot.id, input: { ...shotBaseline(shot), position } });
            return result.objectId;
        },
        onSuccess: (shotId) => {
            invalidate(episodeId);
            setParams({ shot: shotId });
            message.success("已插入空镜头，原提示词已保留，请核对镜头内容");
        },
        onError: (error) => errorMessage(error, "插入失败"),
    });
    const removeShot = useMutation({
        mutationFn: async (shot: DramaShot) => (platformIdentity ? submitDramaWorkspaceCommand(projectId, { operation: "shot.delete", id: shot.id, input: shotBaseline(shot) }) : deleteDramaShot(projectId, shot.id, shotBaseline(shot))),
        onSuccess: () => {
            invalidate(episodeId);
            setParams({ shot: null });
            message.success("已删除镜头，原提示词已保留，请核对镜头内容");
        },
        onError: (error) => errorMessage(error, "删除失败"),
    });
    const saveSegment = useMutation({
        mutationFn: async ({ segment, override, baseline }: { segment: DramaSegment; override: string; baseline?: DramaEditBaseline }) => {
            const input = { videoPromptOverride: override, expectedRevision: segment.revision, expectedSegmentId: segment.id, ...baseline };
            if (!platformIdentity) return updateDramaSegment(projectId, episodeId, segment.index, override, input);
            const result = requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "segment.edit", episodeId, index: segment.index, input }));
            if (!result.segment || result.episodeRevision === undefined) throw new Error("原保存已受理，片段回读未完成");
            return { saved: result.saved, segment: result.segment, episodeRevision: result.episodeRevision };
        },
        onSuccess: async (_, { override }) => {
            await invalidate(episodeId);
            message.success(override ? "已保存完整视频提示词" : "已恢复模型撰写的版本");
        },
        onError: (error) => {
            errorMessage(error, "保存失败");
        },
    });
    function shotBaseline(shot: DramaShot): DramaShotEditBaseline {
        const segment = detail?.segments.find((item) => item.index === shot.segmentIndex);
        return { expectedEpisodeRevision: detail?.episode.revision, expectedSegmentRevision: segment?.revision, expectedSegmentId: segment?.id };
    }
    const saveReferences = useMutation({
        mutationFn: async ({ segment, patch }: { segment: DramaSegment; patch: Parameters<typeof updateDramaSegmentReferences>[3] }) => {
            const input = { expectedRevision: segment.revision, expectedSegmentId: segment.id, ...patch };
            return saveDramaReferenceSelection(projectId, episodeId, segment.index, input);
        },
        onSuccess: async () => {
            // 二级菜单支持连续添加；等服务端选择刷新后再允许下一次修改。
            await invalidate(episodeId);
            message.success("已保存本段参考与音色选择，请核对提示词中的参考编号");
        },
        onError: (error) => errorMessage(error, "保存失败"),
    });
    const writeSegment = useMutation({
        mutationFn: async (indexes: number[]) => {
            if (platformIdentity && !scopedOperations?.includes("segment.prompts")) throw new Error("当前环境尚未就绪局部提示词派发合同");
            if (editGuard.barrier.changed()) {
                await editGuard.barrier.flush();
                throw new Error("修改已保存，请核对后再次提交提示词重写");
            }
            if (platformIdentity) {
                if (!detail || !summary) throw new Error("作品或分集版本尚未就绪");
                return textCommand.submit({
                    operation: "segment.prompts",
                    episodeId,
                    input: {
                        expectedProductionRevision: summary.production.revision,
                        expectedEpisodeRevision: detail.episode.revision,
                        segments: indexes,
                        expectedSegments: detail.segments.filter((item) => indexes.includes(item.index)).map(({ id, index, revision }) => ({ id, index, revision })),
                    },
                });
            }
            return writeDramaSegmentPrompts(projectId, episodeId, indexes);
        },
        onSuccess: (result) => {
            invalidate(episodeId);
            message.success(`已开始撰写 ${result.queued} 段视频提示词`);
        },
        onError: (error) => errorMessage(error, "操作失败"),
    });
    const repairPrompt = useMutation({
        mutationFn: async ({ itemId, targetEpisodeId, segmentIndex }: { itemId: string; targetEpisodeId: string; segmentIndex: number }) => {
            if (!platformIdentity) return writeDramaSegmentPrompts(projectId, targetEpisodeId, [segmentIndex]);
            if (!summary) throw new Error("作品尚未就绪");
            const current = await getDramaEpisode(projectId, targetEpisodeId);
            const segment = current.segments.find((item) => item.index === segmentIndex);
            if (!segment) throw new Error("原片段已变化，请进入本集核对");
            return textCommand.submit({
                operation: "segment.prompts",
                episodeId: targetEpisodeId,
                input: { expectedProductionRevision: summary.production.revision, expectedEpisodeRevision: current.episode.revision, segments: [segmentIndex], expectedSegments: [{ id: segment.id, index: segment.index, revision: segment.revision }] },
            });
        },
        onSuccess: ({ queued }, { targetEpisodeId }) => {
            invalidate(targetEpisodeId);
            message.success(queued ? "此段提示词已加入重写队列" : "此段已有撰写任务");
        },
        onError: (error) => errorMessage(error, "提示词重写失败"),
    });
    const generateSegments = useMutation({
        mutationFn: async ({ targetId, segments, videoModel }: { targetId: string; segments: number[] | "ready"; videoModel?: DramaModelChoice }) => {
            if (platformIdentity) throw new Error("请选中要生成的片段后操作");
            await editGuard.barrier.flush();
            let indexes = segments;
            if (indexes === "ready") {
                const current = await queryClient.fetchQuery({ queryKey: dramaKeys.episode(projectId, targetId), queryFn: ({ signal }) => getDramaEpisode(projectId, targetId, signal), staleTime: 0 });
                indexes = current.segments.filter((segment) => !segment.videoResourceId && promptReady(segment) && (segment.videoStatus === "" || segment.videoStatus === "draft" || segment.videoStatus === "stale")).map((segment) => segment.index);
                if (!indexes.length) throw new Error("本集当前没有可生成的段，请刷新后查看提示词与视频状态");
            }
            return generateDramaSegments(projectId, targetId, { segments: indexes, ...(videoModel && { videoModel }), onlySelected: true });
        },
        onSuccess: (result, { targetId, segments }) => {
            invalidate(targetId);
            if (!result.queued) {
                message.info("当前没有新的段视频入队");
                return;
            }
            const label = segments === "ready" ? "已就绪的段" : segments.length > 1 ? `${segments.length} 段` : `第 ${segments[0] + 1} 段`;
            message.success(`${label}已加入队列，共 ${result.queued} 个段视频`);
        },
        onError: (error, { targetId }) => {
            void queryClient.invalidateQueries({ queryKey: dramaKeys.episode(projectId, targetId), exact: true });
            void queryClient.invalidateQueries({ queryKey: dramaKeys.summary(projectId), exact: true });
            errorMessage(error, "生成失败");
        },
    });
    const reprocessSegment = useMutation({
        mutationFn: async (basis: DramaVideoReprocessBasis) => (platformIdentity ? reprocessStudioDramaVideo(projectId, basis) : reprocessDramaSegmentVideo(projectId, basis.detail.episode.id, basis.segment.index)),
        onSuccess: (_, basis) => {
            invalidate(basis.detail.episode.id);
            message.success(`第 ${basis.segment.index + 1} 段原视频后处理已受理，不新建模型请求`);
        },
        onError: (error) => {
            invalidate(episodeId);
            errorMessage(error, "重新处理失败");
        },
    });
    const requestReprocess = (segment: DramaSegment) => {
        if (!summary || !detail) {
            message.error("原作品或分集读取版本尚未就绪");
            return;
        }
        reprocessSegment.mutate({ productionRevision: summary.production.revision, detail, segment });
    };
    const rescript = useMutation({
        mutationFn: () => rescriptDramaEpisode(projectId, episodeId),
        onSuccess: () => {
            invalidate(episodeId);
            setParams({ shot: null, segment: null });
            message.success(running ? "正在重新改编本集" : "已继续制作，正在重新改编本集");
        },
        // 剧本已重置但恢复制作被拒（如预算或模型不可用）时，也要刷新到真实状态。
        onError: (error) => {
            invalidate(episodeId);
            errorMessage(error, "操作失败");
        },
    });
    const retry = useMutation({
        mutationFn: async (scope: DramaRetryScope) => {
            if (platformIdentity) throw new Error("请先确认要重试的内容和费用");
            return retryFailedDrama(projectId, scope);
        },
        onSuccess: (result, scope) => {
            const { casts, segments } = result || {};
            if (scope === "all") message.success("已提交全剧失败项，队列会从已有进度继续");
            else if (!result) message.success("已提交重试，可在任务中查看进度");
            else if (scope === "images" && casts) message.success(`已提交 ${casts} 张失败图片重试`);
            else if (scope === "videos" && segments) message.success(`已提交 ${segments} 个失败分镜视频重试`);
            else message.info("当前已没有这类失败项");
        },
        onError: (error) => errorMessage(error, "重试失败"),
        onSettled: () => invalidate(episodeId, { assetsChanged: true }),
    });
    const requestRetry = (scope: DramaRetryScope) => {
        if (!platformIdentity) {
            retry.mutate(scope);
            return;
        }
        if (!summary) {
            message.error("作品读取版本尚未就绪");
            return;
        }
        setProductionPreview({ operation: "retry_failed", target: {}, input: { onlySelected: false, retry: { scope } }, expectedProductionRevision: summary.production.revision, dispatchPolicy: "selected_only" });
    };
    // 手动模式：先看剧本、设定与段提示词，确认后再逐集或全部开始生成参考图与段视频。
    const release = useMutation({
        mutationFn: async ({ target, episodeIds }: { target: "assets" | "storyboards" | "episodes" | "all"; episodeIds?: string[]; readRevision?: number; readEpisodes?: Array<{ id: string; revision: number }> }) => {
            if (platformIdentity) throw new Error("请先确认要生成的内容和费用");
            return releaseDramaMedia(projectId, target, episodeIds);
        },
        onSuccess: (_, { target }) => {
            invalidate(episodeId);
            message.success(target === "assets" ? "开始生成角色、道具与场景参考图" : target === "all" ? "全部集开始生成参考图与段视频" : "本集开始生成参考图与段视频");
        },
        onError: (error) => errorMessage(error, "操作失败"),
    });
    const requestRelease = async (target: "assets" | "storyboards" | "episodes" | "all", selected: DramaEpisodeRow[] = []) => {
        if (!platformIdentity) {
            release.mutate({ target, episodeIds: selected.map((item) => item.id) });
            return;
        }
        if (!summary) {
            message.error("作品读取版本尚未就绪");
            return;
        }
        let current = summary;
        try {
            await editGuard.barrier.flush();
            current = await getDrama(projectId);
        } catch (reason) {
            errorMessage(reason, "保存或读取失败");
            return;
        }
        const currentSelection = selected.map((item) => current.episodes.find((episode) => episode.id === item.id)).filter((item): item is DramaEpisodeRow => Boolean(item));
        if (currentSelection.length !== selected.length) {
            message.error("所选分集已变化，请重新选择");
            return;
        }
        setProductionPreview({
            operation: "media.release",
            target: {},
            input: { onlySelected: false, release: { target, ...(selected.length ? { episodeIds: currentSelection.map((item) => item.id), expectedEpisodes: currentSelection.map((item) => ({ id: item.id, revision: item.revision })) } : {}) } },
            expectedProductionRevision: current.production.revision,
            dispatchPolicy: "selected_only",
        });
    };
    const prepareAssets = (targetId?: string) => {
        const target = episodes.find((item) => item.id === targetId);
        setAssetProductionEpisodeId(target?.id);
        void requestRelease("assets", target ? [target] : []);
    };
    const busy = rescript.isPending || generateSegments.isPending || release.isPending || patchShot.isPending || insertShot.isPending || removeShot.isPending || saveReferences.isPending || saveSegment.isPending || repairPrompt.isPending;
    const openReview = (targetId: string, segmentIndex?: number) => navigate({ pathname: `/projects/${projectId}/e/${targetId}`, search: segmentIndex != null ? `?segment=${segmentIndex}` : "" });

    const openInbox = (item: DramaInboxItem) => {
        if (item.kind === "review" && item.episodeId) {
            openReview(item.episodeId, item.media === "prompt" ? item.segmentIndex : undefined);
            return;
        }
        if (item.castId) {
            openView("cast", { cast: item.castId, assets: null });
            return;
        }
        if (item.kind === "execution_issue") {
            openView("settings");
            return;
        }
        if (item.episodeId) navigate({ pathname: `/projects/${projectId}/e/${item.episodeId}`, search: item.kind === "segment_failed" ? `?segment=${item.segmentIndex}` : "" });
    };
    const jumpToJob = (job: DramaJob) => {
        if (job.kind === "cast_image") openView("cast", { panel: null });
        else if (job.episodeId) navigate({ pathname: `/projects/${projectId}/e/${job.episodeId}`, search: job.shotId ? `?tab=script&shot=${job.shotId}` : "" });
        else openView("script");
    };

    if (summaryQuery.isLoading) return <StudioOpening />;
    if (!summary)
        return (
            <WorkspacePage>
                <WorkspaceErrorState title="作品读取失败" description={summaryQuery.error?.message || "未能读取作品数据。"} actionLabel="重新读取" onRetry={() => void summaryQuery.refetch()} />
            </WorkspacePage>
        );
    if (routeEpisodeId && !episodeRow)
        return (
            <WorkspacePage>
                <WorkspaceErrorState title="剧集不存在" description="原剧集可能已被删除，请返回作品重新选择。" actionLabel="返回作品" onRetry={() => navigate(`/projects/${projectId}`)} />
            </WorkspacePage>
        );

    const { production } = summary;
    const aspectRatio = production.settings.aspectRatio;
    const pendingPrompts = detail?.segments.filter((segment) => !promptReady(segment)) ?? [];
    const videoBlockedReason =
        episodeAssetBlockReason(readiness) ||
        (platformIdentity && !production.runBudgetMaxPoints
            ? "未绑定整剧预算，暂不可生成"
            : pendingPrompts.length
              ? `本集还有 ${pendingPrompts.length} 段提示词待完成`
              : platformIdentity && !scopedOperations?.includes("segment.generate")
                ? "当前环境未开启视频生成"
                : undefined);
    // 手动模式下流水线可能在“运行”却无事可做：明确告诉用户在等他放行。
    const waitingForMedia = awaitingCount > 0 && !(summary.jobCounts.running || summary.jobCounts.queued) && production.status === "running";
    // 本集还没有镜头时按真实状态说明：失败、暂停、未开始、排队都不能显示成“正在编写”。
    const episodeEmpty: EpisodeEmpty =
        detail?.assetReadiness && !detail.assetReadiness.ready
            ? { title: "先准备本集资产", text: episodeRow?.nextAction?.reason || "角色、场景和道具准备好后，再生成正式分镜与提示词。", active: false, action: <Button onClick={() => openEpisodeAssets(episodeId)}>查看本集资产</Button> }
            : detail?.episode.error
              ? {
                    title: "本集剧本编写失败",
                    text: "可以重新改编本集，也可以在待处理中查看失败原因。",
                    active: false,
                    action: (
                        <Button type="primary" loading={rescript.isPending} onClick={() => episodeRow && setRewriting({ episode: episodeRow, scope: "storyboard_and_prompts" })}>
                            重新改编本集
                        </Button>
                    ),
                }
              : production.status === "waiting"
                ? {
                      title: "本集资产已就绪，可生成分镜与提示词",
                      text: "从本集制作操作接续当前阶段；系统会先核对资产，再生成分镜与提示词。",
                      active: false,
                  }
                : production.status === "draft"
                  ? {
                        title: "制作还没开始",
                        text: "可以先手工创建镜头，也可以开始制作后按集编写剧本与分镜。",
                        active: false,
                        action: platformIdentity && detail && !detail.shots.length && !detail.segments.length ? <Button onClick={() => setFirstShotOpen(true)}>手工创建首镜头</Button> : undefined,
                    }
                  : detail?.episode.stage === "queued"
                    ? { title: "排队等待改编", text: "同时只改编少量集，前面的集写完剧本后会自动开始本集。", active: false }
                    : detail?.jobs.some((job) => job.kind === "script" && job.status === "running")
                      ? { title: "正在编写剧本与分镜", text: "进度见底部任务面板。", active: true }
                      : { title: "本集尚未生成分镜", text: "使用本集制作操作继续；也可以手工编辑已有内容。", active: false };
    const segmentEditor =
        tab === "board" && openSegmentIndex !== undefined && detail ? (
            <SegmentDialog
                key={`${projectId}:${episodeId}`}
                productionRevision={production.revision}
                onGenerated={() => void invalidate(episodeId)}
                inline
                filmstrip={
                    <SegmentFilmstrip
                        key={detail.episode.id}
                        segments={detail.segments}
                        selectedId={selectedSegment.segment?.id}
                        castById={castById}
                        onSelect={(segment) => openSegment(segment.index)}
                        onBatch={(ids) => setFilmstripBatch({ episodeId, request: Date.now(), ids })}
                    />
                }
                detail={detail}
                segmentIndex={openSegmentIndex}
                focusPrompt={searchParams.get("edit") === "prompt"}
                shotId={currentShot?.id}
                castById={castById}
                aspectRatio={aspectRatio}
                busy={busy}
                videoBlockedReason={videoBlockedReason}
                writing={writeSegment.isPending}
                onClose={() => setParams({ tab: "board", layout: "table" })}
                onNavigate={openSegment}
                onPatchShot={(shot, patch) => patchShot.mutateAsync({ shot, patch })}
                onInsertShot={(shot, position) => insertShot.mutate({ shot, position })}
                onDeleteShot={(shot) => removeShot.mutate(shot)}
                onDiscussShot={discussShot}
                onSavePrompt={async (segment, override, baseline) => {
                    const result = await saveSegment.mutateAsync({ segment, override, baseline });
                    return result.segment;
                }}
                onSaveReferences={(segment, patch) => saveReferences.mutateAsync({ segment, patch })}
                onWritePrompt={(segment) => writeSegment.mutate([segment.index])}
                onGenerate={(segment, videoModel) => generateSegments.mutate({ targetId: detail.episode.id, segments: [segment.index], videoModel })}
                reprocessing={reprocessSegment.isPending}
                onReprocess={requestReprocess}
                defaultVideoModel={production.settings.models.video}
                promptModel={production.settings.models.promptText || production.settings.models.text}
                videoResolution={production.settings.videoResolution}
                onOpenCast={(id) => openView("cast", { cast: id, assets: null, segment: null, shot: null })}
                onOpenAssets={() => openView("cast", { assets: "episodes", segment: null, shot: null })}
                onOpenCanvas={(segment, target) => void canvas.open({ kind: "segment", episodeId, segmentIndex: segment.index }, target)}
                canvasOpening={Boolean(canvas.opening?.startsWith("segment:"))}
            />
        ) : null;

    return (
        <DramaEditContext value={editGuard.barrier}>
            <WorkspacePage className="!overflow-hidden" fluid scroll={false}>
                <div className="drama-original-workspace">
                    <PostWorkflowFrame step={view === "script" ? 1 : view === "cast" ? 2 : 3} editing={isEpisodeWorkspace}>
                        <StudioSegmentFocus
                            className={`drama-root drama-studio production-shell${isEpisodeWorkspace ? " is-episode-workspace is-video-editor" : ""}${isAssetDetailWorkspace ? " is-asset-detail-workspace" : ""}${routeEpisodeId && view === "production" && tab === "board" ? " is-console-workspace" : ""}`}
                            episodeId={episodeId}
                            openIndex={openSegmentIndex}
                        >
                            {
                                <ProductionHeader
                                    title={summary.project.name}
                                    stage={view === "settings" ? undefined : view === "script" ? "script" : view === "cast" ? "assets" : isStudioDirectory || isEpisodeWorkspace ? "studio" : "overview"}
                                    context={
                                        isEpisodeWorkspace
                                            ? {
                                                  title: `第 ${episodeRow?.number} 集 · ${episodeRow?.title}`,
                                                  backLabel: "返回分集列表",
                                                  onBack: () => openStage("studio"),
                                                  navigation: (
                                                      <>
                                                          <Select
                                                              aria-label="当前分集"
                                                              className="episode-workspace-switcher"
                                                              value={episodeId}
                                                              onChange={selectEpisode}
                                                              showSearch
                                                              optionFilterProp="label"
                                                              options={episodes.map((item) => ({ value: item.id, label: `第 ${item.number} 集 · ${item.title}` }))}
                                                          />
                                                          <SegmentedControl<"console" | "table" | "final">
                                                              ariaLabel="本集视图"
                                                              value={tab === "final" ? "final" : layout}
                                                              onChange={(value) => setParams({ tab: value === "final" ? "final" : "board", layout: value === "final" ? null : value })}
                                                              options={[
                                                                  { value: "console", label: readiness?.ready ? "制片台" : "素材准备" },
                                                                  { value: "table", label: "分镜表" },
                                                              ]}
                                                          />
                                                      </>
                                                  ),
                                              }
                                            : isAssetDetailWorkspace
                                              ? {
                                                    title: castById.get(castFocus)?.name || "资产详情",
                                                    backLabel: "返回资产列表",
                                                    onBack: () => setParams({ cast: null }),
                                                }
                                              : view === "cast" && routeEpisodeId
                                                ? {
                                                      title: `第 ${episodeRow?.number} 集 · 本集素材`,
                                                      backLabel: "返回本集制作",
                                                      onBack: () => openView("production", { assets: null }),
                                                  }
                                                : view === "settings"
                                                  ? {
                                                        title: "制作设置",
                                                        backLabel: "返回制作内容",
                                                        onBack: () => setParams({ view: searchParams.get("returnView"), returnView: null, section: null }),
                                                    }
                                                  : undefined
                                    }
                                    onStage={openStage}
                                    onSettings={() => openView("settings")}
                                    canvas={<DramaViewSwitch view="production" busy={canvas.opening !== null} onSwitch={() => void canvas.open(routeEpisodeId ? { kind: "episode", episodeId: routeEpisodeId } : undefined)} />}
                                    tools={[
                                        ...(isEpisodeWorkspace
                                            ? [
                                                  { key: "episode-rail", icon: <List size={16} />, label: railOpen ? "隐藏分集列表" : "显示分集列表", onClick: () => setRailOpen((value) => !value) },
                                                  { key: "episode-rename", icon: <Pencil size={16} />, label: "重命名本集", disabled: !episodeRow, onClick: () => episodeRow && setRenaming(episodeRow) },
                                                  { key: "episode-final", icon: <FileDown size={16} />, label: "本集成片 / 导出", onClick: () => setParams({ tab: "final", layout: null }) },
                                                  { type: "divider" as const },
                                              ]
                                            : []),
                                        { key: "retry-settings", icon: <RotateCcw size={16} />, label: "失败重试设置", onClick: () => openView("settings", { section: "execution" }) },
                                        { type: "divider" },
                                        { key: "import", icon: <FileUp size={16} />, label: "导入资产包", onClick: () => setAssetDialog("import") },
                                        { key: "export", icon: <FileDown size={16} />, label: "打包作品资产", onClick: () => setAssetDialog("export") },
                                        { key: "candidates", icon: <Layers size={16} />, label: "候选与采用", onClick: () => setCandidatesOpen(true) },
                                        { type: "divider" },
                                        { key: "studio", icon: <ArrowUpRight size={16} />, label: "在 Studio 打开同一画布", disabled: studioCanvas.opening, onClick: () => void studioCanvas.open(message.error) },
                                        ...(production.status === "waiting" && production.stage === "bible" && production.runBudgetMaxPoints && production.pauseReason?.includes("作品圣经解析失败")
                                            ? [{ key: "recover", icon: <RotateCcw size={16} />, label: "恢复截断作业", disabled: readingTruncatedJob, onClick: () => void confirmTruncatedBible() }]
                                            : []),
                                    ]}
                                >
                                    <DramaAttention summary={summary} open={panel === "inbox"} onOpenChange={(open) => setParams({ panel: open ? "inbox" : null })}>
                                        <InboxPanel
                                            items={summary.inbox}
                                            total={summary.inboxCount}
                                            failureCount={summary.inboxFailureCount}
                                            retryCounts={summary.inboxRetryCounts}

                                            retrying={retry.isPending ? retry.variables : undefined}
                                            releasing={release.isPending}
                                            onRetry={requestRetry}
                                            onOpen={openInbox}
                                        />
                                    </DramaAttention>
                                    <span className="inline-flex empty:hidden" ref={setAgentLauncherHost} />
                                </ProductionHeader>
                            }
                            <SuiteSourceCandidates projectId={projectId} open={candidatesOpen} onOpenChange={setCandidatesOpen} />

                            {view === "settings" ? (
                                <SettingsPanel
                                    key={projectId}
                                    projectId={projectId}
                                    production={production}
                                    novel={(summary.project.sourceType || "novel") === "novel"}
                                    episodeCount={episodes.length}
                                    awaitingMediaCount={awaitingCount}
                                    cast={cast}
                                    onChanged={handleAssetsChanged}
                                    onOpenAssets={() => openView("cast")}
                                    episodes={episodes}
                                    onLocate={(target) =>
                                        target.castId
                                            ? openView("cast", { cast: target.castId })
                                            : target.episodeId &&
                                              navigate(
                                                  `/projects/${projectId}/e/${target.episodeId}?view=production&tab=${target.shotId ? "script" : "board"}${target.shotId ? `&shot=${target.shotId}` : target.segmentId ? `&segmentId=${target.segmentId}` : ""}`,
                                              )
                                    }
                                    section={
                                        (["models", "storyboard", "consistency", "execution", "tools"].includes(searchParams.get("section") || "") ? searchParams.get("section") : "models") as "models" | "storyboard" | "consistency" | "execution" | "tools"
                                    }
                                    onSectionChange={(section) => setParams({ section })}
                                />
                            ) : isOverview || isStudioDirectory ? (
                                <ProjectOverview
                                    key={isStudioDirectory ? "episodes" : "overview"}
                                    mode={isStudioDirectory ? "episodes" : "overview"}
                                    summary={summary}
                                    view={searchParams.get("overview") === "matrix" ? "matrix" : "cards"}
                                    onViewChange={(value) => setParams({ overview: value })}
                                    onAddEpisode={() => {
                                        setPlacement(undefined);
                                        setAdding(true);
                                    }}
                                    onRenameEpisode={setRenaming}
                                    onDeleteEpisode={setDeleting}
                                    onOpenEpisode={(id, nextTab) => navigate({ pathname: `/projects/${projectId}/e/${id}`, search: nextTab && nextTab !== "board" ? `?tab=${nextTab}` : "" })}
                                    onOpenStage={openStage}
                                    onAuditAssets={() => openView("cast", { assets: "episodes" })}
                                    onOpenEpisodeAssets={openEpisodeAssets}
                                    onPrepareAssets={prepareAssets}
                                    onSettings={() => openView("settings")}
                                    onAskAgent={(text) => pageContext && useGlobalAgentStore.getState().requestPrefill({ text, target: { canvasId: "", pageContext } })}
                                    onOpenInbox={(item) => (item ? openInbox(item) : openView("inbox"))}
                                    onRepairPrompt={(item) =>
                                        item.episodeId &&
                                        modal.confirm({
                                            title: `重写${item.title}的提示词？`,
                                            content: "将调用作品的文本模型，按实际用量计费。已有手写稿会保留供你比较。",
                                            okText: "重写此段",
                                            cancelText: "取消",
                                            onOk: () => repairPrompt.mutateAsync({ itemId: item.id, targetEpisodeId: item.episodeId!, segmentIndex: item.segmentIndex }),
                                        })
                                    }
                                    repairingPromptId={repairPrompt.isPending ? repairPrompt.variables?.itemId : undefined}
                                />
                            ) : view === "script" ? (
                                <ProjectScript
                                    summary={summary}
                                    chapterId={searchParams.get("chapter") || ""}
                                    onChapter={(id) => setParams({ chapter: id || null })}
                                    onEpisode={(id) => navigate(`/projects/${projectId}/e/${id}?tab=board&layout=console`)}
                                    onChanged={() => void invalidate(episodeId)}
                                />
                            ) : view === "cast" ? (
                                <section className="drama-assets-workspace" aria-label="项目资产">
                                    <DramaLiveContent summary={summary} view="assets" />
                                    {!isAssetDetailWorkspace ? (
                                        <div className="drama-assets-workspace-head">
                                            <SegmentedControl<"library" | "episodes">
                                                ariaLabel="项目资产视图"
                                                value={assetView}
                                                onChange={(value) => setParams({ assets: value === "episodes" ? "episodes" : null, cast: null })}
                                                options={[
                                                    { label: "资产库", value: "library" },
                                                    { label: "按集核查", value: "episodes" },
                                                ]}
                                            />
                                            <span>人物、环境与道具统一管理，按分镜核对参考配置</span>
                                        </div>
                                    ) : null}
                                    {castQuery.isLoading ? (
                                        <DramaContentSkeleton kind={isAssetDetailWorkspace ? "asset-detail" : "assets"} />
                                    ) : castQuery.isError && !castQuery.data ? (
                                        <WorkspaceErrorState title="项目资产读取失败" description="当前无法核对资产配置，请重试。" onRetry={() => void castQuery.refetch()} />
                                    ) : assetView === "episodes" ? (
                                        <ProjectAssetAudit
                                            projectId={projectId}
                                            episodes={episodes}
                                            cast={cast}
                                            activeEpisodeId={episodeId}
                                            onOpenCast={(id) => setParams({ assets: null, cast: id })}
                                            onOpenSegment={(id, index) => navigate({ pathname: `/projects/${projectId}/e/${id}`, search: `?segment=${index}` })}
                                        />
                                    ) : (
                                        <CastPanel
                                            projectId={projectId}
                                            productionRevision={production.revision}
                                            onOpenAffected={(item) => navigate(`/projects/${projectId}/e/${item.episodeId}?tab=board&layout=console&segment=${item.index}&segmentId=${encodeURIComponent(item.segmentId)}`)}
                                            cast={cast}
                                            ratios={{ character: production.settings.assets.characterRatio }}
                                            focusId={castFocus}
                                            onOpenModelSettings={() => openView("settings", { section: "models" })}
                                            assetsPending={episodes.some((item) => !item.assetReadiness?.ready)}
                                            releasing={release.isPending && release.variables?.target === "assets"}
                                            onReleaseAssets={() => prepareAssets()}
                                            onFocus={(id) => setParams({ cast: id })}
                                            onOpenInbox={() => openView("inbox")}
                                            onChanged={handleAssetsChanged}
                                            onOpenCanvas={(castId) => void canvas.open({ kind: "cast", castId })}
                                            canvasOpening={canvas.opening?.startsWith("cast:") ? canvas.opening.slice("cast:".length) : undefined}
                                        />
                                    )}
                                </section>
                            ) : !episodes.length ? (
                                <StudioGenesis summary={summary} />
                            ) : (
                                <div className={`drama-body is-inspector-hidden${railOpen ? "" : " is-rail-collapsed"}`} data-mobile-pane={mobilePane}>
                                    <div className="drama-mobile-tabs">
                                        <SegmentedControl<"episodes" | "production">
                                            block
                                            size="sm"
                                            ariaLabel="切换集列表与制作区"
                                            value={mobilePane}
                                            onChange={(value) => {
                                                setMobilePane(value);
                                                setRailOpen(value === "episodes");
                                            }}
                                            options={[
                                                { label: `剧集 · ${episodes.length}`, value: "episodes" },
                                                { label: "制作", value: "production" },
                                            ]}
                                        />
                                    </div>
                                    <EpisodeRail
                                        episodes={episodes}
                                        currentId={episodeId}
                                        planning={!production.planDone}
                                        reservedChapters={production.reservedChapterCount}
                                        onSelect={(id) => {
                                            selectEpisode(id);
                                            setMobilePane("production");
                                        }}
                                        onAdd={() => {
                                            setPlacement(undefined);
                                            setAdding(true);
                                        }}
                                        onInsert={(episode, position) => {
                                            setPlacement({ anchorId: episode.id, anchorNumber: episode.number, anchorRevision: episode.revision, position });
                                            setAdding(true);
                                        }}
                                        onRename={setRenaming}
                                        onRewrite={(episode, scope) => setRewriting({ episode, scope })}
                                        onDelete={setDeleting}
                                        onPickChapters={() => setPickingChapters(true)}
                                    />
                                    <main className="drama-main">
                                        {!preparingEpisodeAssets && (
                                            <nav className="drama-episode-toolbar" aria-label="本集制作操作">
                                                <span className="episode-workspace-ratio">{aspectRatio}</span>
                                                <DramaProductionControls summary={summary} episodeId={episodeId} onOpenFinal={(id) => navigate(`/projects/${projectId}/e/${id}?tab=final`)} />
                                            </nav>
                                        )}
                                        {episodeRow && !isFinal && tab !== "board" ? (
                                            <div className="drama-ep-header">
                                                <div className="drama-ep-heading">
                                                    <div className="drama-eyebrow">
                                                        第 {episodeRow.number} 集 · {dramaProductionStep(episodeRow).label}
                                                    </div>
                                                    <h2 title={episodeRow.title}>
                                                        {episodeRow.title}
                                                        <button type="button" className="drama-title-edit" aria-label="重命名本集" onClick={() => setRenaming(episodeRow)}>
                                                            <Pencil className="size-3.5" />
                                                        </button>
                                                    </h2>
                                                    <p>
                                                        <span>{episodeRow.shotCount} 镜</span>
                                                        {episodeRow.durationMs ? <span>{formatDuration(episodeRow.durationMs)}</span> : null}
                                                        <StagePips episode={episodeRow} size="md" />
                                                    </p>
                                                </div>
                                            </div>
                                        ) : null}
                                        <div className={`drama-scroll thin-scrollbar${isFinal ? " drama-cut-host" : tab === "board" ? " drama-console-scroll" : ""}`}>
                                            {!detail && episodeQuery.isError ? (
                                                <WorkspaceErrorState compact title="暂时无法读取本集" description="请重新读取本集素材与分镜。" actionLabel="重新读取" onRetry={() => void episodeQuery.refetch()} />
                                            ) : !detail ? (
                                                <DramaContentSkeleton kind="storyboard" />
                                            ) : tab === "board" && !readiness ? (
                                                <WorkspaceErrorState compact title="暂时无法确认本集资产状态" description="请刷新后重试；你仍可切换到分镜表查看和编辑已有内容。" />
                                            ) : tab === "board" && readiness && !readiness.ready ? (
                                                <EpisodeAssetPreparation
                                                    readiness={readiness}
                                                    episodeNumber={detail.episode.number}
                                                    actions={
                                                        <DramaProductionControls
                                                            summary={summary}
                                                            episodeId={episodeId}
                                                            onOpenFinal={(id) => navigate(`/projects/${projectId}/e/${id}?tab=final`)}
                                                            secondaryActions={
                                                                (!platformIdentity || scopedOperations?.includes("media.release")) && (
                                                                    <Button className="btn" onClick={() => openEpisodeAssets(episodeId)}>
                                                                        管理资产
                                                                    </Button>
                                                                )
                                                            }
                                                        />
                                                    }
                                                    onOpenAssets={() => openEpisodeAssets(episodeId)}
                                                    onOpenCast={(id) => openView("cast", { cast: id })}
                                                />
                                            ) : tab === "board" ? (
                                                <>
                                                    {selectedSegment.missing ? <WorkspaceErrorState compact title="原片段已变化" description="原片段已被删除或重新拆分，请从下方选择当前片段。" /> : segmentEditor}
                                                    {selectedSegment.missing && detail.segments.length ? <SegmentFilmstrip segments={detail.segments} castById={castById} onSelect={(segment) => openSegment(segment.index)} /> : null}
                                                    <AppDrawer
                                                        rootClassName="drama-root"
                                                        title="片段批量操作"
                                                        size="large"
                                                        open={filmstripBatch?.episodeId === episodeId || readySelection?.episodeId === episodeId}
                                                        onClose={() => {
                                                            setFilmstripBatch(undefined);
                                                            setReadySelection(undefined);
                                                        }}
                                                    >
                                                        <Storyboard
                                                            projectId={projectId}
                                                            episodeId={episodeId}
                                                            productionRevision={production.revision}
                                                            episodeRevision={detail.episode.revision}
                                                            selectReadyRequest={readySelection?.episodeId === episodeId ? readySelection.request : undefined}
                                                            selectionRequest={filmstripBatch?.episodeId === episodeId ? filmstripBatch : undefined}
                                                            onGenerated={() => void invalidate(episodeId)}
                                                            key={episodeId}
                                                            shots={shots}
                                                            segments={detail.segments}
                                                            aspectRatio={aspectRatio}
                                                            castById={castById}
                                                            defaultVideoModel={production.settings.models.video}
                                                            videoContinuity={production.settings.videoContinuity}
                                                            videoResolution={production.settings.videoResolution}
                                                            busy={busy}
                                                            videoBlockedReason={videoBlockedReason}
                                                            assetReadiness={detail.assetReadiness}
                                                            onOpenAssets={() => openEpisodeAssets(episodeId)}
                                                            keyboardEnabled={false}
                                                            onOpen={openSegment}
                                                            onGenerate={(segments, videoModel) => generateSegments.mutate({ targetId: detail.episode.id, segments, videoModel })}
                                                            onReprocess={requestReprocess}
                                                            reprocessing={reprocessSegment.isPending ? reprocessSegment.variables?.segment.index : undefined}
                                                            onWritePrompts={(indexes) => writeSegment.mutate(indexes)}
                                                            empty={episodeEmpty}
                                                        />
                                                    </AppDrawer>
                                                    {!detail.segments.length ? (
                                                        <section className="drama-genesis">
                                                            <div className="drama-genesis-card">
                                                                <h2>{episodeEmpty.title}</h2>
                                                                <p>{episodeEmpty.text}</p>
                                                                {episodeEmpty.action ? <div className="drama-genesis-action">{episodeEmpty.action}</div> : null}
                                                            </div>
                                                        </section>
                                                    ) : null}
                                                </>
                                            ) : tab === "script" ? (
                                                <ScriptView
                                                    projectId={projectId}
                                                    detail={detail}
                                                    storyboard={production.settings.storyboard}
                                                    currentId={currentShot?.id || ""}
                                                    busy={busy}
                                                    onCurrent={(id) => {
                                                        const shot = detail.shots.find((item) => item.id === id);
                                                        setParams({ shot: id, segment: shot ? String(shot.segmentIndex) : null });
                                                    }}
                                                    onRescript={() => episodeRow && setRewriting({ episode: episodeRow, scope: "storyboard_and_prompts" })}
                                                    onPatchShot={(shot, patch) => patchShot.mutateAsync({ shot, patch })}
                                                    onInsertShot={(shot, position) => insertShot.mutate({ shot, position })}
                                                    onDeleteShot={(shot) => removeShot.mutate(shot)}
                                                    onDiscussShot={discussShot}
                                                    onSourceSaved={(again) => {
                                                        invalidate(episodeId);
                                                        if (again && episodeRow) setRewriting({ episode: episodeRow, scope: "storyboard_and_prompts" });
                                                    }}
                                                    empty={episodeEmpty}
                                                />
                                            ) : (
                                                <Suspense fallback={<DramaContentSkeleton kind="timeline" />}>
                                                    <FinalView
                                                        key={episodeId}
                                                        projectId={projectId}
                                                        title={summary.project.name}
                                                        detail={detail}
                                                        aspectRatio={aspectRatio}
                                                        onOpenStudio={() => navigate(`/projects/${projectId}/e/${episodeId}?tab=board&layout=console`)}
                                                        onOpenSegment={(index) => openSegment(index)}
                                                        onFinalSaved={() => void invalidate(episodeId)}
                                                    />
                                                </Suspense>
                                            )}
                                        </div>
                                    </main>
                                </div>
                            )}

                            <div>
                                {platformIdentity ? <EditCommandRecovery projectId={projectId} onRecovered={() => void invalidate(episodeId, { assetsChanged: true })} /> : null}
                                {platformIdentity ? <WorkspaceCommandRecovery projectId={projectId} onRecovered={() => void invalidate(episodeId, { assetsChanged: true, renumbered: true })} /> : null}
                                {textCommand.notice}
                                <QueueBar projectId={projectId} summary={summary} open={panel === "jobs"} onOpenChange={(open) => setParams({ panel: open ? "jobs" : null })} onJump={jumpToJob} />
                            </div>
                            <AddEpisodeModal
                                open={adding}
                                projectId={projectId}
                                productionRevision={production.revision}
                                nextNumber={placement ? placement.anchorNumber + (placement.position === "after" ? 1 : 0) : (episodes[episodes.length - 1]?.number || 0) + 1}
                                placement={placement}
                                defaultFormat={sourceFormatOf((placement ? episodes.find((episode) => episode.id === placement.anchorId) : episodes[episodes.length - 1])?.sourceFormat)}
                                blockedReason={production.planDone ? undefined : `前面的章节还在分集规划，完成后才能${placement ? "插入" : "追加"}新的一集。`}
                                onClose={() => setAdding(false)}
                                onAdded={(id) => {
                                    setAdding(false);
                                    invalidate(id, { renumbered: Boolean(placement) });
                                    selectEpisode(id);
                                }}
                            />
                            {productionPreview ? (
                                <ProductionActionPreview
                                    projectId={projectId}
                                    input={productionPreview}
                                    episodeNames={new Map(episodes.map((item) => [item.id, `第 ${item.number} 集 · ${item.title}`]))}
                                    assetEpisodeId={assetProductionEpisodeId}
                                    onAssetScopeChange={(all) => {
                                        const target = episodes.find((item) => item.id === assetProductionEpisodeId);
                                        void requestRelease("assets", !all && target ? [target] : []);
                                    }}
                                    onClose={() => {
                                        setProductionPreview(undefined);
                                        setAssetProductionEpisodeId(undefined);
                                    }}
                                    onSubmitted={() => {
                                        void invalidate(episodeId, { assetsChanged: true });
                                        message.success("已提交，可在任务中查看进度");
                                    }}
                                />
                            ) : null}
                            {renaming ? <EpisodeRenameModal key={renaming.id} projectId={projectId} episode={renaming} onClose={() => setRenaming(null)} /> : null}
                            {firstShotOpen && detail ? (
                                <FirstShotModal
                                    key={episodeId}
                                    projectId={projectId}
                                    episodeId={episodeId}
                                    productionRevision={production.revision}
                                    episodeRevision={detail.episode.revision}
                                    onClose={() => setFirstShotOpen(false)}
                                    onSaved={(id) => {
                                        setFirstShotOpen(false);
                                        void invalidate(episodeId);
                                        setParams({ shot: id });
                                    }}
                                />
                            ) : null}
                            {rewriting ? (
                                <EpisodeRewriteModal
                                    key={`${rewriting.episode.id}:${rewriting.scope}`}
                                    projectId={projectId}
                                    target={rewriting}
                                    settings={production.settings}
                                    productionRevision={production.revision}

                                    onClose={() => setRewriting(null)}
                                    onQueued={() => {
                                        void invalidate(rewriting.episode.id);
                                        if (rewriting.episode.id === episodeId) setParams({ shot: null, segment: null });
                                        setRewriting(null);
                                    }}
                                />
                            ) : null}
                            <EpisodeDeleteModal
                                projectId={projectId}
                                productionRevision={production.revision}
                                episode={deleting}
                                blockedReason={!production.planDone ? "前面的章节还在分集规划，完成后才能删除。" : episodes.length <= 1 ? "作品至少保留一集；不再需要这部作品时，可以在作品列表里删除整部作品。" : undefined}
                                onClose={() => setDeleting(null)}
                                onDeleted={(id) => {
                                    setDeleting(null);
                                    // 删掉当前集时停在原位置的下一集，没有下一集时回到上一集。
                                    const index = episodes.findIndex((episode) => episode.id === id);
                                    const neighbor = episodes[index + 1] || episodes[index - 1];
                                    if (id === episodeId && neighbor) selectEpisode(neighbor.id);
                                    invalidate(undefined, { renumbered: true, removedEpisodeId: id });
                                }}
                            />
                            <Suspense
                                fallback={
                                    <AppModal
                                        open
                                        title={pickingChapters ? "选择章节" : assetDialog === "export" ? "导出资产包" : "导入资产包"}
                                        footer={null}
                                        onCancel={() => {
                                            setPickingChapters(false);
                                            setAssetDialog(null);
                                        }}
                                    >
                                        <DramaContentSkeleton kind={pickingChapters ? "chapters" : "settings"} />
                                    </AppModal>
                                }
                            >
                                {pickingChapters ? (
                                    <ChapterPickerModal
                                        open={pickingChapters}
                                        projectId={projectId}
                                        productionRevision={production.revision}
                                        defaultPerEpisode={production.settings.chaptersPerEpisode || 1}
                                        blockedReason={production.planDone ? undefined : "前面的章节还在分集规划，完成后才能加入新的章节。"}
                                        onClose={() => setPickingChapters(false)}
                                        onProduced={(ids) => {
                                            setPickingChapters(false);
                                            invalidate(ids[0]);
                                            if (ids[0]) selectEpisode(ids[0]);
                                        }}
                                    />
                                ) : null}
                                {assetDialog === "export" ? <AssetPackageModal open projectId={projectId} episodes={episodes} onClose={() => setAssetDialog(null)} /> : null}
                                {assetDialog === "import" ? <AssetImportModal open projectId={projectId} onClose={() => setAssetDialog(null)} /> : null}
                            </Suspense>
                        </StudioSegmentFocus>
                    </PostWorkflowFrame>
                </div>
            </WorkspacePage>
            {editGuard.dialog}
        </DramaEditContext>
    );
}
