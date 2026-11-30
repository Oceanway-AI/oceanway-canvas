import { useCallback, useEffect, useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { App, Button, Dropdown } from "antd";
import { ArrowLeft, Brush, ChevronDown, Clapperboard, FileDown, FileUp, Film, Inbox, MoreHorizontal, Pause, Pencil, Play, ScrollText, Settings2, UsersRound } from "lucide-react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";

import { WorkspacePage } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import {
    deleteDramaShot,
    generateDramaSegments,
    getDrama,
    insertDramaShot,
    pauseDrama,
    reprocessDramaSegmentVideo,
    regenerateDramaCast,
    releaseDramaMedia,
    renameDramaEpisode,
    rescriptDramaEpisode,
    retryFailedDrama,
    startDrama,
    updateDramaSegment,
    updateDramaSegmentReferences,
    updateDramaSettings,
    writeDramaSegmentPrompts,
    updateDramaShot,
    type DramaEpisodeRow,
    type DramaInboxItem,
    type DramaJob,
    type DramaModelChoice,
    type DramaSegment,
    type DramaShot,
    type DramaShotPatch,
} from "@/services/api/drama";

import { formatCount, formatDuration, sourceFormatOf, StagePips, STAGE_LABEL } from "./drama-shared";
import { CastPanel, InboxPanel, SettingsPanel } from "./studio/panels";
import { EpisodeDeleteModal } from "./studio/episode-delete-modal";
import { EpisodeRail } from "./studio/episode-rail";
import { EpisodeOverview } from "./studio/episode-overview";
import { EpisodeConsole } from "./studio/episode-console";
import { AssetMatchDialog } from "./studio/asset-match-dialog";
import { AddEpisodeModal, type EpisodePlacement } from "./studio/episode-source";
import { AssetImportModal, AssetPackageModal } from "./studio/asset-transfer";
import { ChapterPickerModal } from "./studio/chapter-picker";
import { FinalView } from "./studio/final-view";
import { StudioGenesis } from "./studio/genesis";
import { SegmentDialog } from "./studio/segment-dialog";
import { QueueBar } from "./studio/queue-bar";
import { ScriptView } from "./studio/script-view";
import { Storyboard, type EpisodeEmpty } from "./studio/storyboard";
import { isTypingTarget, useDramaCast, useDramaEpisode, useDramaInvalidate, useDramaSummary, useOpenDramaCanvas } from "./studio/use-studio";
import { progressFillStyle } from "@/lib/progress-fill";
import "./drama.css";
import "./drama-workbench.css";

type Tab = "board" | "script" | "final" | "shots";
type StudioView = "production" | "cast" | "inbox" | "settings";

export default function DramaStudioPage() {
    const { projectId = "", episodeId: routeEpisodeId = "" } = useParams();
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [searchParams, setSearchParams] = useSearchParams();
    const tab = (["board", "script", "final", "shots"].includes(searchParams.get("tab") || "") ? searchParams.get("tab") : "board") as Tab;
    const shotParam = searchParams.get("shot") || "";
    const view = (["cast", "inbox", "settings"].includes(searchParams.get("view") || "") ? searchParams.get("view") : "production") as StudioView;
    const castFocus = searchParams.get("cast") || "";
    const [renaming, setRenaming] = useState(false);
    const [adding, setAdding] = useState(false);
    // 有值时“添加一集”弹窗插到这一集前后，否则追加到末尾。
    const [placement, setPlacement] = useState<EpisodePlacement>();
    const [deleting, setDeleting] = useState<DramaEpisodeRow | null>(null);
    const [pickingChapters, setPickingChapters] = useState(false);
    const [assetDialog, setAssetDialog] = useState<"export" | "import" | null>(null);
    const [matchScope, setMatchScope] = useState<"project" | "segment" | null>(null);
    const overview = view === "production" && !routeEpisodeId;
    const episodeWorkspace = view === "production" && Boolean(routeEpisodeId) && tab !== "script";
    // 窄屏只显示一栏：集列表与制作区用分段切换（宽屏两栏并排，不受影响）。
    const [mobilePane, setMobilePane] = useState<"episodes" | "production">("production");
    const invalidate = useDramaInvalidate(projectId);

    const summaryQuery = useDramaSummary(projectId);
    const summary = summaryQuery.data;
    const canvas = useOpenDramaCanvas(summary);
    const episodes = summary?.episodes || [];
    const episodeId = episodes.some((episode) => episode.id === routeEpisodeId) ? routeEpisodeId : (episodes.find((episode) => episode.stage === "review") || episodes.find((episode) => episode.stage !== "done") || episodes[0])?.id || "";
    const episodeRow = episodes.find((episode) => episode.id === episodeId);
    const awaitingCount = episodes.filter((episode) => episode.awaitingMedia).length;
    const workItems = summary?.inbox.filter((item) => !["paused", "review", "media_ready"].includes(item.kind)) || [];
    const running = summary?.production.status === "running";
    const episodeQuery = useDramaEpisode(projectId, episodeId, Boolean(running || (summary?.jobCounts.running || 0) > 0));
    const detail = episodeQuery.data?.episode.id === episodeId ? episodeQuery.data : undefined;
    const { cast, byId: castById } = useDramaCast(projectId, Boolean(running));
    const shots = useMemo(() => detail?.shots || [], [detail]);
    const currentShot = shots.find((shot) => shot.id === shotParam);

    const setParams = useCallback(
        (patch: Record<string, string | null>) => {
            const next = new URLSearchParams(searchParams);
            for (const [key, value] of Object.entries(patch)) {
                if (value) next.set(key, value);
                else next.delete(key);
            }
            setSearchParams(next, { replace: true });
        },
        [searchParams, setSearchParams],
    );
    const selectEpisode = useCallback(
        (id: string) => {
            navigate({ pathname: `/projects/${projectId}/e/${id}`, search: tab === "board" ? "" : `?tab=${tab}` });
        },
        [navigate, projectId, tab],
    );
    const segmentParam = searchParams.get("segment");
    const openSegmentIndex = segmentParam !== null && /^\d+$/.test(segmentParam) ? Number(segmentParam) : undefined;
    // 剧情段弹窗的打开状态放在地址里，刷新或从待处理跳转都能直接回到同一段、同一镜头。
    const openSegment = useCallback((index: number | null, shotId?: string) => setParams({ segment: index === null ? null : String(index), shot: index === null ? null : shotId || null }), [setParams]);
    const openView = useCallback((next: StudioView, extra: Record<string, string | null> = {}) => setParams({ view: next === "production" ? null : next, cast: null, ...extra }), [setParams]);

    // [ / ] 切换上一集 / 下一集。
    useEffect(() => {
        const onKey = (event: KeyboardEvent) => {
            if (isTypingTarget(event.target) || event.metaKey || event.ctrlKey || event.altKey) return;
            if (event.key !== "[" && event.key !== "]") return;
            const index = episodes.findIndex((episode) => episode.id === episodeId);
            const next = episodes[index + (event.key === "]" ? 1 : -1)];
            if (next) selectEpisode(next.id);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [episodeId, episodes, selectEpisode]);

    const errorMessage = (error: unknown, fallback: string) => message.error(error instanceof Error ? error.message : fallback);
    // Legacy projects may still require sample approval. Explicit generation uses
    // the native auto mode; opening a page never changes settings or starts work.
    const prepareGeneration = async () => {
        const latest = await getDrama(projectId);
        if (latest.production.settings.reviewMode !== "auto") {
            await updateDramaSettings(projectId, { settings: { ...latest.production.settings, reviewMode: "auto" } });
            invalidate(episodeId);
        }
    };
    const toggleRun = useMutation({
        mutationFn: async () => {
            if (running) return pauseDrama(projectId);
            await prepareGeneration();
            return startDrama(projectId);
        },
        onSuccess: () => {
            invalidate(episodeId);
            message.success(running ? "已暂停生成" : "已开始生成");
        },
        onError: (error) => errorMessage(error, "操作失败"),
    });
    const patchShot = useMutation({
        mutationFn: ({ shot, patch }: { shot: DramaShot; patch: DramaShotPatch }) => updateDramaShot(projectId, shot.id, patch),
        onSuccess: () => {
            invalidate(episodeId);
            message.success("镜头已保存，可更新本段提示词和视频");
        },
        onError: (error) => errorMessage(error, "保存失败"),
    });
    const insertShot = useMutation({
        mutationFn: ({ shot, position }: { shot: DramaShot; position: "before" | "after" }) => insertDramaShot(projectId, shot.id, position),
        onSuccess: ({ shot }) => {
            invalidate(episodeId);
            setParams({ shot: shot.id });
            message.success("已插入空镜头，填写动作或台词后本段提示词需重新撰写");
        },
        onError: (error) => errorMessage(error, "插入失败"),
    });
    const removeShot = useMutation({
        mutationFn: (shot: DramaShot) => deleteDramaShot(projectId, shot.id),
        onSuccess: () => {
            invalidate(episodeId);
            setParams({ shot: null });
            message.success("镜头已删除，可更新本段提示词和视频");
        },
        onError: (error) => errorMessage(error, "删除失败"),
    });
    const saveSegment = useMutation({
        mutationFn: ({ segment, override }: { segment: DramaSegment; override: string }) => updateDramaSegment(projectId, episodeId, segment.index, override),
        onSuccess: (_, { override }) => {
            invalidate(episodeId);
            message.success(override ? "提示词已保存" : "已恢复生成内容");
        },
        onError: (error) => errorMessage(error, "保存失败"),
    });
    const saveReferences = useMutation({
        mutationFn: ({ segment, patch }: { segment: DramaSegment; patch: Parameters<typeof updateDramaSegmentReferences>[3] }) => updateDramaSegmentReferences(projectId, episodeId, segment.index, patch),
        onSuccess: async () => {
            // 二级菜单支持连续添加；等服务端选择刷新后再允许下一次修改。
            await invalidate(episodeId);
            message.success("参考资产与音色已保存");
        },
        onError: (error) => errorMessage(error, "保存失败"),
    });
    const writeSegment = useMutation({
        mutationFn: (indexes: number[]) => writeDramaSegmentPrompts(projectId, episodeId, indexes),
        onSuccess: (result) => {
            invalidate(episodeId);
            message.success(`已开始撰写 ${result.queued} 段视频提示词`);
        },
        onError: (error) => errorMessage(error, "操作失败"),
    });
    const generateSegments = useMutation({
        mutationFn: async ({ segments, videoModel }: { segments: number[]; videoModel?: DramaModelChoice }) => {
            await prepareGeneration();
            return generateDramaSegments(projectId, episodeId, segments, videoModel);
        },
        onSuccess: (result, { segments }) => {
            invalidate(episodeId);
            const label = segments.length > 1 ? `${segments.length} 段` : `第 ${segments[0] + 1} 段`;
            message.success(`${label}已加入队列，共 ${result.queued} 个段视频`);
        },
        onError: (error) => errorMessage(error, "生成失败"),
    });
    const reprocessSegment = useMutation({
        mutationFn: (segmentIndex: number) => reprocessDramaSegmentVideo(projectId, episodeId, segmentIndex),
        onSuccess: (_, segmentIndex) => {
            invalidate(episodeId);
            message.success(`正在重新处理第 ${segmentIndex + 1} 段视频`);
        },
        onError: (error) => {
            invalidate(episodeId);
            errorMessage(error, "重新处理失败");
        },
    });
    const rescript = useMutation({
        mutationFn: async () => {
            await prepareGeneration();
            return rescriptDramaEpisode(projectId, episodeId);
        },
        onSuccess: () => {
            invalidate(episodeId);
            setParams({ shot: null, segment: null });
            message.success("正在重新改编本集");
        },
        // 剧本已重置但恢复制作被拒（如预算或模型不可用）时，也要刷新到真实状态。
        onError: (error) => {
            invalidate(episodeId);
            errorMessage(error, "操作失败");
        },
    });
    const retry = useMutation({
        mutationFn: () => retryFailedDrama(projectId),
        onSuccess: (result) => {
            invalidate(episodeId);
            message.success(`已重新排队 ${result.segments + result.casts} 项`);
        },
        onError: (error) => errorMessage(error, "重试失败"),
    });
    // 收件箱按组重试：设定重做参考图（不连带剧情段），剧情段失败统一重新排队。
    const [retryingGroup, setRetryingGroup] = useState("");
    const retryGroup = useMutation({
        mutationFn: async ({ items }: { key: string; items: DramaInboxItem[] }) => {
            const castIds = items.filter((item) => item.kind === "cast_failed" && item.castId).map((item) => item.castId!);
            await Promise.all(castIds.map((id) => regenerateDramaCast(projectId, id, false)));
            if (items.some((item) => item.kind === "segment_failed")) await retryFailedDrama(projectId);
            return items.length;
        },
        onMutate: ({ key }) => setRetryingGroup(key),
        onSettled: () => setRetryingGroup(""),
        onSuccess: (count) => {
            invalidate(episodeId);
            message.success(`已重新排队 ${count} 项`);
        },
        onError: (error) => errorMessage(error, "重试失败"),
    });
    // 手动模式：先看剧本、设定与段提示词，确认后再逐集或全部开始生成参考图与段视频。
    const release = useMutation({
        mutationFn: async ({ target, episodeIds }: { target: "assets" | "episodes" | "all"; episodeIds?: string[] }) => {
            await prepareGeneration();
            return releaseDramaMedia(projectId, target, episodeIds);
        },
        onSuccess: (_, { target }) => {
            invalidate(episodeId);
            message.success(target === "assets" ? "开始生成角色、道具与场景参考图" : target === "all" ? "全部集开始生成参考图与段视频" : "本集开始生成参考图与段视频");
        },
        onError: (error) => errorMessage(error, "操作失败"),
    });
    const releaseAll = () => release.mutate({ target: "all" });
    const rename = useMutation({
        mutationFn: (title: string) => renameDramaEpisode(projectId, episodeId, title),
        onSuccess: () => {
            invalidate(episodeId);
            setRenaming(false);
        },
        onError: (error) => errorMessage(error, "重命名失败"),
    });
    const busy = insertShot.isPending || removeShot.isPending || saveReferences.isPending;

    const openInbox = (item: DramaInboxItem) => {
        if (item.castId) {
            openView("cast", { cast: item.castId });
            return;
        }
        if (item.kind === "paused") {
            openView("settings");
            return;
        }
        if (item.episodeId) navigate({ pathname: `/projects/${projectId}/e/${item.episodeId}`, search: item.kind === "segment_failed" ? `?segment=${item.segmentIndex}` : "" });
    };
    const jumpToJob = (job: DramaJob) => {
        if (job.episodeId) navigate({ pathname: `/projects/${projectId}/e/${job.episodeId}`, search: "" });
    };

    if (summaryQuery.isLoading)
        return (
            <WorkspacePage>
                <WorkspaceLoadingState label="正在打开制作台" />
            </WorkspacePage>
        );
    if (summaryQuery.isError || !summary)
        return (
            <WorkspacePage>
                <WorkspaceErrorState title="作品不可用" description="作品不存在、已被删除，或当前账号没有访问权限。" actionLabel="返回作品列表" onRetry={() => navigate("/projects")} />
            </WorkspacePage>
        );

    const { production } = summary;
    const runLabel = running ? "暂停生成" : "继续生成";
    const doneEpisodes = episodes.filter((episode) => episode.stage === "done" && !episode.finalStale).length;
    const progress = episodes.length ? doneEpisodes / episodes.length : 0;
    const aspectRatio = production.settings.aspectRatio;
    const episodeEmpty: EpisodeEmpty = detail?.episode.error
        ? {
              title: "本集剧本编写失败",
              text: "失败原因见上方提示。可以直接重新改编本集，或在底部队列全部重试。",
              active: false,
              action: (
                  <Button type="primary" loading={rescript.isPending} onClick={() => rescript.mutate()}>
                      重新改编本集
                  </Button>
              ),
          }
        : production.status === "paused" || production.status === "draft"
          ? {
                title: "本集还没有分镜",
                text: "可以先编辑剧本与资产，或直接生成本集分镜。",
                active: false,
                action: (
                    <Button type="primary" icon={<Play className="size-4" />} loading={rescript.isPending} onClick={() => rescript.mutate()}>
                        生成本集分镜
                    </Button>
                ),
            }
          : detail?.episode.stage === "queued"
            ? { title: "排队等待改编", text: "同时只改编少量集，前面的集写完剧本后会自动开始本集。", active: false }
            : { title: "正在编写剧本与分镜", text: "剧本按剧情段切分，每段生成一个带对白和镜头切换的视频。", active: true };

    return (
        <WorkspacePage className="!overflow-hidden" fluid scroll={false}>
            <div className={`drama-root drama-studio ${episodeWorkspace ? "is-episode-workspace" : ""}`}>
                <header className="drama-topbar">
                    <div className="drama-topbar-project">
                        <Link to={episodeWorkspace ? `/projects/${projectId}` : "/projects"} className="drama-project-back" aria-label={episodeWorkspace ? "返回全集" : "返回作品列表"}>
                            <ArrowLeft className="size-4" />
                        </Link>
                        <div className="drama-topbar-title">
                            {episodeWorkspace && episodeRow ? (
                                <>
                                    <Dropdown trigger={["click"]} menu={{ items: episodes.map((episode) => ({ key: episode.id, label: `第 ${episode.number} 集 · ${episode.title}`, onClick: () => selectEpisode(episode.id) })) }}>
                                        <button className="drama-episode-switch" aria-label="切换分集">
                                            <h1>
                                                第 {episodeRow.number} 集 · {episodeRow.title}
                                            </h1>
                                            <ChevronDown className="size-3.5" />
                                        </button>
                                    </Dropdown>
                                    <button
                                        type="button"
                                        className="drama-title-edit"
                                        aria-label="重命名本集"
                                        onClick={() => {
                                            setRenaming(true);
                                            setParams({ tab: "script" });
                                        }}
                                    >
                                        <Pencil className="size-3.5" />
                                    </button>
                                </>
                            ) : (
                                <h1 title={summary.project.name}>{summary.project.name}</h1>
                            )}
                        </div>
                    </div>
                    {episodes.length ? (
                        <div className="drama-topbar-progress">
                            <span className="drama-meter" aria-label={`成片进度 ${Math.round(progress * 100)}%`}>
                                <span style={progressFillStyle(Math.max(progress * 100, 2))} />
                            </span>
                            <span>
                                {doneEpisodes}/{episodes.length} 集成片{production.planDone ? "" : " · 分集中"}
                            </span>
                            <span>· {formatCount(production.chapterCount)} 章原文</span>
                        </div>
                    ) : null}
                    <nav className="drama-nav" aria-label="制作台视图">
                        <button
                            type="button"
                            className="drama-nav-item"
                            aria-current={view === "production" && tab === "script" && !overview ? "page" : undefined}
                            onClick={() => {
                                if (episodeId) navigate(`/projects/${projectId}/e/${episodeId}?tab=script`);
                                else setPickingChapters(true);
                            }}
                        >
                            <ScrollText className="size-4" />
                            剧本
                        </button>
                        <button type="button" className="drama-nav-item" aria-current={view === "cast" ? "page" : undefined} onClick={() => openView("cast")}>
                            <UsersRound className="size-4" />
                            资产库{summary.castCount ? <span className="drama-nav-count">{summary.castCount}</span> : null}
                        </button>
                        <button
                            type="button"
                            className="drama-nav-item"
                            aria-current={view === "production" && (overview || tab === "board") ? "page" : undefined}
                            onClick={() => (episodeWorkspace ? setParams({ tab: null }) : navigate(`/projects/${projectId}`))}
                        >
                            <Clapperboard className="size-4" />
                            {episodeWorkspace ? "视频工作台" : "分集创作"}
                        </button>
                        {episodeWorkspace ? (
                            <>
                                <button type="button" className="drama-nav-item" aria-current={tab === "shots" ? "page" : undefined} onClick={() => setParams({ tab: "shots", segment: null, shot: null })}>
                                    分镜总览
                                </button>
                                <button type="button" className="drama-nav-item" aria-current={tab === "final" ? "page" : undefined} onClick={() => setParams({ tab: "final" })}>
                                    <Film className="size-4" />
                                    成片
                                </button>
                            </>
                        ) : null}
                    </nav>
                    {/* 窄屏只保留图标（全部生成保留集数），文字由 aria-label 与 title 提供。 */}
                    <div className="drama-topbar-actions">
                        <Dropdown
                            trigger={["click"]}
                            placement="bottomRight"
                            menu={{
                                items: [
                                    { key: "settings", icon: <Settings2 className="size-3.5" />, label: "制作设置", onClick: () => openView("settings") },
                                    { key: "inbox", icon: <Inbox className="size-3.5" />, label: `生成记录（${workItems.length}）`, onClick: () => openView("inbox") },
                                    { key: "canvas", icon: <Brush className="size-3.5" />, label: "精修画布", onClick: () => void canvas.open() },
                                    ...(episodeRow
                                        ? [
                                              {
                                                  key: "episode-canvas",
                                                  icon: <Brush className="size-3.5" />,
                                                  label: "在画布中打开本集",
                                                  disabled: !episodeRow.stats.segments || Boolean(canvas.opening),
                                                  onClick: () => void canvas.open({ kind: "episode" as const, episodeId: episodeRow.id }),
                                              },
                                          ]
                                        : []),
                                    { key: "chapters", icon: <ScrollText className="size-3.5" />, label: "原著章节", onClick: () => setPickingChapters(true) },
                                    { key: "export", icon: <FileDown className="size-3.5" />, label: "一键打包全部资产", onClick: () => setAssetDialog("export") },
                                    { key: "import", icon: <FileUp className="size-3.5" />, label: "导入资产包", onClick: () => setAssetDialog("import") },
                                    { key: "background-generation", icon: running ? <Pause className="size-3.5" /> : <Play className="size-3.5" />, label: runLabel, disabled: toggleRun.isPending, onClick: () => toggleRun.mutate() },
                                    ...(production.hasDraftForm ? [{ key: "draft", label: "编辑导入设置", onClick: () => navigate(`/projects/new?draft=${encodeURIComponent(projectId)}`) }] : []),
                                ],
                            }}
                        >
                            <Button icon={<MoreHorizontal className="size-4" />} aria-label="更多工具与设置">
                                <span className="drama-topbar-action-label">更多</span>
                            </Button>
                        </Dropdown>
                        {awaitingCount ? (
                            <Button icon={<Play className="size-4" />} loading={release.isPending && release.variables?.target === "all"} onClick={releaseAll} aria-label={`全部生成视频 · ${awaitingCount} 集`} title={`全部生成视频 · ${awaitingCount} 集`}>
                                <span className="drama-topbar-action-label">全部生成视频 · </span>
                                {awaitingCount} 集
                            </Button>
                        ) : null}
                        {!overview && view === "production" && episodeRow?.awaitingMedia ? (
                            <Button type="primary" icon={<Play className="size-4" />} loading={release.isPending && release.variables?.target === "episodes"} onClick={() => release.mutate({ target: "episodes", episodeIds: [episodeRow.id] })}>
                                生成本集视频
                            </Button>
                        ) : null}
                    </div>
                </header>

                {view === "cast" ? (
                    <CastPanel
                        projectId={projectId}
                        cast={cast}
                        ratios={{ character: production.settings.assets.characterRatio }}
                        focusId={castFocus}
                        retrying={retry.isPending}
                        assetsPending={production.settings.mediaMode === "manual" && !production.assetsReleased}
                        releasing={release.isPending && release.variables?.target === "assets"}
                        onReleaseAssets={() => release.mutate({ target: "assets" })}
                        onFocus={(id) => setParams({ cast: id })}
                        onRetry={() => retry.mutate()}
                        onChanged={() => invalidate(episodeId)}
                        onOpenCanvas={(castId) => void canvas.open({ kind: "cast", castId })}
                        canvasOpening={canvas.opening?.startsWith("cast:") ? canvas.opening.slice("cast:".length) : undefined}
                    />
                ) : view === "inbox" ? (
                    <InboxPanel
                        items={workItems}
                        castById={castById}
                        retrying={retry.isPending}
                        retryingGroup={retryingGroup}
                        releasing={release.isPending}
                        onRetryAll={() => retry.mutate()}
                        onRetryGroup={(key, items) => retryGroup.mutate({ key, items })}
                        onOpen={openInbox}
                        onOpenSettings={() => openView("settings")}
                        onReleaseAll={releaseAll}
                    />
                ) : view === "settings" ? (
                    <SettingsPanel projectId={projectId} summary={summary} cast={cast} onChanged={() => invalidate(episodeId)} />
                ) : !episodes.length ? (
                    <StudioGenesis summary={summary} starting={toggleRun.isPending} onStart={() => toggleRun.mutate()} onSource={() => setPickingChapters(true)} onAdd={() => setAdding(true)} />
                ) : overview ? (
                    <EpisodeOverview
                        summary={summary}
                        onSelect={(id) => navigate(`/projects/${projectId}/e/${id}`)}
                        onPreview={(id) => navigate(`/projects/${projectId}/e/${id}?tab=final`)}
                        onAdd={() => {
                            setPlacement(undefined);
                            setAdding(true);
                        }}
                        onInsert={(episode, position) => {
                            setPlacement({ anchorId: episode.id, anchorNumber: episode.number, position });
                            setAdding(true);
                        }}
                        onDelete={setDeleting}
                        onPickChapters={() => setPickingChapters(true)}
                        onMatch={() => setMatchScope("project")}
                    />
                ) : (
                    <div className={`drama-body is-inspector-hidden ${episodeWorkspace ? "is-episode-view" : ""} ${tab === "board" && detail?.segments.length ? "is-console" : ""} ${tab === "script" ? "is-script" : ""}`} data-mobile-pane={mobilePane}>
                        <div className="drama-mobile-tabs">
                            <SegmentedControl<"episodes" | "production">
                                block
                                size="sm"
                                ariaLabel="切换集列表与制作区"
                                value={mobilePane}
                                onChange={setMobilePane}
                                options={[
                                    { label: `剧集 · ${episodes.length}`, value: "episodes" },
                                    { label: "制作", value: "production" },
                                ]}
                            />
                        </div>
                        {!episodeWorkspace ? (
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
                                    setPlacement({ anchorId: episode.id, anchorNumber: episode.number, position });
                                    setAdding(true);
                                }}
                                onDelete={setDeleting}
                                onPickChapters={() => setPickingChapters(true)}
                            />
                        ) : null}
                        <main className="drama-main">
                            {episodeRow && !episodeWorkspace ? (
                                <div className="drama-ep-header">
                                    <div className="drama-ep-heading">
                                        <button className="drama-back-overview" onClick={() => navigate(`/projects/${projectId}`)}>
                                            <ArrowLeft className="size-3.5" />
                                            分集总览
                                        </button>
                                        <div className="drama-eyebrow">第 {episodeRow.number} 集</div>
                                        {renaming ? (
                                            <div className="drama-title-editor">
                                                <input
                                                    className="drama-title-input"
                                                    autoFocus
                                                    defaultValue={episodeRow.title}
                                                    maxLength={60}
                                                    aria-label="集标题"
                                                    disabled={rename.isPending}
                                                    onFocus={(event) => event.currentTarget.select()}
                                                    onBlur={(event) => {
                                                        const title = event.target.value.trim();
                                                        if (title && title !== episodeRow.title) rename.mutate(title);
                                                        else setRenaming(false);
                                                    }}
                                                    onKeyDown={(event) => {
                                                        if (event.key === "Enter") event.currentTarget.blur();
                                                        if (event.key === "Escape") setRenaming(false);
                                                    }}
                                                />
                                                <span className="drama-title-hint">回车保存 · Esc 取消</span>
                                            </div>
                                        ) : (
                                            <h2 title={episodeRow.title}>
                                                {episodeRow.title}
                                                <button type="button" className="drama-title-edit" aria-label="重命名本集" onClick={() => setRenaming(true)}>
                                                    <Pencil className="size-3.5" />
                                                </button>
                                            </h2>
                                        )}
                                        <p>
                                            <span>{episodeRow.shotCount} 镜</span>
                                            {episodeRow.durationMs ? <span>{formatDuration(episodeRow.durationMs)}</span> : null}
                                            <StagePips episode={episodeRow} size="md" />
                                        </p>
                                    </div>
                                    <Button type="text" icon={<Clapperboard className="size-3.5" />} onClick={() => setParams({ tab: null })}>
                                        进入视频工作台
                                    </Button>
                                </div>
                            ) : null}
                            <div className="drama-banners">
                                {detail?.episode.error ? (
                                    <div className="drama-banner is-error">
                                        <div className="drama-banner-text">
                                            <strong>本集遇到问题</strong>
                                            <span>{detail.episode.error}</span>
                                        </div>
                                        <span className="text-[var(--fs-tiny)] text-foreground/50">可在底部队列“全部重试”</span>
                                    </div>
                                ) : null}
                            </div>
                            <div className="drama-scroll thin-scrollbar">
                                {!detail ? (
                                    <WorkspaceLoadingState label="正在读取本集" rows={2} />
                                ) : tab === "board" && detail.segments.length ? (
                                    <EpisodeConsole
                                        key={detail.episode.id}
                                        detail={detail}
                                        segmentIndex={openSegmentIndex ?? detail.segments[0].index}
                                        shotId={currentShot?.id}
                                        castById={castById}
                                        aspectRatio={aspectRatio}
                                        busy={busy}
                                        writing={writeSegment.isPending}
                                        generating={generateSegments.isPending}
                                        onClose={() => openSegment(null)}
                                        onNavigate={openSegment}
                                        onPatchShot={(shot, patch) => patchShot.mutate({ shot, patch })}
                                        onInsertShot={(shot, position) => insertShot.mutate({ shot, position })}
                                        onDeleteShot={(shot) => removeShot.mutate(shot)}
                                        onSavePrompt={(segment, override) => saveSegment.mutate({ segment, override })}
                                        onSaveReferences={(segment, patch) => saveReferences.mutateAsync({ segment, patch })}
                                        onWritePrompt={(segment) => writeSegment.mutate([segment.index])}
                                        onGenerate={(segment, videoModel) => generateSegments.mutate({ segments: [segment.index], videoModel })}
                                        reprocessing={reprocessSegment.isPending}
                                        onReprocess={(segment) => reprocessSegment.mutate(segment.index)}
                                        defaultVideoModel={production.settings.models.video}
                                        videoResolution={production.settings.videoResolution}
                                        onOpenCast={(id) => openView("cast", { cast: id })}
                                        onOpenCanvas={(segment) => void canvas.open({ kind: "segment", episodeId, segmentIndex: segment.index })}
                                        canvasOpening={Boolean(canvas.opening?.startsWith("segment:"))}
                                        onMatch={() => setMatchScope("segment")}
                                    />
                                ) : tab === "board" || tab === "shots" ? (
                                    <Storyboard
                                        shots={shots}
                                        segments={detail.segments}
                                        aspectRatio={aspectRatio}
                                        castById={castById}
                                        defaultVideoModel={production.settings.models.video}
                                        videoResolution={production.settings.videoResolution}
                                        busy={busy}
                                        keyboardEnabled={openSegmentIndex === undefined && view === "production"}
                                        onOpen={openSegment}
                                        onGenerate={(segments, videoModel) => generateSegments.mutate({ segments, videoModel })}
                                        onReprocess={(index) => reprocessSegment.mutate(index)}
                                        reprocessing={reprocessSegment.isPending ? reprocessSegment.variables : undefined}
                                        onWritePrompts={(indexes) => writeSegment.mutate(indexes)}
                                        empty={episodeEmpty}
                                    />
                                ) : tab === "script" ? (
                                    <ScriptView
                                        projectId={projectId}
                                        detail={detail}
                                        storyboard={production.settings.storyboard}
                                        currentId={currentShot?.id || ""}
                                        busy={busy}
                                        onCurrent={(id) => setParams({ shot: id })}
                                        onRescript={() => rescript.mutate()}
                                        onPatchShot={(shot, patch) => patchShot.mutate({ shot, patch })}
                                        onInsertShot={(shot, position) => insertShot.mutate({ shot, position })}
                                        onDeleteShot={(shot) => removeShot.mutate(shot)}
                                        onSourceSaved={(again) => {
                                            invalidate(episodeId);
                                            if (again) rescript.mutate();
                                        }}
                                        empty={episodeEmpty}
                                    />
                                ) : (
                                    <FinalView
                                        projectId={projectId}
                                        title={summary.project.name}
                                        detail={detail}
                                        aspectRatio={aspectRatio}
                                        onOpenSegment={(index) => setParams({ tab: null, segment: String(index), shot: null })}
                                        onOpenCut={() => void canvas.open({ kind: "cut", episodeId: detail.episode.id })}
                                        cutOpening={canvas.opening === `cut:${detail.episode.id}`}
                                    />
                                )}
                            </div>
                        </main>
                        <SegmentDialog
                            detail={tab === "shots" ? detail : undefined}
                            segmentIndex={openSegmentIndex}
                            shotId={currentShot?.id}
                            castById={castById}
                            aspectRatio={aspectRatio}
                            busy={busy}
                            writing={writeSegment.isPending}
                            generating={generateSegments.isPending}
                            onClose={() => openSegment(null)}
                            onNavigate={openSegment}
                            onPatchShot={(shot, patch) => patchShot.mutate({ shot, patch })}
                            onInsertShot={(shot, position) => insertShot.mutate({ shot, position })}
                            onDeleteShot={(shot) => removeShot.mutate(shot)}
                            onSavePrompt={(segment, override) => saveSegment.mutate({ segment, override })}
                            onSaveReferences={(segment, patch) => saveReferences.mutateAsync({ segment, patch })}
                            onWritePrompt={(segment) => writeSegment.mutate([segment.index])}
                            onGenerate={(segment, videoModel) => generateSegments.mutate({ segments: [segment.index], videoModel })}
                            reprocessing={reprocessSegment.isPending}
                            onReprocess={(segment) => reprocessSegment.mutate(segment.index)}
                            defaultVideoModel={production.settings.models.video}
                            videoResolution={production.settings.videoResolution}
                            onOpenCast={(id) => openView("cast", { cast: id, segment: null, shot: null })}
                            onOpenCanvas={(segment) => void canvas.open({ kind: "segment", episodeId, segmentIndex: segment.index })}
                            canvasOpening={Boolean(canvas.opening?.startsWith("segment:"))}
                        />
                    </div>
                )}

                <QueueBar projectId={projectId} summary={summary} retrying={retry.isPending} onRetry={() => retry.mutate()} onJump={jumpToJob} />
                {matchScope ? (
                    <AssetMatchDialog
                        projectId={projectId}
                        episodes={matchScope === "project" ? episodes : episodes.filter((episode) => episode.id === episodeId)}
                        segmentIndex={matchScope === "segment" ? (openSegmentIndex ?? detail?.segments[0]?.index) : undefined}
                        cast={cast}
                        onClose={() => setMatchScope(null)}
                        onChanged={() => invalidate(undefined, { renumbered: true })}
                    />
                ) : null}
                <AddEpisodeModal
                    open={adding}
                    projectId={projectId}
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
                <EpisodeDeleteModal
                    projectId={projectId}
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
                {pickingChapters ? (
                    <ChapterPickerModal
                        open={pickingChapters}
                        projectId={projectId}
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
            </div>
        </WorkspacePage>
    );
}
