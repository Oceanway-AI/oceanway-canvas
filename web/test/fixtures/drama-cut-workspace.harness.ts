import { beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import localforage from "localforage";
import type { EpisodeCut, CutAsset } from "../../src/lib/drama/episode-cut";
const dom = new Window({ url: "http://localhost" });
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
const stores = new Map<string, Map<string, unknown>>();
let failMetadata = false;
let pauseWrite: (() => Promise<void>) | undefined;
localforage.createInstance = ((options: { storeName: string }) => {
    const data = new Map<string, unknown>();
    stores.set(options.storeName, data);
    return {
        getItem: async (key: string) => data.get(key) ?? null,
        setItem: async (key: string, value: unknown) => {
            if (options.storeName === "episode_cuts") {
                if (pauseWrite) await pauseWrite();
                if (failMetadata) throw new Error("metadata quota");
            }
            data.set(key, value);
            return value;
        },
    } as LocalForage;
}) as typeof localforage.createInstance;
const svc = await import("../../src/services/drama-cut-media");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { useUserStore } = await import("../../src/stores/use-user-store");
const drafts = stores.get("episode_cuts")!,
    files = stores.get("episode_cut_files")!;
const asset = (id: string): CutAsset => ({ id, name: id, origin: "file", durationMs: 1000 });
const cut: EpisodeCut = {
    clips: [{ id: "clip", asset: asset("video"), inMs: 0, outMs: 1000, volume: 1, caption: "old" }],
    music: { asset: asset("music"), startMs: 0, volume: 1 },
    audioLayers: [{ id: "voice-layer", role: "voice", asset: asset("voice"), startMs: 0, volume: 1 }],
    overlay: { asset: asset("overlay"), startMs: 0, durationMs: 1000, corner: "tl", scale: 0.3 },
};
const oldKey = svc.legacyEpisodeCutStorageKey("alice", "p", "e"),
    key = svc.episodeCutStorageKey("alice", "personal", "p", "e");
beforeEach(() => {
    drafts.clear();
    files.clear();
    failMetadata = false;
    pauseWrite = undefined;
    setActiveUserScope("alice");
    useUserStore.setState({ workspaceContext: { workspaceId: "personal" } as never });
    drafts.set(oldKey, cut);
    for (const id of ["video", "music", "voice", "overlay"]) files.set(`${oldKey}:${id}`, new Blob([id]));
});
test("new workspace storage does not automatically adopt an unscoped legacy cut", async () => {
    expect(await svc.readCutDraft(key)).toBeNull();
    expect(await svc.readCutDraft(oldKey)).toEqual(cut);
    expect(key).not.toBe(svc.episodeCutStorageKey("alice", "team", "p", "e"));
    expect(drafts.size).toBe(1);
});
test("explicit recovery copies video music voice and overlay under the same asset IDs and retains originals", async () => {
    const result = await svc.restoreLegacyCutDraft(oldKey, key, cut, () => {});
    expect(result).toEqual(cut);
    expect(await svc.readCutDraft(oldKey)).toEqual(cut);
    expect(await svc.readCutDraft(key)).toEqual(cut);
    for (const id of ["video", "music", "voice", "overlay"]) {
        expect(await (files.get(`${key}:${id}`) as Blob).text()).toBe(id);
        expect(await (files.get(`${oldKey}:${id}`) as Blob).text()).toBe(id);
    }
});
test("missing source file never publishes a partial migrated draft", async () => {
    files.delete(`${oldKey}:voice`);
    await expect(svc.restoreLegacyCutDraft(oldKey, key, cut, () => {})).rejects.toThrow("旧稿缺少本机素材");
    expect(await svc.readCutDraft(key)).toBeNull();
    expect(await svc.readCutDraft(oldKey)).toEqual(cut);
    files.set(`${oldKey}:voice`, new Blob(["voice"]));
    await svc.restoreLegacyCutDraft(oldKey, key, cut, () => {});
    expect(await svc.readCutDraft(key)).toEqual(cut);
});
test("metadata failure keeps original files and retries identical IDs without overwriting an existing new draft", async () => {
    failMetadata = true;
    await expect(svc.restoreLegacyCutDraft(oldKey, key, cut, () => {})).rejects.toThrow("metadata quota");
    expect(await svc.readCutDraft(key)).toBeNull();
    expect(files.size).toBe(8);
    failMetadata = false;
    await svc.restoreLegacyCutDraft(oldKey, key, cut, () => {});
    expect(files.size).toBe(8);
    await expect(svc.restoreLegacyCutDraft(oldKey, key, cut, () => {})).rejects.toThrow("已有剪辑稿");
    expect(await svc.readCutDraft(oldKey)).toEqual(cut);
});
test("queued save generation guards prevent a late old editor from overwriting after switching away and back", async () => {
    let generation = 0,
        release: (() => void) | undefined;
    pauseWrite = () =>
        new Promise<void>((resolve) => {
            release = resolve;
        });
    const originalGuard = () => {
        if (generation !== 0) throw new DOMException("old editor", "AbortError");
    };
    const first = svc.writeCutDraft(key, { ...cut, music: null }, originalGuard).catch((error) => error);
    await new Promise((resolve) => setTimeout(resolve, 0));
    const second = svc.writeCutDraft(key, { clips: [], music: null }, originalGuard).catch((error) => error);
    generation = 2;
    pauseWrite = undefined;
    release!();
    expect(await first).toBeInstanceOf(DOMException);
    expect(await second).toBeInstanceOf(DOMException);
    await svc.writeCutDraft(key, cut, () => {
        if (generation !== 2) throw new Error("bad generation");
    });
    expect(await svc.readCutDraft(key)).toEqual(cut);
});
test("workspace change blocks legacy recovery and scoped reads without deleting the old draft", async () => {
    useUserStore.setState({ workspaceContext: { workspaceId: "team" } as never });
    await expect(svc.restoreLegacyCutDraft(oldKey, key, cut, () => {})).rejects.toThrow("付款空间已切换");
    await expect(svc.readCutDraft(key)).rejects.toThrow("付款空间已切换");
    expect(drafts.get(oldKey)).toEqual(cut);
    expect(drafts.has(key)).toBe(false);
});
