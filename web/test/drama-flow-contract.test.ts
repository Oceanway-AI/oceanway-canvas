import { expect, test } from "bun:test";
import { normalizeDramaSummary, type DramaSummaryResponse } from "../src/lib/drama/workflow";

function snapshot(): DramaSummaryResponse {
    const action = { action: "prepare_assets", reason: "本集缺少角色参考图", nextEpisodeId: "ep" };
    return {
        project: { id: "project" },
        production: { status: "waiting", settings: { mediaMode: "manual" }, nextAction: action },
        episodes: [{ id: "ep", stage: "review", approved: false, stats: { segments: 3 }, nextAction: action }],
        inbox: [],
        inboxCount: 0,
        inboxFailureCount: 0,
        inboxRetryCounts: { images: 0, videos: 0 },
        jobCounts: {},
        workflow: {
            phase: "assets",
            phaseLabel: "准备本集资产",
            progress: 0,
            completedEpisodes: 0,
            totalEpisodes: 1,
            runningJobs: 0,
            queuedJobs: 0,
            failedItems: 0,
            primaryAction: action,
            steps: ["assets", "prompts", "media", "final"].map((key) => ({ key, done: 0, total: 1 })),
        },
    } as unknown as DramaSummaryResponse;
}

test("both views preserve the server asset-first action despite old storyboard and review fields", () => {
    const raw = snapshot();
    const result = normalizeDramaSummary(raw);
    expect(result.production.nextAction).toEqual(raw.production.nextAction);
    expect(result.workflow.primaryAction).toEqual(raw.production.nextAction);
    expect(result.workflow.phaseLabel).toBe("准备本集资产");
    expect(result.production.status).toBe("waiting");
});

test("missing or conflicting workflow is a read error, never a local resume or approval fallback", () => {
    const raw = snapshot();
    expect(() => normalizeDramaSummary({ ...raw, workflow: undefined })).toThrow("流程数据不完整");
    raw.workflow!.primaryAction = { ...raw.production.nextAction!, action: "resume" };
    expect(() => normalizeDramaSummary(raw)).toThrow("流程数据不完整");
});
