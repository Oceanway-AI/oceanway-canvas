import { describe, expect, test } from "bun:test";
import { dramaWorkspaceRoute, normalizeDramaWorkspaceParams, resolveDramaWorkspaceSegment, isFocusedDramaPath } from "../src/lib/drama/workspace-route";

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
