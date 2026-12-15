import { dramaIsWorking } from "@/lib/drama/use-drama-cast";
import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { DramaLiveContent, useDramaLiveJobs } from "@/components/drama/live-content";
import { jobStatus, waitingJobLabel } from "@/lib/drama/job-status";
import "@/components/drama/oceanway-loader.css";
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router";
import { Button } from "antd";
import { AlertCircle, Clock3, BookOpen, ChevronLeft, ChevronRight, FileText, ImagePlus, PanelRightClose, PanelRightOpen, Pencil, Play } from "lucide-react";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { WorkspaceErrorState } from "@/components/layout/workspace-state";
import { getDramaChapter, getDramaEpisode, listDramaChapters, type DramaChapterRef, type DramaJob, type DramaEpisodeDetail, type DramaShot, type DramaSummary } from "@/services/api/drama";
import { SourceEditModal } from "./episode-source";
import { episodeConsoleReadiness, episodeEntryLabel } from "@/lib/drama/episode-asset-readiness";
import { sourceFormatOf } from "../drama-shared";
import { useDramaLocalTransition } from "./edit-guard";
import "./project-script.css";

export function ProjectScript({ summary, chapterId, onEpisode, onChanged }: { summary: DramaSummary; chapterId: string; onChapter: (id: string) => void; onEpisode: (id: string) => void; onChanged: () => void }) {
    const projectId = summary.project.id;
    const [params, setParams] = useSearchParams();
    const transition = useDramaLocalTransition();
    const episodeId = chapterId ? "" : params.get("scriptEpisode") || "";
    const episode = summary.episodes.find((item) => item.id === episodeId);
    const sourceOpen = params.get("source") === "compare";
    const toggleSource = () =>
        setParams(
            (previous) => {
                const next = new URLSearchParams(previous);
                if (sourceOpen) next.delete("source");
                else next.set("source", "compare");
                return next;
            },
            { replace: true },
        );
    const [editing, setEditing] = useState<{ chapter: DramaChapterRef; episodeId: string; revision?: number; format: string }>();
    const outline = useQuery({ queryKey: dramaKeys.chapters(projectId), queryFn: ({ signal }) => listDramaChapters(projectId, signal) });
    const chapter = outline.data?.chapters.find((item) => item.id === chapterId);
    const current = useQuery({ queryKey: dramaKeys.resource(projectId, "chapter", chapterId), queryFn: ({ signal }) => getDramaChapter(projectId, chapterId, signal), enabled: Boolean(chapter), staleTime: 300_000 });
    const episodeQuery = useQuery({
        queryKey: dramaKeys.episode(projectId, episodeId),
        queryFn: ({ signal }) => getDramaEpisode(projectId, episodeId, signal),
        enabled: Boolean(episode),
        refetchInterval: dramaIsWorking(summary) && episode?.nextAction?.action === "wait" ? 3_000 : 20_000,
    });
    const selectedIndex = summary.episodes.findIndex((item) => item.id === episodeId);
    const detail = episodeQuery.data?.episode.id === episodeId ? episodeQuery.data : undefined;
    const jobs = useDramaLiveJobs(projectId);
    const preparation = jobs.find((job) => job.kind === "bible" || job.kind === "plan");
    const extracting = (job: DramaJob) => job.kind === "cast_extract" && !job.castId;
    const summaryJob = preparation ?? jobs.find((job) => extracting(job) && job.status === "running");
    const episodeJob = jobs.find((job) => job.episodeId === episodeId && (job.kind === "script" || extracting(job))) ?? detail?.scriptJob ?? preparation;
    const readiness = episodeConsoleReadiness(episode?.assetReadiness, detail?.assetReadiness);
    const choose = (next: { episode?: string; chapter?: string }) =>
        void transition(() =>
            setParams((previous) => {
                const updated = new URLSearchParams(previous);
                updated.set("view", "script");
                if (next.episode) updated.set("scriptEpisode", next.episode);
                else updated.delete("scriptEpisode");
                if (!next.episode) updated.delete("source");
                if (next.chapter) updated.set("chapter", next.chapter);
                else updated.delete("chapter");
                return updated;
            }),
        );
    const editSource = (item: DramaChapterRef, context = detail?.episode) => {
        const target = context || summary.episodes.find((row) => row.number === item.episodeNumber);
        setEditing({ chapter: item, episodeId: target?.id || "", revision: target?.revision, format: target?.sourceFormat || summary.project.sourceType || "novel" });
    };
    const title = chapter ? chapter.title : episode ? `第 ${episode.number} 集 · ${episode.title}` : "剧本摘要";
    return (
        <section className="post-outline-workspace post-outline-reader" aria-label="作品剧本">
            <header className="post-outline-toolbar">
                <div className="post-outline-specs">
                    <div className="outline-specs">
                        <div>
                            <span>视觉风格</span>
                            <strong>{summary.production.settings.styleName || "未设置"}</strong>
                        </div>
                        <div>
                            <span>画幅</span>
                            <strong>{summary.production.settings.aspectRatio}</strong>
                        </div>
                        <div>
                            <span>分集</span>
                            <strong>{summary.episodes.length} 集</strong>
                        </div>
                    </div>
                </div>
            </header>
            <div className="post-outline-stage">
                <nav className="post-outline-index" aria-label="剧本目录">
                    <header>
                        <span>
                            <BookOpen size={16} />
                            剧本目录
                        </span>
                        <b>{summary.episodes.length} 集</b>
                    </header>
                    <button type="button" aria-current={!chapterId && !episodeId ? "page" : undefined} onClick={() => choose({})}>
                        <BookOpen size={16} />
                        <span>剧本摘要</span>
                        <ChevronRight size={14} />
                    </button>
                    <div className="post-outline-index-list">
                        {summary.episodes.map((item) => (
                            <button key={item.id} type="button" aria-current={episodeId === item.id ? "page" : undefined} aria-label={`阅读第 ${item.number} 集 ${item.title}`} onClick={() => choose({ episode: item.id })}>
                                <span className="post-outline-index-number">{String(item.number).padStart(2, "0")}</span>
                                <span>
                                    <strong>{item.title || `第 ${item.number} 集`}</strong>
                                    <small>第 {item.number} 集</small>
                                </span>
                                <ChevronRight size={14} />
                            </button>
                        ))}
                    </div>
                    <section className="drama-script-reader-sources" aria-label="原文章节">
                        <h2>
                            <FileText size={15} />
                            原文章节
                        </h2>
                        {outline.isPending ? (
                            <DramaContentSkeleton kind="chapters" />
                        ) : !outline.data ? (
                            <WorkspaceErrorState compact title="章节读取失败" onRetry={() => void outline.refetch()} />
                        ) : (
                            outline.data.chapters.map((item) => (
                                <button key={item.id} type="button" aria-current={item.id === chapterId ? "page" : undefined} onClick={() => choose({ chapter: item.id })}>
                                    <span>{item.title}</span>
                                    <small>{item.reserved ? "预留" : ""}</small>
                                </button>
                            ))
                        )}
                    </section>
                </nav>
                <section className="post-outline-document" aria-label="当前剧本文档">
                    <header className="post-outline-document-toolbar">
                        <div>
                            <span className="post-outline-document-label">{episode ? `EPISODE ${String(episode.number).padStart(2, "0")}` : chapter ? "SOURCE DOCUMENT" : "STORY OVERVIEW"}</span>
                            <strong>{title}</strong>
                        </div>
                        <div className="post-outline-document-actions">
                            {chapter ? (
                                <Button icon={<Pencil size={14} />} onClick={() => editSource(chapter)}>
                                    编辑原文
                                </Button>
                            ) : null}
                            {episode ? (
                                <>
                                    <Button icon={sourceOpen ? <PanelRightClose size={14} /> : <PanelRightOpen size={14} />} aria-pressed={sourceOpen} aria-controls="episode-source-comparison" onClick={toggleSource}>
                                        {sourceOpen ? "关闭原文对照" : "查看原文"}
                                    </Button>
                                    <Button icon={readiness?.ready ? <Play size={14} /> : <ImagePlus size={14} />} disabled={!readiness} onClick={() => onEpisode(episode.id)}>
                                        {episodeEntryLabel(readiness)}
                                    </Button>
                                </>
                            ) : null}
                        </div>
                    </header>
                    <DramaLiveContent summary={summary} view="script" episodeId={episodeId} />
                    {episode && readiness && readiness.total > 0 && !readiness.ready ? (
                        <p className="drama-script-reader-readiness" role="status">
                            本集素材 {readiness.readyCount}/{readiness.total} 已就绪。请先生成或上传缺少的素材，再进入制片台；已有剧本与分镜保留。
                        </p>
                    ) : null}
                    <div className={`drama-script-reader-content${episode && sourceOpen ? " is-comparing" : ""}`}>
                        <div key={chapterId || episodeId || "summary"} className="post-outline-document-scroll thin-scrollbar">
                            {episodeId ? (
                                !episode ? (
                                    <WorkspaceErrorState title="分集不存在" description="请从目录重新选择。" />
                                ) : episodeQuery.isPending ? (
                                    <DramaContentSkeleton kind="document" />
                                ) : !detail && episodeQuery.isError ? (
                                    <WorkspaceErrorState title="剧本读取失败" onRetry={() => void episodeQuery.refetch()} />
                                ) : detail ? (
                                    <EpisodeScriptDocument detail={detail} job={episodeJob} />
                                ) : null
                            ) : chapterId ? (
                                outline.isPending || (chapter && current.isPending) ? (
                                    <DramaContentSkeleton kind="document" />
                                ) : !chapter ? (
                                    <WorkspaceErrorState title="章节不存在" description="请从目录重新选择。" />
                                ) : !current.data ? (
                                    <WorkspaceErrorState title="原文读取失败" onRetry={() => void current.refetch()} />
                                ) : (
                                    <article className="drama-script-reader-page">
                                        <p>{current.data?.chapter.sourceText}</p>
                                    </article>
                                )
                            ) : (
                                <article className="drama-script-reader-page">
                                    <h2>{summary.project.name}</h2>
                                    {summary.production.logline ? (
                                        <section>
                                            <h3>故事梗概</h3>
                                            <p>{summary.production.logline}</p>
                                        </section>
                                    ) : null}
                                    {summary.production.tone ? (
                                        <section>
                                            <h3>故事基调</h3>
                                            <p>{summary.production.tone}</p>
                                        </section>
                                    ) : null}
                                    {summary.production.extractedWorld ? (
                                        <section>
                                            <h3>故事设定</h3>
                                            <p>{summary.production.extractedWorld}</p>
                                        </section>
                                    ) : null}
                                    {summary.production.settings.worldNotes ? (
                                        <section>
                                            <h3>世界设定</h3>
                                            <p>{summary.production.settings.worldNotes}</p>
                                        </section>
                                    ) : null}
                                    {!summary.production.logline && !summary.production.extractedWorld && !summary.production.tone ? <ScriptProgress job={summaryJob} summary /> : null}
                                </article>
                            )}
                        </div>
                        {episode && sourceOpen ? (
                            <aside id="episode-source-comparison" className="drama-script-reader-original" aria-label="本集原文对照">
                                <header>
                                    <FileText size={16} />
                                    <strong>本集原文</strong>
                                    <span>
                                        第 {episode.number} 集 · {episode.title}
                                    </span>
                                </header>
                                <div key={episodeId} className="drama-script-reader-source-scroll thin-scrollbar">
                                    {episodeQuery.isPending ? (
                                        <DramaContentSkeleton kind="document" />
                                    ) : !detail && episodeQuery.isError ? (
                                        <WorkspaceErrorState compact title="本集原文读取失败" onRetry={() => void episodeQuery.refetch()} />
                                    ) : detail?.chapters.length ? (
                                        detail.chapters.map((item) => <OriginalChapter key={item.id} projectId={projectId} chapter={item} onEdit={() => editSource(item, detail.episode)} />)
                                    ) : (
                                        <p className="drama-script-reader-muted">本集尚未关联原文章节。</p>
                                    )}
                                </div>
                            </aside>
                        ) : null}
                    </div>
                    <footer className="post-outline-document-footer">
                        <span>{chapterId ? "原文" : episodeId ? "分集剧本" : "剧本摘要"}</span>
                        {episode ? (
                            <div>
                                <Button type="text" icon={<ChevronLeft size={14} />} disabled={selectedIndex <= 0} onClick={() => choose({ episode: summary.episodes[selectedIndex - 1].id })}>
                                    上一集
                                </Button>
                                <span>
                                    {selectedIndex + 1} / {summary.episodes.length}
                                </span>
                                <Button type="text" icon={<ChevronRight size={14} />} disabled={selectedIndex >= summary.episodes.length - 1} onClick={() => choose({ episode: summary.episodes[selectedIndex + 1].id })}>
                                    下一集
                                </Button>
                            </div>
                        ) : null}
                    </footer>
                </section>
            </div>
            {editing ? (
                <SourceEditModal
                    open
                    projectId={projectId}
                    episodeId={editing.episodeId}
                    episodeFormat={sourceFormatOf(editing.format)}
                    episodeRevision={editing.revision}
                    chapter={editing.chapter}
                    onClose={() => setEditing(undefined)}
                    onSaved={() => {
                        setEditing(undefined);
                        onChanged();
                        void outline.refetch();
                        if (chapterId) void current.refetch();
                        if (episodeId) void episodeQuery.refetch();
                    }}
                />
            ) : null}
        </section>
    );
}

function ScriptProgress({ job, summary = false, error }: { job?: DramaJob; summary?: boolean; error?: string }) {
    const phase = job && jobStatus(job);
    const failed = phase === "failed" || (!phase && error);
    if (failed)
        return (
            <p className="drama-script-progress is-failed" role="alert">
                <AlertCircle size={18} aria-hidden />
                {job?.error || error || "解析失败，请在执行队列查看原因"}
            </p>
        );
    if (!job || phase === "succeeded" || phase === "canceled") return <p className="drama-script-reader-muted">{error || (summary ? "暂无剧本摘要" : "本集改编剧本尚未生成")}</p>;
    if (phase !== "running") {
        return (
            <p className="drama-script-progress is-waiting" role="status">
                <Clock3 size={18} aria-hidden />
                {job.wait || waitingJobLabel(job)}
            </p>
        );
    }
    const label = job.kind === "script" ? "正在解析本集分镜与对白" : job.kind === "cast_extract" ? (summary ? "正在解析分集素材清单" : "正在解析本集角色、场景和道具") : job.kind === "plan" ? "正在规划分集" : "正在解析故事概要与设定";
    return (
        <p className="drama-script-progress is-running" role="status">
            <span className="oceanway-loader" aria-hidden="true" />
            {label}
        </p>
    );
}

function EpisodeScriptDocument({ detail, job }: { detail: DramaEpisodeDetail; job?: DramaJob }) {
    const scenes = useMemo(() => {
        const result: { id: string; name: string; shots: DramaShot[] }[] = [];
        for (const shot of detail.shots) {
            const last = result.at(-1);
            if (last?.name === shot.scene) last.shots.push(shot);
            else result.push({ id: shot.id, name: shot.scene, shots: [shot] });
        }
        return result;
    }, [detail.shots]);
    return (
        <article className="drama-script-reader-page">
            {detail.episode.synopsis ? (
                <section className="drama-script-reader-synopsis">
                    <h3>本集梗概</h3>
                    <p>{detail.episode.synopsis}</p>
                </section>
            ) : null}
            {scenes.map((scene, index) => (
                <section key={scene.id} className="drama-script-reader-scene">
                    <h3>
                        <span>{String(index + 1).padStart(2, "0")}</span>
                        {scene.name || "场景"}
                    </h3>
                    {scene.shots.map((shot) => (
                        <div className="drama-script-reader-shot" key={shot.id}>
                            {shot.action ? <p>{shot.action}</p> : null}
                            {shot.dialogue ? (
                                <p className="drama-script-reader-dialogue">
                                    {shot.speaker ? <strong>{shot.speaker}</strong> : null}
                                    {shot.dialogue}
                                </p>
                            ) : null}
                        </div>
                    ))}
                </section>
            ))}
            {!scenes.length ? <ScriptProgress job={job} error={detail.episode.error} /> : null}
        </article>
    );
}

function OriginalChapter({ projectId, chapter, onEdit }: { projectId: string; chapter: DramaChapterRef; onEdit: () => void }) {
    const query = useQuery({ queryKey: dramaKeys.resource(projectId, "chapter", chapter.id), queryFn: ({ signal }) => getDramaChapter(projectId, chapter.id, signal), staleTime: 300_000 });
    return (
        <section>
            <header className="drama-script-reader-source-heading">
                <h3>{chapter.title}</h3>
                <Button type="text" size="small" icon={<Pencil size={14} />} onClick={onEdit}>
                    编辑原文
                </Button>
            </header>
            {query.isPending ? <DramaContentSkeleton kind="document" /> : !query.data ? <WorkspaceErrorState compact title="原文读取失败" onRetry={() => void query.refetch()} /> : <p>{query.data.chapter.sourceText}</p>}
        </section>
    );
}
