import { afterEach, beforeEach, expect, test } from "bun:test";
import { createDramaExportStorage, assertDramaExportCanRegister, assertDramaExportMatchesDraft, dramaExportAlreadyRegistered, type DramaExportContext } from "../src/services/drama-export-session";
import { captureUserSession, getActiveUserScope, setActiveUserScope } from "../src/lib/user-scope";
import { wholeClip, type EpisodeCut } from "../src/lib/drama/episode-cut";
import { useUserStore } from "../src/stores/use-user-store";

const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const originalScope = getActiveUserScope();
beforeEach(() => {
    Object.defineProperty(globalThis, "window", { configurable: true, value: { localStorage: { setItem() {} } } });
    setActiveUserScope("export-user-a");
    useUserStore.setState({ workspaceContext: { workspaceId: "workspace-a" } as NonNullable<ReturnType<typeof useUserStore.getState>["workspaceContext"]> });
});
afterEach(() => {
    setActiveUserScope(originalScope);
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else Reflect.deleteProperty(globalThis, "window");
});

function memoryStore() {
    const entries = new Map<string, unknown>();
    return {
        entries,
        getItem: async <T>(key: string) => (entries.get(key) as T) ?? null,
        setItem: async <T>(key: string, value: T) => {
            entries.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            entries.delete(key);
        },
    };
}
function fixture() {
    const stores = { metadata: memoryStore(), files: memoryStore() };
    const context: DramaExportContext = { session: captureUserSession(), workspaceId: "workspace-a", projectId: "drama-a", episodeId: "episode-a" };
    const cut: EpisodeCut = { clips: [wholeClip({ id: "resource-video", origin: "episode", name: "片段1", durationMs: 1000 }, "clip-a")], music: null };
    const input = { blob: new Blob([new Uint8Array([0, 0, 0, 24, 102, 116, 121, 112])], { type: "video/mp4" }), fileName: "一集.mp4", revision: 7, durationMs: 1000, cut, aspectRatio: "9:16" };
    return { stores, context, input, storage: createDramaExportStorage(stores) };
}

test("reopened export keeps original bytes, frozen input and upload identity", async () => {
    const { stores, storage, context, input } = fixture();
    const output = await storage.create(context, input);
    expect(output.persistent).toBe(true);
    expect(output.record.sourceResourceIds).toEqual(["resource-video"]);
    await storage.update(context, output, { status: "uploading", uploadId: "host-upload-a", platformUploadId: "upload-a" });
    const reopened = await createDramaExportStorage(stores).load(context);
    expect(reopened?.record.revision).toBe(7);
    expect(reopened?.record.uploadKey).toBe(output.record.uploadKey);
    expect(reopened?.record.registrationCommandId).toBe(output.record.registrationCommandId);
    expect(reopened?.record.cutDigest).toBe(output.record.cutDigest);
    expect(reopened?.record.uploadId).toBe("host-upload-a");
    expect(await reopened!.blob!.arrayBuffer()).toEqual(await input.blob.arrayBuffer());
    expect(JSON.stringify(reopened!.record)).not.toContain("https:");
    expect(JSON.stringify(reopened!.record)).not.toContain("sourceText");
});

test("workspace changes isolate exports and reject delayed receipt writes", async () => {
    const { stores, storage, context, input } = fixture();
    const output = await storage.create(context, input);
    useUserStore.setState({ workspaceContext: { workspaceId: "workspace-b" } as NonNullable<ReturnType<typeof useUserStore.getState>["workspaceContext"]> });
    await expect(storage.update(context, output, { resourceId: "wrong-space-result" })).rejects.toThrow("付款空间已切换");
    const other = { ...context, workspaceId: "workspace-b" };
    expect(await storage.load(other)).toBeNull();
    const created = await storage.create(other, input);
    expect(created.record.blobKey).not.toBe(output.record.blobKey);
    useUserStore.setState({ workspaceContext: { workspaceId: "workspace-a" } as NonNullable<ReturnType<typeof useUserStore.getState>["workspaceContext"]> });
    const recovered = await createDramaExportStorage(stores).load(context);
    expect(recovered?.record.id).toBe(output.record.id);
    expect(recovered?.record.resourceId).toBeUndefined();
});

test("legacy exports without workspace identity stay preserved and are not rebound", async () => {
    const { stores, storage, context, input } = fixture();
    const legacyKey = JSON.stringify([context.session.scope, context.projectId, context.episodeId]);
    stores.metadata.entries.set(legacyKey, { version: 1, resourceId: "legacy-resource" });
    expect(await storage.load(context)).toBeNull();
    await storage.create(context, input);
    expect(stores.metadata.entries.get(legacyKey)).toEqual({ version: 1, resourceId: "legacy-resource" });
});

test("file or metadata quota failure never advertises a recoverable output", async () => {
    for (const target of ["files", "metadata"] as const) {
        const { stores, context, input } = fixture();
        stores[target].setItem = async () => {
            throw new DOMException("quota", "QuotaExceededError");
        };
        const output = await createDramaExportStorage(stores).create(context, input);
        expect(output.persistent).toBe(false);
        expect(output.blob).toBe(input.blob);
        expect(output.warning).toContain("当前页");
        expect(stores.metadata.entries.size).toBe(0);
        expect(stores.files.entries.size).toBe(0);
    }
});

test("missing local blob preserves the original receipt but cannot masquerade as a file", async () => {
    const { stores, storage, context, input } = fixture();
    const output = await storage.create(context, input);
    await storage.update(context, output, { status: "uploaded", uploadId: "local-a", platformUploadId: "platform-a", resourceId: "saved-resource" });
    stores.files.entries.clear();
    const reopened = await storage.load(context);
    expect(reopened?.blob).toBeNull();
    expect(reopened?.record.resourceId).toBe("saved-resource");
    expect(reopened?.warning).toContain("缺失");
});

test("account changes reject late writes and isolate same project IDs", async () => {
    const { stores, storage, context, input } = fixture();
    const output = await storage.create(context, input);
    setActiveUserScope("export-user-b");
    await expect(storage.update(context, output, { status: "uploaded", resourceId: "late-resource" })).rejects.toThrow("账号已切换");
    expect(await storage.load({ ...context, session: captureUserSession() })).toBeNull();
    setActiveUserScope("export-user-a");
    const original = await createDramaExportStorage(stores).load({ ...context, session: captureUserSession() });
    expect(original?.record.resourceId).toBeUndefined();
    expect(original?.record.uploadKey).toBe(output.record.uploadKey);
});

test("late upload receipt cannot overwrite a newer export or frozen source version", async () => {
    const { storage, context, input } = fixture();
    const old = await storage.create(context, input);
    const current = await storage.create(context, { ...input, revision: 8 });
    await expect(storage.update(context, old, { resourceId: "old-resource" })).rejects.toThrow("新的导出");
    const reopened = await storage.load(context);
    expect(reopened?.record.id).toBe(current.record.id);
    expect(reopened?.record.revision).toBe(8);
    expect(reopened?.record.resourceId).toBeUndefined();
});

test("late lower stage updates preserve registered and superseded states", async () => {
    const { storage, context, input } = fixture();
    const output = await storage.create(context, input);
    await storage.update(context, output, { resourceId: "ready-resource", status: "registered" });
    const late = await storage.update(context, output, { status: "uploading" });
    expect(late.record.status).toBe("registered");
    await storage.update(context, late, { status: "superseded" });
    expect((await storage.update(context, late, { status: "uploaded" })).record.status).toBe("superseded");
    await expect(storage.update(context, late, { resourceId: "wrong-resource" })).rejects.toThrow("与当前记录不一致");
});

test("unknown final registration reads the same resource; a genuine revision conflict needs a new export", async () => {
    const { storage, context, input } = fixture();
    const output = await storage.create(context, input);
    const uploaded = await storage.update(context, output, { resourceId: "resource-final", status: "registering" });
    const success = { revision: 8, finalResourceId: "resource-final", finalStale: false, stage: "done" };
    expect(dramaExportAlreadyRegistered(uploaded.record, success)).toBe(true);
    expect(() => assertDramaExportCanRegister(uploaded.record, success)).not.toThrow();
    expect(() => assertDramaExportCanRegister(uploaded.record, { ...success, finalStale: true })).toThrow("重新导出");
    expect(() => assertDramaExportCanRegister(uploaded.record, { ...success, finalResourceId: "other-result" })).toThrow("重新导出");
    expect(() => assertDramaExportCanRegister(uploaded.record, { revision: 7, stage: "render" })).not.toThrow();
});

test("receipt persistence failure retains the previous resumable upload key", async () => {
    const { stores, storage, context, input } = fixture();
    const output = await storage.create(context, input);
    stores.metadata.setItem = async () => {
        throw new Error("storage unavailable");
    };
    await expect(storage.update(context, output, { status: "uploaded", resourceId: "already-uploaded" })).rejects.toThrow("storage unavailable");
    const reopened = await storage.load(context);
    expect(reopened?.record.uploadKey).toBe(output.record.uploadKey);
    expect(reopened?.record.status).toBe("ready");
    expect(reopened?.blob).toBeInstanceOf(Blob);
});

test("persisted cut edits invalidate old output even if the superseded receipt could not be saved", async () => {
    const { storage, context, input } = fixture();
    const output = await storage.create(context, input);
    expect(() => assertDramaExportMatchesDraft(output.record, input.cut, "9:16")).not.toThrow();
    const changed = { ...input.cut, clips: input.cut.clips.map((clip) => ({ ...clip, volume: 0.5 })) };
    expect(() => assertDramaExportMatchesDraft(output.record, changed, "9:16")).toThrow("剪辑稿已修改");
    expect(() => assertDramaExportMatchesDraft(output.record, input.cut, "16:9")).toThrow();
    const storyboard = await storage.create(context, { ...input, basis: "storyboard" });
    expect(() => assertDramaExportMatchesDraft(storyboard.record, changed, "9:16")).not.toThrow();
});
