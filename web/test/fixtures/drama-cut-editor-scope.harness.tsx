import { beforeEach, afterEach, afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import localforage from "localforage";
import type { EpisodeCut } from "../../src/lib/drama/episode-cut";
import type { DramaEpisodeDetail } from "../../src/services/api/drama";
const dom = new Window({ url: "http://localhost" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const stores = new Map<string, Map<string, unknown>>();
let delayKey = "",
    releaseRead: ((value: unknown) => void) | undefined;
localforage.createInstance = ((options: { storeName: string }) => {
    const data = new Map<string, unknown>();
    stores.set(options.storeName, data);
    return {
        getItem: async (key: string) => {
            if (options.storeName === "episode_cuts" && delayKey === key) {
                delayKey = "";
                return new Promise((resolve) => {
                    releaseRead = resolve;
                });
            }
            return data.get(key) ?? null;
        },
        setItem: async (key: string, value: unknown) => {
            data.set(key, value);
            return value;
        },
    } as LocalForage;
}) as typeof localforage.createInstance;
const { act, StrictMode } = await import("react");
const { createRoot } = await import("react-dom/client");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { useEpisodeCut } = await import("../../src/pages/projects/studio/use-episode-cut");
const { episodeCutStorageKey, legacyEpisodeCutStorageKey } = await import("../../src/services/drama-cut-media");
const detail = { episode: { id: "e", number: 1, durationMs: 1000, stage: "render" }, segments: [{ id: "s", index: 0, title: "片段", videoResourceId: "remote", videoStatus: "ready", videoDurationMs: 1000 }] } as unknown as DramaEpisodeDetail;
const makeCut = (caption: string): EpisodeCut => ({ clips: [{ id: "clip", asset: { id: "file", name: "file", origin: "file", durationMs: 1000 }, inMs: 0, outMs: 1000, volume: 1, caption }], music: null });
let editor: ReturnType<typeof useEpisodeCut>, host: HTMLDivElement, root: ReturnType<typeof createRoot>;
function Editor() {
    editor = useEpisodeCut("p", detail, "segments", false);
    return <output>{editor.cut.clips.map((item) => item.caption).join(",")}</output>;
}
beforeEach(() => {
    for (const data of stores.values()) data.clear();
    delayKey = "";
    releaseRead = undefined;
    setActiveUserScope("alice");
    useUserStore.setState({ user: { id: "alice" } as never, workspaceContext: { workspaceId: "a" } as never });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
});
afterAll(() => dom.happyDOM.abort());
const switchSpace = async (id: string) => act(async () => useUserStore.setState({ workspaceContext: { workspaceId: id } as never }));
test("legacy draft is advertised without loading its content until explicit recovery", async () => {
    const old = legacyEpisodeCutStorageKey("alice", "p", "e");
    stores.get("episode_cuts")!.set(old, makeCut("旧稿"));
    stores.get("episode_cut_files")!.set(`${old}:file`, new Blob(["video"]));
    await act(async () => root.render(<Editor />));
    expect(editor.legacyDraftAvailable).toBe(true);
    expect(host.textContent).not.toContain("旧稿");
    await act(async () => editor.restoreLegacyDraft());
    expect(host.textContent).toContain("旧稿");
    expect(editor.legacyDraftAvailable).toBe(false);
    expect(stores.get("episode_cuts")!.has(old)).toBe(true);
});
test("a delayed read from an earlier visit cannot replace the new current draft after A to B to A", async () => {
    const key = episodeCutStorageKey("alice", "a", "p", "e");
    delayKey = key;
    await act(async () => root.render(<Editor />));
    expect(releaseRead).toBeDefined();
    await switchSpace("b");
    stores.get("episode_cuts")!.set(key, makeCut("当前新稿"));
    await switchSpace("a");
    expect(host.textContent).toContain("当前新稿");
    await act(async () => releaseRead!(makeCut("迟到旧稿")));
    expect(host.textContent).toContain("当前新稿");
    expect(host.textContent).not.toContain("迟到旧稿");
});
test("an earlier editor callback is invalid even when the same workspace is selected again", async () => {
    const key = episodeCutStorageKey("alice", "a", "p", "e");
    stores.get("episode_cuts")!.set(key, makeCut("原文"));
    await act(async () => root.render(<Editor />));
    const oldChange = editor.change;
    await switchSpace("b");
    await switchSpace("a");
    expect(() => oldChange({ type: "caption", id: "clip", text: "旧回调" })).toThrow("剪辑稿位置已变化");
    await act(async () => editor.change({ type: "caption", id: "clip", text: "新编辑" }));
    expect(host.textContent).toContain("新编辑");
    expect((stores.get("episode_cuts")!.get(key) as EpisodeCut).clips[0].caption).toBe("新编辑");
});
test("StrictMode effect replay does not permanently invalidate the current cut editor", async () => {
    const key = episodeCutStorageKey("alice", "a", "p", "e");
    stores.get("episode_cuts")!.set(key, makeCut("原文"));
    await act(async () =>
        root.render(
            <StrictMode>
                <Editor />
            </StrictMode>,
        ),
    );
    expect(editor.ready).toBe(true);
    await act(async () => editor.change({ type: "caption", id: "clip", text: "Strict新稿" }));
    expect(host.textContent).toContain("Strict新稿");
});
