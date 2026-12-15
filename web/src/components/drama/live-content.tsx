import { dramaIsWorking } from "@/lib/drama/use-drama-cast";
import { useEffect, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { dramaKeys, useDramaQueryScope } from "@/lib/drama/drama-query-keys";
import { getDramaLiveContent, type DramaJob, type DramaLiveJob, type DramaSummary } from "@/services/api/drama";
import "./live-content.css";

const names: Record<string, string> = { characters: "角色", scenes: "场景", props: "道具", shots: "分镜", episodes: "分集", logline: "故事概要", tone: "故事基调", worldAnchor: "世界设定", visualRules: "画面规则" };

export function liveJobMessage({ job, items, text, readError }: DramaLiveJob) {
    if (job.status === "failed") return job.error || "任务失败，请在执行队列查看具体调用";
    if (readError) return readError;
    if (job.status === "canceled") return "任务已取消，已保存内容保留";
    if (job.status === "queued") return job.wait || "已加入队列，等待执行";
    if (job.status === "succeeded") return "生成完成，正在同步正式内容";
    if (job.preparingTail && job.taskStage) return job.taskStage;
    if (items.length) return `已接收 ${items.length} 项内容，继续生成中`;
    if (text) return `已接收 ${text.length} 字，继续生成中`;
    return job.providerStage || "请求已受理，等待模型返回内容";
}

const noJobs: DramaJob[] = [];
const readJobStates = (data: Awaited<ReturnType<typeof getDramaLiveContent>>) => data.jobs.map((entry) => entry.job);

// 只订阅同一作品已有的预览缓存。请求、轮询及完成后的失效刷新由 DramaLiveContent 统一执行。
export function useDramaLiveJobs(projectId: string) {
    useDramaQueryScope();
    const query = useQuery({
        queryKey: dramaKeys.resource(projectId, "live-content"),
        queryFn: ({ signal }) => getDramaLiveContent(projectId, signal),
        select: readJobStates,
        enabled: false,
    });
    return query.isError ? noJobs : (query.data ?? noJobs);
}

/** Shared read-only preview. It never writes provisional data into assets or canvas nodes. */
export function DramaLiveContent({ summary, view, episodeId }: { summary: DramaSummary; view: "script" | "assets" | "canvas"; episodeId?: string }) {
    useDramaQueryScope();
    const projectId = summary.project.id;
    const client = useQueryClient();
    const query = useQuery({
        queryKey: dramaKeys.resource(projectId, "live-content"),
        queryFn: ({ signal }) => getDramaLiveContent(projectId, signal),
        refetchInterval: dramaIsWorking(summary) ? 2000 : 20000,
        retry: false,
    });
    const previous = useRef<{ key: string; jobs: string[] } | undefined>(undefined);
    const scope = JSON.stringify(dramaKeys.resource(projectId));
    useEffect(() => {
        if (!query.data) return;
        const jobs = query.data.jobs.filter(({ job }) => job.status === "running" || job.status === "queued").map(({ job }) => `${job.id}:${job.taskId || ""}`);
        const prior = previous.current;
        previous.current = { key: scope, jobs };
        if (prior?.key !== scope || !prior.jobs.some((id) => !jobs.includes(id))) return;
        for (const key of [dramaKeys.summary(projectId), dramaKeys.cast(projectId), dramaKeys.episodes(projectId), dramaKeys.chapters(projectId), dramaKeys.jobs(projectId)]) void client.invalidateQueries({ queryKey: key });
    }, [query.data, projectId, scope, client]);
    const jobs = (query.data?.jobs || []).filter(({ job, items, text }) => {
        // Only actual preview content takes space. Status belongs in the queue and attention panel.
        if (!items.length && !text?.trim()) return false;
        if (episodeId && job.episodeId && job.episodeId !== episodeId) return false;
        if (view === "assets") return ["bible", "cast_extract", "cast_image"].includes(job.kind);
        if (view === "script") return ["bible", "plan", "script"].includes(job.kind);
        return true;
    });
    if (!jobs.length) return null;
    return (
        <section className={`drama-live-content is-${view}`} aria-label="实时制作内容" data-canvas-no-zoom data-canvas-wheel-scroll>
            {jobs.map((entry) => (
                <article key={entry.job.id} className={`drama-live-job is-${entry.job.status}`}>
                    <header>
                        <strong>{entry.job.label}</strong>
                        <span>{entry.job.status === "failed" ? "失败" : entry.job.status === "queued" ? "等待中" : "生成中"}</span>
                    </header>
                    <p className="drama-live-status" role="status">
                        {liveJobMessage(entry)}
                    </p>
                    {(entry.items.length > 0 || entry.text) && <small>生成预览 · 校验完成后自动保存；已有内容和手工修改保留</small>}
                    <div className="drama-live-items">
                        {entry.items.map((item, index) => (
                            <section key={`${entry.job.taskId}:${item.kind}:${index}`} className={`drama-live-item is-${item.kind}`}>
                                <small>
                                    {names[item.kind] || item.kind} {index + 1}
                                </small>
                                <strong>{item.title}</strong>
                                <p>{item.text}</p>
                            </section>
                        ))}
                    </div>
                    {entry.text && <p className="drama-live-text">{entry.text}</p>}
                </article>
            ))}
            {query.data?.hasMore && <small>更多任务及历史详情见底部执行队列。</small>}
        </section>
    );
}
