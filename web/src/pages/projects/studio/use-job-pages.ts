import { useEffect, useMemo, useRef } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { dramaIsWorking } from "@/lib/drama/use-drama-cast";
import { jobStatus } from "@/lib/drama/job-status";
import { listDramaJobs, type DramaJob, type DramaJobFilter, type DramaSummary } from "@/services/api/drama";

const active = (job: DramaJob) => job.status === "running" || job.status === "queued";

// 底栏、总览和分集共用同一分页缓存，筛选与项目、登录范围一起隔离。
export function useJobPages(summary: DramaSummary, filter: DramaJobFilter, enabled: boolean, episodeId?: string) {
    const projectId = summary.project.id;
    const counts = summary.jobCounts;
    const working = dramaIsWorking(summary);
    const query = useInfiniteQuery({
        queryKey: [...dramaKeys.jobs(projectId), filter, episodeId],
        queryFn: ({ signal, pageParam }) => listDramaJobs(projectId, { limit: 60, status: filter, cursor: pageParam, episodeId }, signal),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: (lastPage) => lastPage.nextCursor,
        enabled,
        staleTime: 2_500,
        refetchInterval: ({ state: { data } }) => {
            if (!enabled) return false;
            if ((!episodeId && working) || data?.pages.some((page) => page.jobs.some((job) => job.status === "running" || jobStatus(job) === "queued"))) return 3_000;
            return working || counts.queued || data?.pages.some((page) => page.jobs.some(active)) ? 12_000 : false;
        },
    });
    const jobs = useMemo(() => query.data?.pages.flatMap((page) => page.jobs) ?? [], [query.data]);
    return { query, jobs };
}

function groupJobs(episodes: DramaSummary["episodes"], jobs: DramaJob[]) {
    const perEpisode = new Map<string, DramaJob[]>();
    const assetUsers = new Map<string, DramaJob[][]>();
    for (const episode of episodes) {
        const rows: DramaJob[] = [];
        perEpisode.set(episode.id, rows);
        const assets = episode.assetReadiness;
        for (const id of new Set(assets?.castIds ?? assets?.missing.map((item) => item.castId))) {
            if (!id) continue;
            const users = assetUsers.get(id) ?? [];
            users.push(rows);
            assetUsers.set(id, users);
        }
    }
    // 同一请求可能关联多集，整剧只记一次。无明确归属的工作保留在总览。
    for (const job of jobs) {
        if (job.episodeId) perEpisode.get(job.episodeId)?.push(job);
        else if (job.castId) for (const rows of assetUsers.get(job.castId) ?? []) rows.push(job);
    }
    return perEpisode;
}

function rank(job: DramaJob) {
    if (jobStatus(job) === "running") return 0;
    if (active(job)) return 1;
    return 2;
}

export function useOverviewJobs(summary: DramaSummary) {
    const { running = 0, queued = 0, succeeded = 0, failed = 0, canceled = 0 } = summary.jobCounts;
    const total = running + queued + succeeded + failed + canceled;
    const { query, jobs } = useJobPages(summary, "all", total > 0);
    // 新任务可能在两次刷新之间开始并结束。空闲后也核对一次，不让最后一项停在执行中。
    const finished = succeeded + failed + canceled;
    const last = useRef({ projectId: summary.project.id, finished });
    const { refetch } = query;
    useEffect(() => {
        const prior = last.current;
        last.current = { projectId: summary.project.id, finished };
        if (prior.projectId === summary.project.id && prior.finished !== finished && total > 0 && !running && !queued) void refetch({ cancelRefetch: false });
    }, [summary.project.id, finished, total, running, queued, refetch]);

    // 长历史中较早提交的在途任务可能不在首页，仅补读活动页，不自动翻遍全部历史。
    const missingActive = query.hasNextPage && running + queued > jobs.filter(active).length;
    const { query: older, jobs: extra } = useJobPages(summary, "active", missingActive);
    const { hasNextPage, isFetching, isError, fetchNextPage } = older;
    useEffect(() => {
        if (missingActive && hasNextPage && !isFetching && !isError) void fetchNextPage({ cancelRefetch: false });
    }, [missingActive, hasNextPage, isFetching, isError, fetchNextPage]);

    const ordered = useMemo(() => {
        const unique = new Map<string, DramaJob>();
        for (const job of jobs) unique.set(job.id, job);
        if (missingActive) for (const job of extra) if (!unique.has(job.id)) unique.set(job.id, job);
        return [...unique.values()].sort((a, b) => {
            // 执行中的心跳只更新内容，同一状态下保持阅读位置。
            const phase = rank(a) - rank(b);
            if (phase) return phase;
            const field = active(a) ? "createdAt" : "updatedAt";
            return (b[field] || "").localeCompare(a[field] || "");
        });
    }, [jobs, missingActive, extra]);
    const perEpisode = useMemo(() => groupJobs(summary.episodes, ordered), [summary.episodes, ordered]);
    return {
        ordered,
        perEpisode,
        loading: query.isLoading || (missingActive && older.isLoading),
        stale: query.isError || (missingActive && older.isError),
        updatedAt: query.dataUpdatedAt,
        earlier: query.hasNextPage ? () => void query.fetchNextPage({ cancelRefetch: false }) : undefined,
        fetching: query.isFetching,
    };
}
