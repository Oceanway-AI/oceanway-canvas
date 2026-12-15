import type { DramaJob, DramaInboxItem } from "@/services/api/drama";

export type DramaWorkspaceView = "production" | "script" | "cast" | "studio" | "settings";
export type DramaWorkspacePanel = "inbox" | "jobs";
export type DramaWorkspaceLayout = "console" | "table";

export function isFocusedDramaPath(pathname: string) {
    return /^\/projects\/[^/]+(?:\/|$)/.test(pathname);
}

export function dramaWorkspaceRoute(params: URLSearchParams) {
    const view = params.get("view");
    const panel = params.get("panel");
    const validPanel = panel === "inbox" || panel === "jobs" ? panel : undefined;
    const legacyPanel = view === "inbox" ? view : undefined;
    const layout: DramaWorkspaceLayout = params.get("tab") === "script" || params.get("layout") === "table" ? "table" : "console";
    return {
        view: (panel === "settings" ? "settings" : view === "script" || view === "cast" || view === "studio" || view === "settings" ? view : "production") as DramaWorkspaceView,
        panel: validPanel ?? legacyPanel,
        layout,
        tab: params.get("tab") === "final" ? ("final" as const) : ("board" as const),
        segmentId: params.get("segmentId") || "",
        segmentIndex: /^\d+$/.test(params.get("segment") ?? "") ? Number(params.get("segment")) : undefined,
    };
}

export function normalizeDramaWorkspaceParams(params: URLSearchParams) {
    const next = new URLSearchParams(params);
    const route = dramaWorkspaceRoute(params);
    if (params.get("tab") === "script") {
        next.set("tab", "board");
        next.set("layout", "table");
    }
    if (params.get("panel") === "settings") {
        next.delete("panel");
        next.set("view", "settings");
    }
    if (params.get("view") === "inbox") {
        next.delete("view");
        next.set("panel", route.panel!);
    }
    return next;
}

/** Index-only legacy links locate the current segment; a missing stable ID never falls back to a reused index. */
export function resolveDramaWorkspaceSegment<T extends { id: string; index: number }>(segments: readonly T[], route: { segmentId: string; segmentIndex?: number }, selectFirst: boolean) {
    if (route.segmentId) {
        const segment = segments.find((item) => item.id === route.segmentId);
        return { segment, missing: !segment };
    }
    if (route.segmentIndex !== undefined) {
        const segment = segments.find((item) => item.index === route.segmentIndex);
        return { segment, missing: !segment };
    }
    return { segment: selectFirst ? segments[0] : undefined, missing: false };
}

export function dramaSegmentPath(projectId: string, episodeId: string, segmentId?: string, index?: number) {
    const params = new URLSearchParams({ tab: "board", layout: "console" });
    if (segmentId) params.set("segmentId", segmentId);
    if (index != null && index >= 0) params.set("segment", String(index));
    return `/projects/${projectId}/e/${episodeId}?${params}`;
}

export function dramaJobPath(projectId: string, job: Pick<DramaJob, "kind" | "episodeId" | "castId" | "shotId">) {
    const project = `/projects/${projectId}`;
    if (job.castId) return `${project}?view=cast&cast=${encodeURIComponent(job.castId)}`;
    if (job.kind === "cast_image" || job.kind === "cast_extract") return `${project}?view=cast`;
    if (!job.episodeId) return `${project}?view=script`;
    const episode = `${project}/e/${job.episodeId}`;
    // 这三类作业的 shotId 存储剧情段 ID。
    if (job.kind === "segment_prompt" || job.kind === "segment_video" || job.kind === "prompt_candidate") return dramaSegmentPath(projectId, job.episodeId, job.shotId);
    if (job.kind === "render" || job.kind === "compose") return `${episode}?tab=final`;
    if (job.shotId) return `${episode}?tab=board&layout=table&shot=${encodeURIComponent(job.shotId)}`;
    return `${episode}?tab=board&layout=table`;
}

export function dramaIssuePath(projectId: string, item: DramaInboxItem) {
    if (item.castId) return dramaJobPath(projectId, { kind: "cast_image", castId: item.castId });
    if (!item.episodeId) return `/projects/${projectId}`;
    if (item.segmentId || item.kind === "segment_failed" || item.media === "prompt") return dramaSegmentPath(projectId, item.episodeId, item.segmentId, item.segmentIndex);
    return `/projects/${projectId}/e/${item.episodeId}?tab=board&layout=table`;
}
