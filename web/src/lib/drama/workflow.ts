import type { DramaEpisodeRow, DramaInboxItem, DramaNextAction, DramaNextActionKind, DramaProductionView, DramaSummary, DramaWorkflowSnapshot } from "@/services/api/drama";

export type DramaSummaryResponse = Omit<DramaSummary, "production" | "workflow"> & {
    production: Omit<DramaProductionView, "nextAction"> & { nextAction?: DramaNextAction };
    workflow?: Partial<DramaWorkflowSnapshot>;
};

export const DRAMA_STEPS = { assets: "资产", prompts: "分镜与提示词", media: "视频", final: "成片" } as const;
export type DramaStepKey = keyof typeof DRAMA_STEPS;
const stepKeys = Object.keys(DRAMA_STEPS) as DramaStepKey[];

export function episodeStepDone(episode: DramaEpisodeRow, key: DramaStepKey) {
    switch (key) {
        case "assets":
            return episode.assetReadiness?.ready === true;
        case "prompts":
            return episode.stats.segments > 0 && episode.stats.promptReady === episode.stats.segments;
        case "media":
            return episode.stats.segments > 0 && episode.stats.videoReady === episode.stats.segments;
        case "final":
            return episode.stage === "done" && !episode.finalStale;
    }
}

export function episodeIssueStep(item: DramaInboxItem, episode: DramaEpisodeRow): DramaStepKey | undefined {
    if (item.kind === "segment_failed") return item.media === "prompt" ? "prompts" : "media";
    if (item.kind === "episode_error") return episode.stage === "render" || episode.stage === "done" ? "final" : episode.stage === "assets" ? "assets" : "prompts";
}

const actions: DramaNextActionKind[] = ["start", "prepare_assets", "storyboards", "release_media", "edit_final", "retry_failed", "wait", "complete", "blocked"];
function count(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

export function normalizeDramaSummary(raw: DramaSummaryResponse): DramaSummary {
    const snapshot = raw?.workflow;
    const action = raw?.production?.nextAction;
    if (
        !raw?.project?.id ||
        !raw.production?.settings ||
        !["draft", "running", "waiting", "completed"].includes(raw.production.status) ||
        !raw.jobCounts ||
        !Array.isArray(raw.episodes) ||
        !Array.isArray(raw.inbox) ||
        ![raw.inboxFailureCount, raw.inboxCount, raw.inboxRetryCounts?.images, raw.inboxRetryCounts?.videos].every(count) ||
        !action ||
        !actions.includes(action.action) ||
        !action.reason ||
        !snapshot?.phase ||
        !snapshot.phaseLabel ||
        snapshot.primaryAction?.action !== action.action ||
        snapshot.primaryAction?.nextEpisodeId !== action.nextEpisodeId ||
        ![snapshot.progress, snapshot.completedEpisodes, snapshot.totalEpisodes, snapshot.runningJobs, snapshot.queuedJobs, snapshot.failedItems].every(count) ||
        !Array.isArray(snapshot.steps) ||
        snapshot.steps.length !== stepKeys.length ||
        snapshot.steps.some((step, index) => step.key !== stepKeys[index] || !count(step.done) || !count(step.total)) ||
        raw.episodes.some((episode) => !episode.id || !episode.stats || !episode.nextAction || !actions.includes(episode.nextAction.action))
    ) {
        throw new Error("作品流程数据不完整，请重新读取。");
    }
    return { ...raw, production: { ...raw.production, nextAction: action }, workflow: snapshot as DramaWorkflowSnapshot };
}
