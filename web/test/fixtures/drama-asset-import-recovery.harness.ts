import { beforeEach, afterEach, expect, mock, test } from "bun:test";
import { zipSync, strToU8 } from "fflate";
import localforage from "localforage";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://studio.example.test" });
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
Object.defineProperty(globalThis, "document", { configurable: true, value: dom.document });

const stores = new Map<string, Map<string, unknown>>();
let storageFailure = false;
let failCheckpointAfterWrite = false;
localforage.createInstance = ((options: { storeName: string }) => {
    const data = new Map<string, unknown>();
    stores.set(options.storeName, data);
    return {
        async getItem(key: string) {
            return structuredClone(data.get(key) ?? null);
        },
        async setItem(key: string, value: unknown) {
            if (storageFailure) throw new Error("quota");
            if (options.storeName === "drama_asset_imports" && failCheckpointAfterWrite && effects > 0) {
                failCheckpointAfterWrite = false;
                throw new Error("checkpoint quota");
            }
            data.set(key, structuredClone(value));
            return value;
        },
        async removeItem(key: string) {
            data.delete(key);
        },
    };
}) as typeof localforage.createInstance;
let uploads = 0;
mock.module("@/services/api/resources", () => ({
    uploadResourceFile: async (_blob: Blob, _kind: string, meta: { onCheckpoint?: (r: { id: string; uploadId: string }) => Promise<void> }) => {
        uploads++;
        await meta.onCheckpoint?.({ id: "upload-original", uploadId: "platform-original" });
        return { id: "resource-original", status: "ready", provider: "platform" };
    },
}));
mock.module("@/services/api/platform-materials", () => ({ getPlatformUploadReceipt: async () => ({ resource: { id: "resource-original", status: "ready", provider: "platform" } }) }));
const { useUserStore } = await import("@/stores/use-user-store");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { apiClient, ApiError } = await import("@/services/api/request");
const { openDramaAssetPackage, planDramaAssetImport, applyDramaAssetImport, DRAMA_ASSET_PACKAGE_FORMAT } = await import("@/services/drama-asset-import");
const originalAdapter = apiClient.defaults.adapter;
let castRevision = 1,
    episodeRevision = 1,
    segmentRevision = 1,
    effects = 0,
    loseReply = false;
let castAppearance = "旧外貌",
    castImage = "",
    currentProjectionUnavailable = false;
const commands = new Map<string, unknown>();
const writes: Array<{ path: string; body: Record<string, unknown> }> = [];
const options = { castImages: true, castText: true, segmentPrompts: false, shotPrompts: false };
function select(workspaceId: string) {
    useUserStore.setState({ workspaceContext: { workspaceId } as NonNullable<ReturnType<typeof useUserStore.getState>["workspaceContext"]> });
}
beforeEach(() => {
    for (const data of stores.values()) data.clear();
    commands.clear();
    writes.length = 0;
    uploads = 0;
    effects = 0;
    castRevision = 1;
    episodeRevision = 1;
    segmentRevision = 1;
    storageFailure = false;
    loseReply = false;
    failCheckpointAfterWrite = false;
    castAppearance = "旧外貌";
    castImage = "";
    currentProjectionUnavailable = false;
    setActiveUserScope("zip-user");
    select("personal-a");
    useUserStore.setState({
        platformIdentity: true,
        user: { id: "zip-user", username: "fixture", displayName: "fixture", status: "active" },
        features: {
            ...useUserStore.getState().features,
            dramaEditor: {
                contractVersion: 1,
                versionedEdits: false,
                commandReceipts: false,
                actionPreview: false,
                scopedDispatch: false,
                budgetedPromptRewrite: false,
                budgetedCanvasGeneration: false,
                commandOperations: ["cast.image.set", "cast.edit", "shot.edit", "segment.edit"],
                scopedOperations: [],
            },
        },
    });
    apiClient.defaults.adapter = async (config) => {
        const path = config.url || "";
        let data: unknown;
        if (config.method === "get") {
            if (path.endsWith("/cast")) data = { cast: [{ id: "cast-a", kind: "character", name: "角色", appearance: castAppearance, imageResourceId: castImage, description: "", category: "", revision: castRevision }] };
            else if (path.endsWith("/episodes/e"))
                data = { episode: { id: "e", revision: episodeRevision }, shots: [{ id: "shot-a", segmentIndex: 0, imagePrompt: "", videoPrompt: "" }], segments: [{ id: "seg-a", index: 0, revision: segmentRevision, videoPrompt: "旧稿" }] };
            else
                data = {
                    project: { id: "p" },
                    production: { status: "waiting", stage: "produce", settings: {}, nextAction: { action: "storyboards", reason: "准备分镜", nextEpisodeId: "e" } },
                    episodes: [{ id: "e", number: 1, stats: {}, nextAction: { action: "storyboards", reason: "准备分镜" } }],
                    jobCounts: {},
                    inbox: [],
                    workflow: {
                        phase: "prompts",
                        phaseLabel: "分镜与提示词",
                        primaryAction: { action: "storyboards", reason: "准备分镜", nextEpisodeId: "e" },
                        progress: 25,
                        totalEpisodes: 1,
                        completedEpisodes: 0,
                        runningJobs: 0,
                        queuedJobs: 0,
                        failedItems: 0,
                        steps: ["assets", "prompts", "media", "final"].map((key) => ({ key, done: key === "assets" ? 1 : 0, total: 1 })),
                    },
                    inboxRetryCounts: { images: 0, videos: 0 },
                    inboxCount: 0,
                    inboxFailureCount: 0,
                };
        } else {
            const body = JSON.parse(config.data);
            writes.push({ path, body });
            const commandId = body.commandId;
            if (commands.has(commandId)) data = commands.get(commandId);
            else {
                const operation = path.endsWith("/image") ? "cast.image.set" : path.includes("/cast/") ? "cast.edit" : path.includes("/shots/") ? "shot.edit" : "segment.edit";
                const expected = operation.startsWith("cast") ? body.expectedRevision : operation === "shot.edit" ? body.expectedSegmentRevision : body.expectedRevision;
                const current = operation.startsWith("cast") ? castRevision : segmentRevision;
                if (expected !== current) throw new ApiError("版本冲突", { status: 409, reason: "drama_revision_conflict", details: { admitted: false, commandState: "rejected", commandId, operation } });
                effects++;
                if (operation === "cast.image.set") castImage = body.resourceId;
                if (operation === "cast.edit") {
                    castAppearance = body.appearance;
                    segmentRevision++;
                    episodeRevision++;
                }
                if (operation.startsWith("cast")) castRevision++;
                else {
                    segmentRevision++;
                    episodeRevision++;
                }
                data = {
                    saved: true,
                    supersededSinceApply: false,
                    currentUnavailable: currentProjectionUnavailable,
                    receipt: { objectId: operation.startsWith("cast") ? "cast-a" : "shot-a", revision: castRevision, ...(!operation.startsWith("cast") ? { episodeId: "e", episodeRevision, segmentId: "seg-a", segmentRevision } : {}) },
                    command: { commandId, operation, state: "applied" },
                };
                commands.set(commandId, data);
                if (loseReply) {
                    loseReply = false;
                    throw new Error("response lost");
                }
            }
        }
        return { data: { code: 0, data, msg: "ok" }, status: 200, statusText: "OK", headers: {}, config };
    };
});
afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
});
async function pkg() {
    const manifest = {
        format: DRAMA_ASSET_PACKAGE_FORMAT,
        version: 1,
        drama: { name: "合成", aspectRatio: "9:16" },
        includes: { media: true, prompts: true },
        cast: [{ kind: "character", name: "角色", appearance: "新外貌", image: "root/role.png" }],
        episodes: [{ number: 1, shots: [{ position: 0, segmentIndex: 0, imagePrompt: "新镜头" }], segments: [{ index: 0, videoPrompt: "新段稿" }] }],
    };
    return openDramaAssetPackage(new Blob([zipSync({ "root/资产清单.json": strToU8(JSON.stringify(manifest)), "root/role.png": new Uint8Array([1, 2, 3]) })]));
}
test("one import advances only its own cast revision and replays without extra upload or effect", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    expect(writes.length).toBe(0);
    expect(uploads).toBe(0);
    expect((await applyDramaAssetImport("p", archive, plan)).failed).toEqual([]);
    expect(writes.map((x) => x.body.expectedRevision)).toEqual([1, 2]);
    expect(effects).toBe(2);
    expect(uploads).toBe(1);
    await applyDramaAssetImport("p", archive, plan);
    expect(effects).toBe(2);
    expect(uploads).toBe(1);
});
test("lost mutation response reopens the frozen plan and recovers original resource and command", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    loseReply = true;
    const first = await applyDramaAssetImport("p", archive, plan);
    expect(first.failed.length).toBeGreaterThan(0);
    const reopened = await planDramaAssetImport("p", await pkg(), options);
    expect(reopened.id).toBe(plan.id);
    expect(reopened.resumed).toBe(true);
    await applyDramaAssetImport("p", archive, reopened);
    expect(writes.filter((x) => x.path.endsWith("/image")).map((x) => x.body.commandId)).toEqual([writes[0].body.commandId, writes[0].body.commandId]);
    expect(uploads).toBe(1);
});
test("stale object refuses overwrite; a fresh confirmed plan reuses the uploaded resource", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    castRevision = 5;
    expect((await applyDramaAssetImport("p", archive, plan)).failed).toHaveLength(2);
    expect(effects).toBe(0);
    const next = await planDramaAssetImport("p", archive, options);
    expect(next.id).not.toBe(plan.id);
    expect((await applyDramaAssetImport("p", archive, next)).failed).toEqual([]);
    expect(uploads).toBe(1);
    expect(effects).toBe(2);
});
test("shot then segment import uses its committed segment version without re-reading a new baseline", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, { castImages: false, castText: false, segmentPrompts: true, shotPrompts: true });
    expect((await applyDramaAssetImport("p", archive, plan)).failed).toEqual([]);
    expect(writes[0].body.expectedSegmentRevision).toBe(1);
    expect(writes[1].body.expectedRevision).toBe(2);
    expect(effects).toBe(2);
});
test("storage failure or payment workspace change prevents all uploads and writes", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    storageFailure = true;
    await expect(applyDramaAssetImport("p", archive, plan)).rejects.toThrow("quota");
    storageFailure = false;
    select("other");
    await expect(applyDramaAssetImport("p", archive, plan)).rejects.toThrow("身份");
    expect(uploads).toBe(0);
    expect(writes).toEqual([]);
});

test("a failed post-write checkpoint stops dependent writes and recovers the original command", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    failCheckpointAfterWrite = true;
    await expect(applyDramaAssetImport("p", archive, plan)).rejects.toThrow("导入已停止");
    expect(effects).toBe(1);
    expect(writes).toHaveLength(1);
    const resumed = await planDramaAssetImport("p", archive, options);
    const result = await applyDramaAssetImport("p", archive, resumed);
    expect(result.failed).toEqual([]);
    expect(result.succeeded).toBe(2);
    expect(uploads).toBe(1);
    expect(effects).toBe(2);
    expect(writes[0].body.commandId).toBe(writes[1].body.commandId);
});

test("mixed asset and prompt import explicitly reconfirms prompt versions after asset changes", async () => {
    const all = { castImages: true, castText: true, shotPrompts: true, segmentPrompts: true };
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, all);
    expect(plan.deferredPrompts).toBe(true);
    const first = await applyDramaAssetImport("p", archive, plan);
    expect(first.succeeded).toBe(2);
    expect(first.failed).toEqual([]);
    expect(first.remaining).toBe(2);
    expect(writes.some((item) => item.path.includes("/shots/") || item.path.includes("/segments/"))).toBe(false);
    const confirmed = await planDramaAssetImport("p", archive, all);
    expect(confirmed.deferredPrompts).toBe(false);
    const second = await applyDramaAssetImport("p", archive, confirmed);
    expect(second.failed).toEqual([]);
    expect(second.remaining).toBe(0);
    expect(uploads).toBe(1);
    expect(effects).toBe(4);
});

test("an applied write with unreadable current data is counted once and leaves followups for review", async () => {
    const archive = await pkg(),
        plan = await planDramaAssetImport("p", archive, options);
    currentProjectionUnavailable = true;
    const result = await applyDramaAssetImport("p", archive, plan);
    expect(result.succeeded).toBe(1);
    expect(result.failed).toEqual([]);
    expect(result.reviewNeeded).toHaveLength(1);
    expect(result.remaining).toBe(1);
    expect(effects).toBe(1);
});
