import { afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaEpisodeDetail } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.example.test/projects/project-a/e/episode-a?tab=final" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const stores = new Map<string, Map<string, unknown>>();
let metadataReadFailure = false;
const { default: localforage } = await import("localforage");
localforage.createInstance = ((options: { storeName: string }) => {
    const data = stores.get(options.storeName) ?? new Map<string, unknown>();
    stores.set(options.storeName, data);
    return {
        getItem: async (key: string) => {
            if (options.storeName === "episode_cut_exports" && metadataReadFailure) throw new Error("fixture storage unavailable");
            return data.get(key) ?? null;
        },
        setItem: async (key: string, value: unknown) => {
            data.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            data.delete(key);
        },
    };
}) as typeof localforage.createInstance;
localforage.getItem = async () => null;
localforage.setItem = async (_key, value) => value;
localforage.removeItem = async () => {};
mock.module("@/pages/projects/drama-shared", () => ({ useResourceMediaUrl: () => "", downloadResource: async () => {}, formatClock: () => "00:01", MediaThumb: () => null }));
mock.module("@/pages/projects/studio/asset-transfer", () => ({ JianyingDraftPanel: () => null }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { FinalView } = await import("@/pages/projects/studio/final-view");
const { apiClient, ApiError } = await import("@/services/api/request");
const { captureUserSession, setActiveUserScope } = await import("@/lib/user-scope");
const { dramaExportStorage } = await import("@/services/drama-export-session");
const { wholeClip } = await import("@/lib/drama/episode-cut");
const { useUserStore } = await import("@/stores/use-user-store");
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let originalAdapter = apiClient.defaults.adapter;
let serverDetail: DramaEpisodeDetail;
const calls: string[] = [];
const previewReads: string[] = [];
let previewFailure = "";
let savedCount = 0;
let originalCommandID = "";
let finalResponseBarrier: Promise<void> | null = null;
let currentUnavailable = false;
let finalFailureDetails: Record<string, unknown> | null = null;
const registrationCommands: string[] = [];
function selectWorkspace(workspaceId: string) {
    useUserStore.setState({ workspaceContext: { workspaceId } as NonNullable<ReturnType<typeof useUserStore.getState>["workspaceContext"]> });
}
const detail = () =>
    ({
        episode: { id: "episode-a", projectId: "project-a", title: "第一集", number: 1, stage: "render", revision: 7, finalResourceId: "old-final", finalStale: false, durationMs: 1000 },
        finalDurationMs: 1000,
        segments: [],
        shots: [],
        chapters: [],
        jobs: [],
    }) as unknown as DramaEpisodeDetail;

beforeEach(async () => {
    for (const data of stores.values()) data.clear();
    metadataReadFailure = false;
    finalResponseBarrier = null;
    currentUnavailable = false;
    finalFailureDetails = null;
    registrationCommands.length = 0;
    setActiveUserScope("export-fixture-user");
    selectWorkspace("workspace-a");
    calls.length = 0;
    previewReads.length = 0;
    previewFailure = "";
    savedCount = 0;
    serverDetail = detail();
    originalAdapter = apiClient.defaults.adapter;
    apiClient.defaults.adapter = async (config) => {
        if (config.method === "post" && config.url === "/resources/access") {
            const items = JSON.parse(config.data).map(({ resourceId, purpose, variant }: { resourceId: string; purpose: string; variant: string }) => {
                previewReads.push(`${resourceId}:${purpose}:${variant}`);
                if (previewFailure) return { error: { code: previewFailure === "materials_forbidden" ? 403 : 503, reason: previewFailure, msg: "preview" } };
                return { access: { url: `https://example.test/stream/${resourceId}`, actualVariant: "playback" } };
            });
            return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items } } };
        }
        calls.push(`${config.method} ${config.url}`);
        let data: unknown;
        if (config.url === "/dramas/project-a/episodes/episode-a") data = serverDetail;
        else if (config.url === "/resources/platform-uploads/original-upload")
            data = { id: "original-upload", upload: { protocol: "oceanway.materials.v2", upload_id: "platform-upload", state: "ready" }, resource: { id: "new-final", status: "ready", provider: "platform" } };
        else if (config.method === "put" && config.url === "/dramas/project-a/episodes/episode-a/final") {
            expect(JSON.parse(config.data)).toEqual({ commandId: originalCommandID, resourceId: "new-final", revision: 7 });
            registrationCommands.push(JSON.parse(config.data).commandId);
            if (finalFailureDetails) throw new ApiError("fixture deterministic rejection", { status: 409, details: finalFailureDetails });
            serverDetail = { ...serverDetail, episode: { ...serverDetail.episode, finalResourceId: "new-final", revision: 8, stage: "done" } };
            if (finalResponseBarrier) await finalResponseBarrier;
            data = {
                saved: true,
                episode: currentUnavailable ? undefined : serverDetail.episode,
                episodeRevision: 8,
                receipt: { objectId: "episode-a", revision: 8 },
                command: { commandId: originalCommandID, state: "applied" },
                supersededSinceApply: false,
                currentUnavailable,
            };
        } else throw new Error(`Unexpected request ${config.method} ${config.url}`);
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } };
    };
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    const context = { session: captureUserSession(), workspaceId: "workspace-a", projectId: "project-a", episodeId: "episode-a" };
    const cut = { clips: [wholeClip({ id: "source-video", origin: "episode" as const, name: "第一段", durationMs: 1000 }, "clip-a")], music: null };
    const output = await dramaExportStorage.create(context, { blob: new Blob(["fixture-video"], { type: "video/mp4" }), fileName: "第一集.mp4", revision: 7, durationMs: 1000, cut, aspectRatio: "9:16" });
    originalCommandID = output.record.registrationCommandId;
    await dramaExportStorage.update(context, output, { status: "uploading", uploadId: "original-upload", platformUploadId: "platform-upload" });
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    apiClient.defaults.adapter = originalAdapter;
});

async function render(inputDetail = detail()) {
    await act(async () => {
        root.render(
            <App>
                <FinalView
                    projectId="project-a"
                    title="作品"
                    detail={inputDetail}
                    aspectRatio="9:16"
                    onOpenStudio={() => {}}
                    onOpenSegment={() => {}}
                    onFinalSaved={() => {
                        savedCount++;
                    }}
                />
            </App>,
        );
    });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10));
    });
}
async function resume() {
    const button = [...host.querySelectorAll("button")].find((item) => item.textContent?.includes("恢复原上传并登记"));
    expect(button).toBeDefined();
    await act(async () => {
        button!.click();
        await new Promise((resolve) => setTimeout(resolve, 20));
    });
}

test("reopened native FinalView reads original upload then registers frozen revision once", async () => {
    await render();
    expect(host.textContent).toContain("可恢复上传");
    await resume();
    expect(savedCount).toBe(1);
    expect(host.textContent).toContain("已保存为本集成片");
    expect(calls.filter((path) => path.startsWith("post "))).toEqual([]);
    expect(calls.filter((path) => path.startsWith("put "))).toEqual(["put /dramas/project-a/episodes/episode-a/final"]);
    expect(calls).toContain("get /resources/platform-uploads/original-upload");
});

test("lost final response is recovered by reading same current resource without another write", async () => {
    serverDetail = { ...detail(), episode: { ...detail().episode, revision: 8, finalResourceId: "new-final", stage: "done" } };
    await render();
    await resume();
    expect(savedCount).toBe(1);
    expect(calls.every((path) => path.startsWith("get "))).toBe(true);
});

test("changed episode preserves download and refuses old export registration", async () => {
    serverDetail = { ...detail(), episode: { ...detail().episode, revision: 9, finalStale: true } };
    await render();
    await resume();
    expect(savedCount).toBe(0);
    expect(host.textContent).toContain("重新导出");
    expect(host.textContent).toContain("下载此导出");
    expect(calls.every((path) => path.startsWith("get "))).toBe(true);
});

test("missing blob can still recover a completed original upload", async () => {
    stores.get("episode_cut_files")!.clear();
    await render();
    expect(host.textContent).toContain("本机导出文件已缺失");
    expect(host.textContent).not.toContain("可恢复上传");
    await resume();
    expect(savedCount).toBe(1);
    expect(calls.filter((path) => path.startsWith("post "))).toEqual([]);
});

test("an export from an unfinished episode remains downloadable without allowing registration", async () => {
    serverDetail = { ...detail(), episode: { ...detail().episode, stage: "script" } };
    await render(serverDetail);
    expect(host.textContent).toContain("已保存本机导出");
    expect(host.textContent).toContain("本集视频尚未就绪");
    expect(host.textContent).toContain("下载此导出");
    const button = [...host.querySelectorAll("button")].find((item) => item.textContent?.includes("恢复原上传并登记"));
    expect(button?.disabled).toBe(true);
    expect(calls.every((path) => path.startsWith("get "))).toBe(true);
});

test("failed storage read blocks new exports until an explicit retry succeeds", async () => {
    metadataReadFailure = true;
    await render();
    expect(host.textContent).toContain("原导出尚未确认");
    const retry = [...host.querySelectorAll("button")].find((item) => item.textContent?.includes("重试读取原导出"));
    expect(retry).toBeDefined();
    for (const button of host.querySelectorAll("button")) if (button.textContent?.includes("导出") && button !== retry) expect(button.disabled).toBe(true);
    expect(calls.filter((path) => path.startsWith("put ") || path.startsWith("post "))).toEqual([]);
    metadataReadFailure = false;
    await act(async () => {
        retry!.click();
        await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expect(host.textContent).toContain("可恢复上传");
    expect(host.textContent).not.toContain("原导出尚未确认");
    await resume();
    expect(savedCount).toBe(1);
});

test("workspace switch hides the old export and blocks a delayed registration response", async () => {
    let release!: () => void;
    finalResponseBarrier = new Promise((resolve) => {
        release = resolve;
    });
    await render();
    await resume();
    expect(registrationCommands).toEqual([originalCommandID]);
    await act(async () => {
        selectWorkspace("workspace-b");
        await new Promise((resolve) => setTimeout(resolve, 10));
    });
    expect(host.textContent).not.toContain("可恢复上传");
    await act(async () => {
        release();
        await new Promise((resolve) => setTimeout(resolve, 10));
    });
    expect(savedCount).toBe(0);
    finalResponseBarrier = null;
    await act(async () => {
        selectWorkspace("workspace-a");
        await new Promise((resolve) => setTimeout(resolve, 10));
    });
    await resume();
    expect(registrationCommands).toEqual([originalCommandID, originalCommandID]);
    expect(savedCount).toBe(1);
});

test("applied final with unavailable current object retains original downloadable output", async () => {
    currentUnavailable = true;
    await render();
    await resume();
    expect(host.textContent).toContain("下载此导出");
    expect(host.textContent).not.toContain("已保存为本集成片");
    const record = [...stores.get("episode_cut_exports")!.values()][0] as { status: string; registrationCommandId: string };
    expect(record.status).toBe("registered");
    expect(record.registrationCommandId).toBe(originalCommandID);
    currentUnavailable = false;
    await resume();
    expect(registrationCommands).toEqual([originalCommandID, originalCommandID]);
    expect(host.textContent).toContain("已保存为本集成片");
});

test("only the original final command rejection can invalidate registration", async () => {
    finalFailureDetails = { admitted: false, commandState: "rejected", commandId: "another-command", operation: "episode.final" };
    await render();
    await resume();
    const read = () => [...stores.get("episode_cut_exports")!.values()][0] as { status: string };
    expect(read().status).toBe("registering");
    finalFailureDetails = { ...finalFailureDetails, commandId: originalCommandID };
    await resume();
    expect(read().status).toBe("conflict");
    expect(host.textContent).toContain("下载此导出");
});

test("new final waits for its authorized playback without requesting a file or reloading", async () => {
    previewFailure = "materials_variant_not_ready";
    await render({ ...detail(), episode: { ...detail().episode, finalResourceId: "pending-video", stage: "done" } });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120));
    });
    expect(previewReads).toEqual(["pending-video:display:playback"]);
    expect(host.querySelector("video.cut-original-preview")).toBeNull();
    previewFailure = "";
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 2250));
    });
    expect(host.querySelector("video.cut-original-preview")?.getAttribute("src")).toBe("https://example.test/stream/pending-video");
    expect(previewReads).toEqual(Array(2).fill("pending-video:display:playback"));
    expect(calls.every((path) => path.startsWith("get "))).toBe(true);
});

test("final playback treats permission denial as terminal and never falls back to the original", async () => {
    previewFailure = "materials_forbidden";
    await render({ ...detail(), episode: { ...detail().episode, finalResourceId: "private-video", stage: "done" } });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 2200));
    });
    expect(previewReads).toEqual(["private-video:display:playback"]);
    expect(host.querySelector("video.cut-original-preview")).toBeNull();
    expect(host.textContent).toContain("无法播放");
});

test("switching episodes cancels the previous pending playback", async () => {
    previewFailure = "materials_variant_not_ready";
    await render({ ...detail(), episode: { ...detail().episode, finalResourceId: "previous-episode-final", stage: "done" } });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120));
    });
    previewFailure = "";
    await render({ ...detail(), episode: { ...detail().episode, id: "next-episode", finalResourceId: "next-episode-final", stage: "done" } });
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 2200));
    });
    expect(previewReads).toEqual(["previous-episode-final:display:playback", "next-episode-final:display:playback"]);
    expect(host.querySelector("video.cut-original-preview")?.getAttribute("src")).toBe("https://example.test/stream/next-episode-final");
});
