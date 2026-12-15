import { memo, useMemo, useState, type ReactNode } from "react";
import { Dropdown } from "antd";
import { useQuery } from "@tanstack/react-query";
import { Box, ChevronDown, ChevronLeft, ChevronRight, Clapperboard, Film, FolderOpen, Image as ImageIcon, LayoutGrid, LoaderCircle, LocateFixed, MapPin, MoreHorizontal, Scissors, Send, UserRound } from "lucide-react";

import { CachedResourceImage } from "@/components/cached-resource-image";
import { DramaProductionControls } from "@/components/drama/production-controls";
import { dramaEpisodeCastIds } from "@/lib/canvas/drama-canvas-organization";
import { compareDramaLooks } from "@/lib/drama/segment-looks";
import type { DramaCanvasPresence } from "@/lib/canvas/drama-canvas-projection";
import { DRAMA_CAST_KIND_LABEL, dramaCastDisplayName } from "@/lib/drama/drama-format";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { getDramaEpisode, type DramaCast, type DramaEpisodeDetail, type DramaEpisodeRow, type DramaSegment, type DramaSummary } from "@/services/api/drama";

// 整剧目录与制作动作。节点编辑直接保存到相同业务对象。

type CanvasDramaSidebarProps = {
    workspaceHeader?: boolean;
    summary: DramaSummary;
    cast: DramaCast[] | undefined;
    details: DramaEpisodeDetail[];
    onOrganize: () => void;
    presence: DramaCanvasPresence;
    busyKey: string | null;
    onProjectCast: (castId: string) => void;
    onProjectSegment: (episodeId: string, segmentIndex: number) => void;
    onProjectEpisode: (episodeId: string) => void;
    onProjectFinal: (episodeId: string) => void;
    onOpenCut: (episodeId: string) => void;
    onOpenAssets?: () => void;
    onOpenProject: (path?: string) => Promise<void>;
    openingProject?: boolean;
    beforeAction?: () => Promise<void>;
};

const directory = [
    { kind: "character", label: "角色", icon: UserRound },
    { kind: "scene", label: "场景", icon: MapPin },
    { kind: "prop", label: "道具", icon: Box },
    { kind: "episodes", label: "分集内容", icon: Film },
] as const;

const CAST_ORDER: Record<DramaCast["kind"], number> = { character: 0, scene: 1, prop: 2 };

export const CanvasDramaSidebar = memo(function CanvasDramaSidebar({
    summary,
    cast,
    details,
    onOrganize,
    presence,
    busyKey,
    onProjectCast,
    onProjectSegment,
    onProjectEpisode,
    onProjectFinal,
    onOpenCut,
    onOpenAssets,
    onOpenProject,
    openingProject = false,
    beforeAction,
    workspaceHeader = false,
}: CanvasDramaSidebarProps) {
    const [collapsed, setCollapsed] = useState(false);
    const [expandedId, setExpandedId] = useState<string | null>(null);
    const [episodeId, setEpisodeId] = useState("");
    const [category, setCategory] = useState<DramaCast["kind"] | "episodes" | null>(null);
    const dramaId = summary.project.id;
    const orderedCast = useMemo(() => {
        const items = cast || [];
        const byId = new Map(items.map((item) => [item.id, item]));
        return [...items].sort((a, b) => CAST_ORDER[a.kind] - CAST_ORDER[b.kind] || compareDramaLooks(a, b, byId));
    }, [cast]);
    const detail = details.find((item) => item.episode.id === episodeId);
    const scopeIds = useMemo(() => (detail ? dramaEpisodeCastIds(detail, cast || []) : undefined), [detail, cast]);
    const scopedCast = episodeId ? orderedCast.filter((item) => scopeIds?.has(item.id)) : orderedCast;
    const visibleCast = scopedCast.filter((item) => item.kind === category);
    const { production } = summary;
    const productionEpisodeId = episodeId || (category === "episodes" ? expandedId : null) || undefined;

    if (collapsed) {
        return (
            <aside className="canvas-project-sidebar is-collapsed relative z-[var(--z-panel)] hidden w-11 shrink-0 flex-col items-center border-r border-border bg-background/94 py-2 backdrop-blur-xl lg:flex" aria-label="短剧侧栏">
                <button type="button" className="grid size-7 place-items-center rounded-md text-foreground/55 hover:bg-surface-hover" title="展开短剧侧栏" aria-label="展开短剧侧栏" onClick={() => setCollapsed(false)}>
                    <ChevronRight className="size-4" />
                </button>
                {!workspaceHeader && (
                    <button
                        type="button"
                        onClick={() => void onOpenProject()}
                        disabled={openingProject}
                        aria-busy={openingProject}
                        className="canvas-project-sidebar-back-link mt-2 grid size-7 place-items-center rounded-md text-foreground/55 hover:bg-surface-hover disabled:opacity-50"
                        title="返回制作"
                        aria-label="返回制作"
                    >
                        <Clapperboard className="size-4" />
                    </button>
                )}
            </aside>
        );
    }

    return (
        <aside className="canvas-project-sidebar canvas-drama-sidebar relative z-[var(--z-panel)] hidden w-[var(--canvas-sidebar-width)] shrink-0 flex-col border-r border-border bg-background/94 backdrop-blur-xl lg:flex" aria-label="短剧侧栏">
            <header className="canvas-project-sidebar-header flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border px-2">
                <button
                    type="button"
                    onClick={() => void onOpenProject()}
                    disabled={openingProject}
                    aria-busy={openingProject}
                    className="flex min-w-0 items-center gap-2 rounded-md px-1 py-1 text-left text-xs font-semibold disabled:opacity-50"
                    title={`返回制作：${summary.project.name}`}
                >
                    <Clapperboard className="size-3.5 shrink-0" />
                    <span className="min-w-0">
                        <span className="block truncate">{openingProject ? "正在返回制作…" : "返回制作"}</span>
                        <span className="block truncate text-[var(--fs-micro)] font-normal text-foreground/42">{summary.project.name}</span>
                    </span>
                </button>
                <Dropdown
                    trigger={["click"]}
                    menu={{
                        items: [
                            { key: "organize", icon: <LayoutGrid size={15} />, label: "按制作步骤整理", disabled: Boolean(busyKey), onClick: onOrganize },
                            ...(onOpenAssets ? [{ key: "assets", icon: <FolderOpen size={15} />, label: "项目参考素材", onClick: onOpenAssets }] : []),
                        ],
                    }}
                >
                    <button type="button" className="ml-auto grid size-7 shrink-0 place-items-center rounded-md text-foreground/55 hover:bg-surface-hover" title="画布操作" aria-label="画布操作">
                        <MoreHorizontal size={16} />
                    </button>
                </Dropdown>
                <button type="button" className="grid size-7 shrink-0 place-items-center rounded-md text-foreground/55 hover:bg-surface-hover" title="收起短剧侧栏" aria-label="收起短剧侧栏" onClick={() => setCollapsed(true)}>
                    <ChevronLeft className="size-4" />
                </button>
            </header>
            <nav aria-label="画布目录" className="flex items-center justify-between gap-2 border-b border-border/70 px-2 py-2 text-xs">
                {category ? (
                    <button type="button" className="flex min-w-0 items-center gap-1 rounded px-1 py-1 hover:bg-surface-hover" aria-label="返回画布目录" onClick={() => setCategory(null)}>
                        <ChevronLeft size={14} />
                        {category === "episodes" ? "分集内容" : DRAMA_CAST_KIND_LABEL[category]}
                    </button>
                ) : (
                    <span className="px-1 font-medium">画布目录</span>
                )}
                <select
                    aria-label="内容范围"
                    className="max-w-[55%] truncate rounded-md border border-border bg-background px-1.5 py-1 text-foreground/75 focus-visible:outline-2"
                    value={episodeId}
                    onChange={(event) => {
                        setEpisodeId(event.target.value);
                        setExpandedId(event.target.value || null);
                    }}
                >
                    <option value="">全剧</option>
                    {summary.episodes.map((episode) => (
                        <option key={episode.id} value={episode.id}>
                            第 {episode.number} 集
                        </option>
                    ))}
                </select>
            </nav>
            <div className="canvas-project-sidebar-chapter-scroll thin-scrollbar min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-contain py-2" data-canvas-wheel-scroll>
                {!category && (
                    <div className="grid gap-1 px-2" aria-label="内容分类">
                        {directory.map(({ kind, label, icon: Icon }) => {
                            const count = kind === "episodes" ? (episodeId ? 1 : summary.episodes.length) : scopedCast.filter((item) => item.kind === kind && !item.parentId).length;
                            return (
                                <button key={kind} type="button" className="canvas-project-sidebar-chapter-row flex h-10 items-center gap-3 px-2 text-left text-xs" onClick={() => setCategory(kind)}>
                                    <Icon size={15} className="text-foreground/55" />
                                    <span className="flex-1">{label}</span>
                                    <span className="tabular-nums text-foreground/45">{kind !== "episodes" && (!cast || (episodeId && !detail)) ? "…" : count}</span>
                                    <ChevronRight size={13} className="text-foreground/40" />
                                </button>
                            );
                        })}
                    </div>
                )}
                {category && category !== "episodes" && (
                    <section aria-label={DRAMA_CAST_KIND_LABEL[category]}>
                        <div className="grid grid-cols-[minmax(0,1fr)] gap-0.5 px-2">
                            {cast === undefined || (episodeId && !detail) ? <SidebarNote>正在读取本范围内容…</SidebarNote> : null}
                            {cast && (!episodeId || detail) && !visibleCast.length ? <SidebarNote>当前范围还没有{DRAMA_CAST_KIND_LABEL[category]}</SidebarNote> : null}
                            {visibleCast.map((item) => {
                                const placed = presence.cast.has(item.id);
                                const busy = busyKey === `cast:${item.id}`;
                                return (
                                    <button
                                        key={item.id}
                                        type="button"
                                        className={`canvas-project-sidebar-chapter-row group flex h-11 items-center gap-2 px-1 text-left text-xs ${item.parentId ? "ml-4 border-l border-border pl-2" : ""}`}
                                        disabled={Boolean(busyKey)}
                                        onClick={() => onProjectCast(item.id)}
                                        title={`在画布上定位「${dramaCastDisplayName(item)}」`}
                                    >
                                        <span className="grid size-8 shrink-0 place-items-center overflow-hidden rounded-[var(--r-sm)] bg-foreground/[.05] text-foreground/30">
                                            {item.imageResourceId ? (
                                                <CachedResourceImage storageKey={`resource:${item.imageResourceId}`} variant="thumbnail" alt="" className="size-full object-cover" draggable={false} fallback={<ImageIcon className="size-3.5" />} />
                                            ) : (
                                                <ImageIcon className="size-3.5" />
                                            )}
                                        </span>
                                        <span className="min-w-0 flex-1">
                                            <span className="block truncate text-foreground/78">{item.parentId ? item.lookName || item.name : item.name}</span>
                                            {item.parentId && <span className="sr-only">{item.name}的造型</span>}
                                        </span>
                                        <RowState placed={placed} stale={Boolean(presence.cast.get(item.id))} busy={busy} />
                                    </button>
                                );
                            })}
                        </div>
                    </section>
                )}

                {category === "episodes" && (
                    <section aria-label="分集内容">
                        <div className="grid grid-cols-[minmax(0,1fr)] gap-0.5 px-2">
                            {!summary.episodes.length ? <SidebarNote>分集规划完成后会出现在这里</SidebarNote> : null}
                            {summary.episodes
                                .filter((episode) => !episodeId || episode.id === episodeId)
                                .map((episode) => (
                                    <EpisodeItem
                                        key={episode.id}
                                        dramaId={dramaId}
                                        episode={episode}
                                        expanded={expandedId === episode.id}
                                        onToggle={() => setExpandedId((current) => (current === episode.id ? null : episode.id))}
                                        presence={presence}
                                        busyKey={busyKey}
                                        running={production.status === "running"}
                                        onProjectSegment={onProjectSegment}
                                        onProjectEpisode={onProjectEpisode}
                                        onProjectFinal={onProjectFinal}
                                        onOpenCut={onOpenCut}
                                    />
                                ))}
                        </div>
                    </section>
                )}
            </div>

            <footer className="canvas-project-sidebar-assets shrink-0 border-t border-border/70 p-2">
                <DramaProductionControls summary={summary} episodeId={productionEpisodeId} onOpenFinal={onOpenCut} onNavigate={onOpenProject} beforeAction={beforeAction} hideStatus />
            </footer>
        </aside>
    );
});

function EpisodeItem({
    dramaId,
    episode,
    expanded,
    onToggle,
    presence,
    busyKey,
    running,
    onProjectSegment,
    onProjectEpisode,
    onProjectFinal,
    onOpenCut,
}: {
    dramaId: string;
    episode: DramaEpisodeRow;
    expanded: boolean;
    onToggle: () => void;
    presence: DramaCanvasPresence;
    busyKey: string | null;
    running: boolean;
    onProjectSegment: (episodeId: string, segmentIndex: number) => void;
    onProjectEpisode: (episodeId: string) => void;
    onProjectFinal: (episodeId: string) => void;
    onOpenCut: (episodeId: string) => void;
}) {
    const detailQuery = useQuery({
        queryKey: dramaKeys.episode(dramaId, episode.id),
        queryFn: ({ signal }) => getDramaEpisode(dramaId, episode.id, signal),
        enabled: expanded,
        staleTime: 15_000,
        refetchInterval: expanded && running ? 15_000 : false,
    });
    const segments = useMemo(() => [...(detailQuery.data?.segments || [])].sort((left, right) => left.index - right.index), [detailQuery.data?.segments]);
    const panelId = `canvas-drama-episode-${episode.id}`;
    const finalPlaced = presence.final.has(episode.id);
    const busy = Boolean(busyKey);
    const status = episodeSummary(episode);
    return (
        <div>
            <button type="button" className="canvas-project-sidebar-chapter-row flex h-11 w-full items-center gap-2 px-1 text-left text-xs" aria-expanded={expanded} aria-controls={panelId} onClick={onToggle}>
                <ChevronDown className={`size-3.5 shrink-0 text-foreground/35 transition-transform motion-reduce:transition-none ${expanded ? "" : "-rotate-90"}`} />
                <span className="min-w-0 flex-1">
                    <span className="block truncate text-foreground/78">
                        <span className="tabular-nums text-foreground/45">第 {episode.number} 集</span> {episode.title}
                    </span>
                    <span className={`block truncate text-[var(--fs-micro)] ${status.error ? "" : "text-foreground/38"}`} style={status.error ? { color: "var(--status-error)" } : undefined}>
                        {status.text}
                    </span>
                </span>
                {presence.final.get(episode.id) ? <StaleDot /> : null}
            </button>
            {expanded ? (
                <div id={panelId} className="min-w-0 pb-2 pl-5">
                    <div className="mb-1 grid grid-cols-3 gap-1">
                        <SidebarAction
                            icon={<LayoutGrid className="size-3" />}
                            label="定位本集"
                            busy={busyKey === `episode:${episode.id}`}
                            disabled={busy || !episode.stats.segments}
                            title="定位本集的剧情段与镜头"
                            onClick={() => onProjectEpisode(episode.id)}
                        />
                        <SidebarAction
                            icon={finalPlaced ? <LocateFixed className="size-3" /> : <Film className="size-3" />}
                            label={finalPlaced ? "定位成片" : "成片"}
                            busy={busyKey === `final:${episode.id}`}
                            disabled={busy || (!finalPlaced && !episode.finalResourceId)}
                            title={episode.finalResourceId || finalPlaced ? "查看本集成片" : "这一集还没有成片"}
                            onClick={() => onProjectFinal(episode.id)}
                        />
                        <SidebarAction
                            icon={<Scissors className="size-3" />}
                            label="剪辑"
                            busy={busyKey === `cut:${episode.id}`}
                            disabled={busy || !episode.stats.videoReady}
                            title={episode.stats.videoReady ? "把各剧情段视频按顺序载入画布时间线精剪" : "还没有可剪辑的剧情段视频"}
                            onClick={() => onOpenCut(episode.id)}
                        />
                    </div>
                    {detailQuery.isLoading ? <SidebarNote>正在读取剧情段…</SidebarNote> : null}
                    {detailQuery.isError && !detailQuery.data ? <SidebarNote tone="error">剧情段读取失败，请稍后重试</SidebarNote> : null}
                    {detailQuery.data && !segments.length ? <SidebarNote>剧本和分镜完成后会出现剧情段</SidebarNote> : null}
                    <div className="grid grid-cols-[minmax(0,1fr)] gap-0.5">
                        {segments.map((segment) => {
                            const placed = presence.segment.has(segment.id);
                            return (
                                <button
                                    key={segment.id}
                                    type="button"
                                    className="canvas-project-sidebar-chapter-row group flex h-9 items-center gap-2 px-1 text-left text-xs"
                                    disabled={busy}
                                    onClick={() => onProjectSegment(episode.id, segment.index)}
                                    title="在画布上定位这个剧情段"
                                >
                                    <SegmentStatusDot segment={segment} />
                                    <span className="min-w-0 flex-1 truncate text-foreground/72">
                                        <span className="tabular-nums text-foreground/42">{segment.index + 1}</span> {segment.title}
                                    </span>
                                    <RowState placed={placed} stale={Boolean(presence.segment.get(segment.id))} busy={busyKey === `segment:${episode.id}:${segment.index}`} />
                                </button>
                            );
                        })}
                    </div>
                </div>
            ) : null}
        </div>
    );
}

function episodeSummary(episode: DramaEpisodeRow) {
    return { text: episode.nextAction?.reason || "正在读取状态", error: episode.nextAction?.action === "blocked" || episode.nextAction?.action === "retry_failed" };
}

const SEGMENT_STATUS_TONE: Partial<Record<DramaSegment["videoStatus"], { color: string; label: string }>> = {
    ready: { color: "var(--status-success)", label: "视频已生成" },
    stale: { color: "var(--status-warning)", label: "视频需要重新生成" },
    running: { color: "var(--status-loading)", label: "视频生成中" },
    queued: { color: "var(--status-loading)", label: "视频排队中" },
    failed: { color: "var(--status-error)", label: "视频生成失败" },
};

function SegmentStatusDot({ segment }: { segment: DramaSegment }) {
    const tone = SEGMENT_STATUS_TONE[segment.videoStatus];
    const label = (segment.videoJob?.preparingTail && segment.videoJob.taskStage) || tone?.label || "视频未生成";
    return <span className="size-1.5 shrink-0 rounded-full" style={{ background: tone?.color || "color-mix(in srgb, var(--foreground) 18%, transparent)" }} role="img" aria-label={label} title={label} />;
}

function RowState({ placed, stale, busy }: { placed: boolean; stale: boolean; busy: boolean }) {
    if (busy) return <LoaderCircle className="size-3.5 shrink-0 animate-spin text-foreground/45 motion-reduce:animate-none" aria-label="正在定位" />;
    return (
        <span className="flex shrink-0 items-center gap-1">
            {stale ? <StaleDot /> : null}
            {placed ? (
                <LocateFixed className="size-3.5 text-foreground/32 group-hover:text-[var(--workspace-accent)]" aria-label="已在画布上" />
            ) : (
                <Send className="size-3.5 text-foreground/25 group-hover:text-[var(--workspace-accent)]" aria-label="定位到画布" />
            )}
        </span>
    );
}

function StaleDot() {
    return <span className="size-1.5 shrink-0 rounded-full" style={{ background: "var(--status-warning)" }} role="img" aria-label="短剧侧有更新的版本" title="短剧侧有更新的版本，在画布节点上可同步" />;
}

function SidebarAction({ icon, label, title, busy, disabled, onClick }: { icon: ReactNode; label: string; title: string; busy: boolean; disabled: boolean; onClick: () => void }) {
    return (
        <button type="button" className="canvas-drama-sidebar-action inline-flex h-7 min-w-0 items-center justify-center gap-1 rounded-md border px-1.5 text-[var(--fs-micro)] font-medium" disabled={disabled} title={title} onClick={onClick}>
            <span className="grid shrink-0 place-items-center">{busy ? <LoaderCircle className="size-3 animate-spin motion-reduce:animate-none" /> : icon}</span>
            <span className="min-w-0 truncate">{label}</span>
        </button>
    );
}

function SidebarNote({ children, tone }: { children: ReactNode; tone?: "error" }) {
    return (
        <p className="px-1 py-2 text-[var(--fs-micro)] leading-5 text-foreground/40" style={tone === "error" ? { color: "var(--status-error)" } : undefined}>
            {children}
        </p>
    );
}
