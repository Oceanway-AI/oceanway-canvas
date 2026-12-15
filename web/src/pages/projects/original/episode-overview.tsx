import { useState } from "react";
import { ChevronRight, Pencil, Play, Plus, Search, Trash2 } from "lucide-react";
import type { DramaEpisodeRow, DramaSummary } from "@/services/api/drama";
import { episodeEntryLabel } from "@/lib/drama/episode-asset-readiness";
import { MediaThumb, formatDuration } from "../drama-shared";
import { EpisodeJobs, type EpisodeJobProps } from "./episode-jobs";
import { DramaProductionControls } from "@/components/drama/production-controls";

function EpisodeTrack({ ready, total }: { ready: number; total: number }) {
    const ratio = total > 0 ? Math.max(0, Math.min(ready / total, 1)) : 0;
    return (
        <span aria-hidden="true" className="episode-track">
            <i className={ratio === 1 ? "is-ready" : undefined} style={{ transform: `scaleX(${ratio})` }} />
        </span>
    );
}

function EpisodeProgress({ episode, onAssets }: { episode: DramaEpisodeRow; onAssets: (id: string) => void }) {
    const { assetReadiness: assets, stats, shotCount } = episode;
    const remaining = assets ? Math.max(0, assets.total - assets.readyCount) : 0;
    const reason = episode.nextAction?.action === "prepare_assets" && remaining ? `还有 ${remaining} 项素材待准备` : episode.nextAction?.reason;
    return (
        <>
            <div className="episode-metrics">
                <button type="button" onClick={() => onAssets(episode.id)} aria-label={`查看第 ${episode.number} 集资产`}>
                    <span>
                        素材就绪
                        <ChevronRight size={12} aria-hidden="true" />
                    </span>
                    <strong>{assets?.total ? `${assets.readyCount}/${assets.total}` : assets ? "暂无" : "核对中"}</strong>
                    <EpisodeTrack ready={assets?.readyCount ?? 0} total={assets?.total ?? 0} />
                </button>
                <div>
                    <span>分镜</span>
                    <strong>{shotCount} 镜</strong>
                    <span className="episode-track" aria-hidden="true">
                        {shotCount > 0 && <i className="episode-shot-strip" />}
                    </span>
                </div>
                <div>
                    <span>提示词</span>
                    <strong>{stats.segments ? `${stats.promptReady}/${stats.segments}` : "—"}</strong>
                    <EpisodeTrack ready={stats.promptReady} total={stats.segments} />
                </div>
                <div>
                    <span>视频片段</span>
                    <strong>{stats.segments ? `${stats.videoReady}/${stats.segments}` : "—"}</strong>
                    <EpisodeTrack ready={stats.videoReady} total={stats.segments} />
                </div>
            </div>
            {reason && <p className="episode-next-step">{reason}</p>}
        </>
    );
}

export function EpisodeOverview({
    summary,
    feed,
    onJob,
    compact = false,
    onEnter,
    onAssets,
    onAdd,
    onRename,
    onDelete,
}: EpisodeJobProps & {
    summary: DramaSummary;
    compact?: boolean;
    onEnter: (id: string, tab?: "script" | "board" | "final") => void;
    onAssets: (id: string) => void;
    onAdd?: () => void;
    onRename?: (episode: DramaEpisodeRow) => void;
    onDelete?: (episode: DramaEpisodeRow) => void;
}) {
    const [search, setSearch] = useState("");
    const episodes = summary.episodes.filter((item) => `${item.number} ${item.title} ${item.synopsis}`.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
    return (
        <section className="episode-overview episode-source-overview" aria-label="分集制作">
            <div className="episodes-toolbar">
                <h2>共 {summary.episodes.length} 集</h2>
                {!compact && (
                    <>
                        <span className="toolbar-spacer" />
                        <label className="episode-search">
                            <Search size={15} />
                            <input aria-label="搜索分集" placeholder="搜索集名" value={search} onChange={(event) => setSearch(event.target.value)} />
                        </label>
                        <DramaProductionControls summary={summary} onOpenFinal={(id) => onEnter(id, "final")} />
                        {onAdd && (
                            <button type="button" className="btn icon-btn" aria-label="新增分集" onClick={onAdd}>
                                <Plus size={18} />
                            </button>
                        )}
                    </>
                )}
            </div>
            <div className="episode-cards">
                {episodes.map((episode) => {
                    const readiness = episode.assetReadiness;
                    const title = episode.title?.trim();
                    const heading = !title || /^第\s*0*\d+\s*集$/.test(title) ? title || `第 ${episode.number} 集` : `第 ${episode.number} 集 · ${title}`;
                    return (
                        <article className="episode-production-card" data-tone={episode.number % 3} key={episode.id} aria-label={`第 ${episode.number} 集：${episode.title}`}>
                            <div className="episode-card-body">
                                <header className="episode-card-heading">
                                    {episode.finalResourceId ? (
                                        <span className="episode-result">
                                            <MediaThumb resourceId={episode.finalResourceId} alt={episode.title} />
                                        </span>
                                    ) : (
                                        <span className="episode-slate" aria-hidden="true">
                                            <svg viewBox="0 0 32 32" fill="none" stroke="currentColor" strokeWidth="1.65" strokeLinejoin="round">
                                                <path d="M4 13h24v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z" />
                                                <path d="M14 17v6l5-3z" fill="currentColor" />
                                                <g>
                                                    <rect x="4" y="8" width="24" height="5" rx="1" fill="currentColor" />
                                                    <path d="m8 8 3 5m3-5 3 5m3-5 3 5" stroke="var(--drama-panel)" strokeWidth="3" />
                                                </g>
                                            </svg>
                                        </span>
                                    )}
                                    <h3 title={heading}>{heading}</h3>
                                    {episode.durationMs > 0 && <span className="episode-length">{formatDuration(episode.durationMs)}</span>}
                                    <button type="button" className="episode-entry" disabled={!readiness} onClick={() => onEnter(episode.id, "board")}>
                                        {episodeEntryLabel(readiness)}
                                        {readiness && <ChevronRight size={15} aria-hidden="true" />}
                                    </button>
                                </header>
                                <EpisodeProgress episode={episode} onAssets={onAssets} />
                                <EpisodeJobs episodeId={episode.id} feed={feed} onJob={onJob} />
                                {!compact && (
                                    <div className="episode-card-actions">
                                        <DramaProductionControls
                                            summary={summary}
                                            hideStatus
                                            episodeId={episode.id}
                                            onOpenFinal={(id) => onEnter(id, "final")}
                                            extraActions={[
                                                ...(onRename ? [{ key: "rename", label: "重命名", icon: <Pencil size={14} />, onClick: () => onRename(episode) }] : []),
                                                ...(onDelete ? [{ key: "delete", label: "删除分集", danger: true, icon: <Trash2 size={14} />, onClick: () => onDelete(episode) }] : []),
                                            ]}
                                            secondaryActions={
                                                <>
                                                    <button type="button" className="btn" onClick={() => onEnter(episode.id, "script")}>
                                                        查看分镜
                                                    </button>
                                                    {episode.stats.videoReady > 0 && !["edit_final", "complete"].includes(episode.nextAction?.action) && (
                                                        <button type="button" className="btn" onClick={() => onEnter(episode.id, "final")}>
                                                            <Play size={14} />
                                                            {episode.finalResourceId && !episode.finalStale ? "查看成片" : "开始剪辑"}
                                                        </button>
                                                    )}
                                                </>
                                            }
                                        />
                                    </div>
                                )}
                            </div>
                        </article>
                    );
                })}
            </div>
            {!episodes.length && <p className="empty">{search ? "没有匹配的分集" : "剧本准备完成后，分集会显示在这里。"}</p>}
        </section>
    );
}
