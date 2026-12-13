import { expect, test } from "bun:test";
import { dramaSettingsImpact, dramaSettingsImpactScope, dramaSettingsEpisodeImpact } from "../src/lib/drama/settings-impact";
import type { DramaSettings, DramaCast, DramaEpisodeDetail } from "../src/services/api/drama";

test("settings explain regeneration only for affected content, not retry or concurrency changes", () => {
    const original = { models: { image: { modelKey: "a" }, video: { modelKey: "v" } }, storyboard: { maxShots: 24 }, videoContinuity: "parallel" } as unknown as DramaSettings;
    expect(dramaSettingsImpact(original, { ...original, concurrency: 8, mediaRetries: 5 })).toEqual([]);
    expect(dramaSettingsImpact(original, { ...original, models: { ...original.models, image: { modelKey: "b" } } })).toHaveLength(1);
    expect(dramaSettingsImpact(original, { ...original, videoContinuity: "tail_frame" })[0]).toContain("重新撰写提示词");
    expect(dramaSettingsImpact(original, { ...original, episodeSeconds: 100 })[0]).toContain("重新改编分镜");
    expect(dramaSettingsImpact(original, { ...original, videoResolution: "1080p" })[0]).toContain("已有视频需重新生成");
});
test("settings impact follows ready asset references and leaves unrelated or ungenerated content alone", () => {
    const before = { models: { image: { modelKey: "old" }, sceneImage: { modelKey: "scene-specific" } } } as DramaSettings;
    const after = { ...before, models: { ...before.models, image: { modelKey: "new" } } };
    const cast = [
        { id: "a", kind: "character", imageResourceId: "ready" },
        { id: "b", kind: "scene", imageResourceId: "scene" },
        { id: "c", kind: "prop" },
    ] as DramaCast[];
    const scope = dramaSettingsImpactScope(before, after, cast);
    expect(scope.assetIds).toEqual(["a"]);
    const detail = {
        shots: [],
        segments: [
            { id: "s1", videoResourceId: "v", request: { references: [{ castId: "a", sent: true }] } },
            { id: "s2", videoResourceId: "v2", request: { references: [{ castId: "b", sent: true }] } },
            { id: "s3", request: { references: [{ castId: "a", sent: true }] } },
        ],
    } as unknown as DramaEpisodeDetail;
    const result = dramaSettingsEpisodeImpact(detail, scope);
    expect(result.segments.map((item) => item.segment.id)).toEqual(["s1"]);
    expect(result.segments[0]).toMatchObject({ video: true, prompt: false, referenceChanged: true });
    expect(dramaSettingsImpactScope(before, { ...before, mediaRetries: 4 }, cast).assetIds).toEqual([]);
});
