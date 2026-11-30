import { useMemo, useState } from "react";
import { Button, Dropdown, Input } from "antd";
import { ArrowUpRight, Check, Clapperboard, Clock3, MoreHorizontal, Plus, Search, WandSparkles } from "lucide-react";
import type { DramaEpisodeRow, DramaSummary } from "@/services/api/drama";
import { formatDuration, MediaThumb, STAGE_LABEL } from "../drama-shared";
import { progressFillStyle } from "@/lib/progress-fill";

type Filter = "all" | "ready" | "done" | "attention";
export function EpisodeOverview({
    summary,
    onSelect,
    onAdd,
    onDelete,
    onInsert,
    onPickChapters,
    onMatch,
}: {
    summary: DramaSummary;
    onSelect: (id: string) => void;
    onAdd: () => void;
    onDelete: (episode: DramaEpisodeRow) => void;
    onInsert: (episode: DramaEpisodeRow, position: "before" | "after") => void;
    onPickChapters: () => void;
    onMatch: () => void;
}) {
    const [search, setSearch] = useState("");
    const [filter, setFilter] = useState<Filter>("all");
    const ready = (episode: DramaEpisodeRow) => episode.stats.segments > 0 && episode.stats.promptReady === episode.stats.segments;
    const done = (episode: DramaEpisodeRow) => episode.stage === "done" && !episode.finalStale;
    const attention = (episode: DramaEpisodeRow) => Boolean(episode.error || episode.stats.failed || episode.finalStale);
    const episodes = useMemo(
        () =>
            summary.episodes.filter(
                (episode) =>
                    (!search.trim() || `${episode.number} ${episode.title} ${episode.synopsis}`.toLowerCase().includes(search.trim().toLowerCase())) &&
                    (filter === "all" || (filter === "ready" ? ready(episode) : filter === "done" ? done(episode) : attention(episode))),
            ),
        [summary.episodes, search, filter],
    );
    const filters: Array<[Filter, string, number]> = [
        ["all", "全部剧集", summary.episodes.length],
        ["ready", "分镜已就绪", summary.episodes.filter(ready).length],
        ["done", "已成片", summary.episodes.filter(done).length],
        ["attention", "需处理", summary.episodes.filter(attention).length],
    ];
    return (
        <main className="drama-overview thin-scrollbar">
            <header className="drama-overview-heading">
                <div>
                    <h2>共 {summary.episodes.length} 集</h2>
                </div>
                <div className="drama-overview-actions">
                    <Input aria-label="搜索剧集" prefix={<Search className="size-4" />} placeholder="搜索集名、剧情…" allowClear value={search} onChange={(event) => setSearch(event.target.value)} />
                    <Button icon={<WandSparkles className="size-4" />} disabled={!summary.episodes.some((episode) => episode.stats.promptReady > 0)} onClick={onMatch}>
                        匹配资产引用
                    </Button>
                    <Button icon={<Plus className="size-4" />} onClick={onAdd}>
                        添加剧集
                    </Button>
                </div>
            </header>
            <div className="drama-overview-toolbar">
                <nav aria-label="筛选剧集">
                    {filters.map(([value, label, count]) => (
                        <button key={value} aria-pressed={filter === value} onClick={() => setFilter(value)}>
                            {label}
                            <span>{count}</span>
                        </button>
                    ))}
                </nav>
                <button className="drama-overview-chapters" onClick={onPickChapters}>
                    {summary.production.reservedChapterCount > 0 ? `还有 ${summary.production.reservedChapterCount} 章可加入` : `原著 ${summary.production.chapterCount} 章`} <ArrowUpRight className="size-3" />
                </button>
            </div>
            <div className="drama-episode-cards">
                {episodes.map((episode) => (
                    <article className="drama-episode-card" key={episode.id}>
                        <button className="drama-episode-poster" onClick={() => onSelect(episode.id)} aria-label={`进入第 ${episode.number} 集 ${episode.title}`}>
                            {episode.finalResourceId ? (
                                <MediaThumb resourceId={episode.finalResourceId} alt={episode.title} />
                            ) : (
                                <>
                                    <Clapperboard aria-hidden />
                                    <span>{String(episode.number).padStart(2, "0")}</span>
                                    <small>{ready(episode) ? "分镜已就绪" : STAGE_LABEL[episode.stage]}</small>
                                </>
                            )}
                        </button>
                        <div className="drama-episode-card-info">
                            <div className="drama-episode-card-heading">
                                <span className="drama-eyebrow">EP {String(episode.number).padStart(2, "0")}</span>
                                <span className={`drama-episode-state ${attention(episode) ? "is-error" : done(episode) ? "is-done" : ""}`}>
                                    {attention(episode) ? "需要处理" : done(episode) ? "成片已完成" : episode.awaitingMedia ? "待生成视频" : STAGE_LABEL[episode.stage]}
                                </span>
                            </div>
                            <h3 title={episode.title}>{episode.title}</h3>
                            <p title={episode.synopsis}>{episode.synopsis || "剧集内容准备中，完成后会自动更新。"}</p>
                            <div className="drama-episode-meta">
                                <span>
                                    <Clapperboard className="size-3.5" />
                                    {episode.shotCount} 镜头 / {episode.stats.segments} 片段
                                </span>
                                <span>
                                    <Clock3 className="size-3.5" />
                                    {formatDuration(episode.durationMs)}
                                </span>
                            </div>
                            <div className="drama-episode-progress">
                                <span>
                                    <i style={progressFillStyle(episode.stats.segments ? (episode.stats.videoReady / episode.stats.segments) * 100 : 0)} />
                                </span>
                                <small>
                                    {episode.stats.videoReady}/{episode.stats.segments} 视频
                                </small>
                            </div>
                            <footer>
                                <span>
                                    {ready(episode) ? (
                                        <>
                                            <Check className="size-3.5" />
                                            提示词已就绪
                                        </>
                                    ) : (
                                        `提示词 ${episode.stats.promptReady}/${episode.stats.segments}`
                                    )}
                                </span>
                                <Button onClick={() => onSelect(episode.id)}>
                                    进入创作 <ArrowUpRight className="size-3.5" />
                                </Button>
                            </footer>
                            {episode.error ? (
                                <div className="drama-episode-error" role="alert">
                                    {episode.error}
                                </div>
                            ) : null}
                        </div>
                        <Dropdown
                            trigger={["click"]}
                            menu={{
                                items: [
                                    { key: "before", label: "在本集之前插入", onClick: () => onInsert(episode, "before") },
                                    { key: "after", label: "在本集之后插入", onClick: () => onInsert(episode, "after") },
                                    { key: "delete", label: "删除本集", danger: true, onClick: () => onDelete(episode) },
                                ],
                            }}
                        >
                            <button className="drama-episode-more" aria-label={`第 ${episode.number} 集更多操作`}>
                                <MoreHorizontal className="size-4" />
                            </button>
                        </Dropdown>
                    </article>
                ))}
            </div>
            {!episodes.length ? (
                <div className="drama-overview-empty">
                    <Search className="size-6" />
                    <p>没有符合条件的剧集</p>
                    <Button
                        onClick={() => {
                            setFilter("all");
                            setSearch("");
                        }}
                    >
                        查看全部剧集
                    </Button>
                </div>
            ) : null}
        </main>
    );
}
