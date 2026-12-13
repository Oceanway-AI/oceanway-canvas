import { describe, expect, test } from "bun:test";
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
