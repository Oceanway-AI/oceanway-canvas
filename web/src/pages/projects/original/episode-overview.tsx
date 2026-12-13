import { useState } from "react";
import { Film, ImagePlus, Pencil, Play, Plus, Search, Trash2 } from "lucide-react";
import type { DramaEpisodeRow, DramaSummary } from "@/services/api/drama";
import { MediaThumb, formatDuration } from "../drama-shared";
import { DramaProductionControls } from "@/components/drama/production-controls";

// episode-overview.tsx in oceanway-drama 4bb1645: original toolbar, cover, card,
// progress and actions. Resource IDs and readiness come from the OAC summary.
export function EpisodeOverview({
    summary,
    onEnter,
    onAssets,
    onAdd,
    onRename,
    onDelete,
}: {
    summary: DramaSummary;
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
                <span className="toolbar-spacer" />
                <label className="episode-search">
                    <Search size={15} />
                    <input aria-label="搜索分集" placeholder="搜索集名" value={search} onChange={(event) => setSearch(event.target.value)} />
                </label>
                <DramaProductionControls summary={summary} hideStatus onOpenFinal={(id) => onEnter(id, "final")} />
                {onAdd && (
                    <button type="button" className="btn icon-btn" aria-label="新增分集" onClick={onAdd}>
                        <Plus size={18} />
                    </button>
                )}
            </div>
            <div className="episode-cards">
                {episodes.map((episode) => {
                    const readiness = episode.assetReadiness;
                    const progress = episode.stats.segments ? Math.round((episode.stats.videoReady / episode.stats.segments) * 100) : 0;
                    return (
                        <article className="episode-production-card" key={episode.id} aria-label={`第 ${episode.number} 集：${episode.title}`}>
                            <div className="episode-order">
                                <strong>{episode.number}</strong>
                            </div>
                            <button type="button" className="episode-cover" aria-label={`查看第 ${episode.number} 集分镜`} onClick={() => onEnter(episode.id, "script")}>
                                {episode.finalResourceId ? (
                                    <MediaThumb resourceId={episode.finalResourceId} alt={episode.title} />
                                ) : episode.shotCount ? (
                                    <div className="episode-script-cover" aria-hidden="true">
                                        <i />
                                        <i />
                                        <i />
                                        <i />
                                    </div>
                                ) : (
                                    <Film size={28} />
                                )}
                                {episode.durationMs > 0 && <span>{formatDuration(episode.durationMs)}</span>}
                            </button>
                            <div className="episode-info">
                                <h3>
                                    <span className="episode-title-text" title={episode.title}>
                                        {episode.title || `第 ${episode.number} 集`}
                                    </span>
                                    {onRename && (
                                        <button type="button" className="link-button episode-rename" aria-label={`编辑第 ${episode.number} 集名称`} onClick={() => onRename(episode)}>
                                            <Pencil size={14} />
                                        </button>
                                    )}
                                </h3>
                                <div className="episode-asset-counts">
                                    <button type="button" onClick={() => onAssets(episode.id)} aria-label={`查看第 ${episode.number} 集资产`}>
                                        <ImagePlus size={12} />
                                        {readiness ? `${readiness.readyCount}/${readiness.total} 资产就绪` : "资产状态待确认"}
                                    </button>
                                    <span>
                                        <Film size={12} />
                                        {episode.shotCount} 镜头 · {episode.stats.segments} 片段
                                    </span>
                                </div>
                                {episode.stats.videoReady > 0 && (
                                    <div className="episode-progress" role="progressbar" aria-label={`第 ${episode.number} 集视频生成完成度`} aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}>
                                        <div>
                                            <i style={{ width: `${progress}%` }} />
                                        </div>
                                        <span>{progress}%</span>
                                    </div>
                                )}
                                <p className="episode-ready-status" title={episode.nextAction?.reason}>
                                    {episode.nextAction?.reason || "正在读取制作状态"}
                                </p>
                                <div className="episode-card-actions">
                                    <DramaProductionControls
                                        summary={summary}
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
                                                {episode.stats.videoReady > 0 && (
                                                    <button type="button" className="btn" onClick={() => onEnter(episode.id, "final")}>
                                                        <Play size={14} />
                                                        成片
                                                    </button>
                                                )}
                                            </>
                                        }
                                    />
                                </div>
                            </div>
                        </article>
                    );
                })}
            </div>
            {!episodes.length && <p className="empty">{search ? "没有匹配的分集" : "剧本准备完成后，分集会显示在这里。"}</p>}
        </section>
    );
}
