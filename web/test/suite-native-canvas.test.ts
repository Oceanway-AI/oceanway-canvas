import { describe, expect, test } from "bun:test";
import { freeCanvasUsePath, materialFocusNode, materialUsePath } from "@/lib/material-usage";
import type { WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import { suiteSourceReturnURL } from "@/lib/suite-canvas-host";
import type { SuiteSnapshot } from "@/services/api/suite";

const origin = "https://test.example";
const source: SuiteSnapshot = {
    ref: { ownerProduct: "drama", workspaceId: "space_101", projectId: "film-1" },
    title: "Film",
    revision: 1,
    actions: ["project:read"],
    slots: [],
    truncated: false,
    sourceUrl: `${origin}/dev/drama/device/projects/film-1?manual=1`,
};
describe("TC-DR-LAUNCH-03/05 native shared canvas routing", () => {
    test("material focus follows a standalone or attached canvas only in its current work", () => {
        const work: WorkspaceProjectSummary = { id: "work", name: "同名", type: "short-drama", homeSite: "drama", mainCanvasId: "main", status: "active", revision: 1, updatedAt: "" };
        for (const canvasId of ["main", "aux"]) {
            const path = materialUsePath(work, { kind: "canvas", canvasId, nodeId: "手工+1", segmentIndex: 0 });
            const url = new URL(path, origin);
            expect(url.pathname).toBe("/canvas/" + canvasId);
            expect(materialFocusNode(url.searchParams, work.id)).toBe("手工+1");
            expect(materialFocusNode(url.searchParams, "")).toBeNull();
            expect(materialFocusNode(url.searchParams, "different")).toBeNull();
        }
        const free = new URL(freeCanvasUsePath("free", "手工+1"), origin);
        expect(materialFocusNode(free.searchParams, "")).toBe("手工+1");
        expect(materialFocusNode(free.searchParams, work.id)).toBeNull();
        free.searchParams.set("drama", "other");
        expect(materialFocusNode(free.searchParams, "")).toBeNull();
    });
    test("return resolves the original episode and segment without changing project or canvas", () => {
        const result = new URL(suiteSourceReturnURL(source, new URLSearchParams("dramaFocus=segment:ep2:3")));
        expect(result.pathname).toBe("/dev/drama/device/projects/film-1/e/ep2");
        expect(result.searchParams.get("segment")).toBe("3");
        expect(result.searchParams.get("tab")).toBe("board");
        expect(suiteSourceReturnURL(source, new URLSearchParams())).toBe(source.sourceUrl);
    });
    test("return keeps stable cast and segment identity", () => {
        const cast = new URL(suiteSourceReturnURL(source, new URLSearchParams("dramaFocus=cast:cast2")));
        expect(cast.searchParams.get("view")).toBe("cast");
        expect(cast.searchParams.get("cast")).toBe("cast2");
        const segment = new URL(suiteSourceReturnURL(source, new URLSearchParams("dramaFocus=segment:ep2:3:seg-old")));
        expect(segment.searchParams.get("segmentId")).toBe("seg-old");
    });
});
