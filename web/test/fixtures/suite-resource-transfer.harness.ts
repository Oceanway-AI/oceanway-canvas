import { expect, test } from "bun:test";
import { Window } from "happy-dom";
Object.defineProperty(globalThis, "window", { configurable: true, value: new Window({ url: "https://test.example/studio" }) });
const { setActiveUserScope } = await import("@/lib/user-scope");
const { bindSuiteSourceContext } = await import("@/services/suite-source-context");
const { apiClient } = await import("@/services/api/request");
const { prepareSuiteDramaResource, prepareSuiteProjectReference } = await import("@/services/suite-resource-transfer");
const source = { ref: { ownerProduct: "drama", projectId: "film", workspaceId: "space_101" }, sourceUrl: "https://test.example/drama/projects/film" };
setActiveUserScope("101");
test("shared resource selection reads the same ID without adopting a second copy", async () => {
    const unbind = bindSuiteSourceContext("canonical", source as never);
    const calls: Array<{ url: string; body: any }> = [];
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? JSON.parse(config.data) : undefined;
        calls.push({ url: config.url!, body });
        return {
            config,
            headers: {},
            status: 200,
            statusText: "OK",
            data: {
                code: 0,
                data: { resource: { id: "r1", status: "ready", provider: "platform" } },
            },
        };
    };
    try {
        expect(await prepareSuiteDramaResource("film", "r1")).toBe("r1");
        expect(calls.map((x) => x.url)).toEqual(["/resources/r1"]);
    } finally {
        unbind();
    }
});
test("source-only project material gets a canonical business Asset before insertion", async () => {
    const unbind = bindSuiteSourceContext("canonical", source as never);
    const calls: string[] = [];
    apiClient.defaults.adapter = async (config) => {
        calls.push(config.url!);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { assets: [{ resourceId: "r1", assetId: "canonical-asset" }] } } };
    };
    try {
        const item = await prepareSuiteProjectReference("film", { id: "source-asset", title: "Source", mediaType: "image", storageKey: "resource:r1", category: "reference" } as never);
        expect(item.id).toBe("canonical-asset");
        expect(item.storageKey).toBe("resource:r1");
        expect(calls).toEqual(["/suite/canvas-assets"]);
    } finally {
        unbind();
    }
});
test("a missing or mismatched transfer is rejected before insertion", async () => {
    const unbind = bindSuiteSourceContext("canonical", source as never);
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { assets: [] } } });
    try {
        await expect(prepareSuiteProjectReference("film", { id: "source", title: "X", mediaType: "image", storageKey: "resource:r1" } as never)).rejects.toThrow();
    } finally {
        unbind();
    }
});
