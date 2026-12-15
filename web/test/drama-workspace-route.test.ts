import { describe, expect, test } from "bun:test";
import type { DramaEpisodeRow, DramaSummary, DramaSegment, DramaInboxItem } from "../src/services/api/drama";
import { dramaProductionStep, dramaReleaseInput, requiredAssetAction, videoDependencySource } from "../src/lib/drama/production-step";
import { dramaJobPath, dramaIssuePath, dramaWorkspaceRoute, normalizeDramaWorkspaceParams, resolveDramaWorkspaceSegment, isFocusedDramaPath } from "../src/lib/drama/workspace-route";

describe("drama workspace route", () => {
    test("creation and project routes are focused, but the project library keeps the global shell", () => {
        expect(isFocusedDramaPath("/projects/new")).toBe(true);
        expect(isFocusedDramaPath("/projects/p/e/e1")).toBe(true);
        expect(isFocusedDramaPath("/projects/p")).toBe(true);
        expect(isFocusedDramaPath("/projects")).toBe(false);
        expect(isFocusedDramaPath("/projects/")).toBe(false);
        expect(isFocusedDramaPath("/projectspace/p")).toBe(false);
    });
    test("legacy script deep links retain shot and resolve to the episode table", () => {
        const params = normalizeDramaWorkspaceParams(new URLSearchParams("tab=script&shot=shot-1&segment=2"));
        expect(Object.fromEntries(params)).toEqual({ tab: "board", layout: "table", shot: "shot-1", segment: "2" });
        expect(dramaWorkspaceRoute(params).layout).toBe("table");
    });
    test("settings open in the workspace and keep episode content location", () => {
        const params = normalizeDramaWorkspaceParams(new URLSearchParams("panel=settings&segmentId=seg1&section=models"));
        expect(params.get("view")).toBe("settings");
        expect(params.get("panel")).toBeNull();
        expect(dramaWorkspaceRoute(params).view).toBe("settings");
        expect(params.get("segmentId")).toBe("seg1");
        expect(normalizeDramaWorkspaceParams(params).toString()).toBe(params.toString());
    });
    test("project script remains distinct from episode table", () => {
        const route = dramaWorkspaceRoute(new URLSearchParams("view=script&chapter=chapter-1"));
        expect(route.view).toBe("script");
        expect(route.layout).toBe("console");
    });
    test("studio directory has its own project view while root and production aliases remain overview", () => {
        expect(dramaWorkspaceRoute(new URLSearchParams("view=studio")).view).toBe("studio");
        expect(dramaWorkspaceRoute(new URLSearchParams()).view).toBe("production");
        expect(dramaWorkspaceRoute(new URLSearchParams("view=production")).view).toBe("production");
        expect(normalizeDramaWorkspaceParams(new URLSearchParams("view=studio&overview=matrix")).toString()).toBe("view=studio&overview=matrix");
    });
    test("stable segment identity follows reindexing", () => {
        const segment = { id: "original", index: 3 };
        expect(resolveDramaWorkspaceSegment([{ id: "other", index: 1 }, segment], { segmentId: "original", segmentIndex: 1 }, true)).toEqual({ segment, missing: false });
    });
    test("removed segment cannot be replaced by another with the same index", () => {
        expect(resolveDramaWorkspaceSegment([{ id: "replacement", index: 1 }], { segmentId: "original", segmentIndex: 1 }, true)).toEqual({ segment: undefined, missing: true });
    });
    test("index-only links use current data; unselected console chooses the first segment", () => {
        const segment = { id: "current", index: 1 };
        expect(resolveDramaWorkspaceSegment([segment], { segmentId: "", segmentIndex: 1 }, false).segment).toBe(segment);
        expect(resolveDramaWorkspaceSegment([segment], { segmentId: "" }, true).segment).toBe(segment);
        expect(resolveDramaWorkspaceSegment([segment], { segmentId: "" }, false).segment).toBeUndefined();
    });
    test("malformed indexes are not accepted as a different segment", () => {
        expect(dramaWorkspaceRoute(new URLSearchParams("segment=-1")).segmentIndex).toBeUndefined();
        expect(dramaWorkspaceRoute(new URLSearchParams("segment=1x")).segmentIndex).toBeUndefined();
    });
});

describe("production jump and selection safety", () => {
    test("prompt, prompt revision and video jobs point at their segment rather than a shot", () => {
        for (const kind of ["segment_prompt", "prompt_candidate", "segment_video"] as const) {
            const target = new URL(dramaJobPath("p", { kind, episodeId: "second", shotId: "seg-7" }), "https://fixture.test");
            expect(target.pathname).toBe("/projects/p/e/second");
            expect(target.searchParams.get("shot")).toBeNull();
            expect(dramaWorkspaceRoute(target.searchParams)).toMatchObject({ layout: "console", segmentId: "seg-7" });
        }
        expect(dramaJobPath("p", { kind: "cast_image", castId: "look-id" })).toBe("/projects/p?view=cast&cast=look-id");
        expect(dramaJobPath("p", { kind: "script", episodeId: "e", shotId: "shot-id" })).toContain("layout=table&shot=shot-id");
        expect(dramaJobPath("p", { kind: "compose", episodeId: "e" })).toBe("/projects/p/e/e?tab=final");
    });
    test("inbox deep link follows original segment on reorder even at index zero", () => {
        const path = dramaIssuePath("p", { kind: "segment_failed", media: "video", episodeId: "e", segmentId: "target", segmentIndex: 0 } as DramaInboxItem);
        const route = dramaWorkspaceRoute(new URL(path, "https://fixture.test").searchParams);
        expect(
            resolveDramaWorkspaceSegment(
                [
                    { id: "replacement", index: 0 },
                    { id: "target", index: 6 },
                ],
                route,
                true,
            ).segment?.index,
        ).toBe(6);
    });
    test("selection never widens on a refresh, empty selection, deletion or duplicate", () => {
        const current = {
            production: { revision: 53 },
            episodes: [
                { id: "first", revision: 3 },
                { id: "second", revision: 21 },
                { id: "appended", revision: 1 },
            ],
        } as DramaSummary;
        const input = dramaReleaseInput(current, ["second"], "episodes");
        expect(input.expectedProductionRevision).toBe(53);
        expect(input.dispatchPolicy).toBe("selected_only");
        expect(input.input.release).toEqual({ target: "episodes", episodeIds: ["second"], expectedEpisodes: [{ id: "second", revision: 21 }] });
        for (const ids of [[], ["missing"], ["first", "first"]]) expect(() => dramaReleaseInput(current, ids, "assets")).toThrow();
    });
    test("required materials count shared missing subjects once and keep locked subjects in the editor", () => {
        const row = {
            assetReadiness: {
                missing: [
                    { castId: "shared", status: "failed" },
                    { castId: "lock", status: "locked" },
                ],
            },
            nextAction: { action: "prepare_assets", prepareCount: 1 },
        } as DramaEpisodeRow;
        expect(requiredAssetAction([row, row])).toEqual({ enabled: true, label: "补齐全剧必备素材（1）" });
        expect(dramaProductionStep(row)).toEqual({ label: "补齐本集资产（1）", target: "assets" });
        expect(dramaProductionStep({ ...row, nextAction: { ...row.nextAction, action: "blocked", reasonCode: "asset_edit_required" } })).toEqual({ label: "查看必备素材", edit: "assets" });
        expect(dramaProductionStep({ ...row, nextAction: { ...row.nextAction, reasonCode: "preparation" } }).label).toContain("清单");
    });
    test("tail wait locates its upstream failure and stops at a scene or missing predecessor", () => {
        const rows = Array.from({ length: 7 }, (_, index) => ({ index, id: `id-${index}`, videoStatus: index === 0 ? "failed" : "queued", request: { firstFramePending: index > 0 } })) as DramaSegment[];
        expect(videoDependencySource(rows, rows[6]!)?.id).toBe("id-0");
        rows[3]!.request.firstFramePending = false;
        expect(videoDependencySource(rows, rows[6]!)?.id).toBe("id-3");
        expect(videoDependencySource(rows, rows[3]!)).toBeUndefined();
        expect(videoDependencySource([rows[0]!, rows[6]!], rows[6]!)).toBeUndefined();
    });
});
