import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaEpisodeDetail, DramaEpisodeRow, DramaSummary } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.test/projects/work" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLDivElement: dom.HTMLDivElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const localforage = (await import("localforage")).default;
localforage.createInstance = () => ({ getItem: async () => null, setItem: async (_key: string, value: unknown) => value, removeItem: async () => {}, iterate: async () => {} }) as unknown as LocalForage;
localforage.getItem = async () => null;
localforage.setItem = async (_key, value) => value;
const episode = (id: string, number: number, stage: DramaEpisodeRow["stage"]): DramaEpisodeRow => ({
    id,
    number,
    title: `第${number}集`,
    synopsis: "合成分集",
    stage,
    sourceFormat: "script",
    shotCount: 0,
    durationMs: 0,
    approved: true,
    mediaReleased: false,
    awaitingMedia: false,
    nextAction: { action: "wait", reason: "正在等待本集任务", requiresConfirmation: false, recoverableCount: 0, failedCount: 0, awaitingMediaCount: 0 },
    assetReadiness: { ready: true, total: 0, readyCount: 0, missing: [] },
    finalStale: false,
    error: "",
    revision: 1,
    updatedAt: "",
    stats: { segments: 0, promptReady: 0, videoReady: 0, videoGenerated: 0, failed: 0 },
});
let summary: DramaSummary;
let episodeReads: string[];
let loadingDetail: boolean;
let detailReadiness: DramaEpisodeRow["assetReadiness"];
const castById = new Map();
let episodeShots: DramaEpisodeDetail["shots"] = [];
const detailFor = (row: DramaEpisodeRow) => ({ episode: { ...row, projectId: "work", chapterIdsJson: "[]" }, assetReadiness: row.assetReadiness, shots: episodeShots, segments: [], chapters: [], jobs: [] }) as unknown as DramaEpisodeDetail;
const { dramaKeys } = await import("@/lib/drama/drama-query-keys");
mock.module("@/pages/projects/studio/use-studio", () => ({
    dramaKeys,
    isTypingTarget: () => false,
    useDramaSummary: () => ({ data: summary, isLoading: false, isError: false, refetch: async () => {} }),
    useDramaEpisode: (_project: string, row?: DramaEpisodeRow) => {
        if (row) episodeReads.push(row.id);
        return { isLoading: loadingDetail, data: row && !loadingDetail ? { ...detailFor(row), assetReadiness: detailReadiness ?? row.assetReadiness } : undefined };
    },
    useDramaCast: () => ({ cast: [...castById.values()], byId: castById, isLoading: false, isError: false }),
    useDramaInvalidate: () => async () => {},
    useOpenDramaCanvas: () => ({ open: async () => {}, opening: null }),
}));
mock.module("@/pages/projects/studio/panels", () => ({ CastPanel: () => <div>资产内容</div>, SettingsPanel: () => null }));
mock.module("@/pages/projects/studio/studio-model-menu", () => ({ StudioModelMenu: () => null }));
mock.module("@/pages/projects/studio/queue-bar", () => ({ QueueBar: () => null }));
mock.module("@/pages/projects/studio/episode-source", () => ({ AddEpisodeModal: () => null, SourceEditModal: () => null }));
mock.module("@/pages/projects/studio/episode-delete-modal", () => ({ EpisodeDeleteModal: () => null }));
mock.module("@/pages/projects/studio/episode-rail", () => ({ EpisodeRail: () => null }));
mock.module("@/pages/projects/studio/project-script", () => ({ ProjectScript: () => <section aria-label="作品剧本">剧本内容</section> }));
mock.module("@/pages/projects/studio/final-view", () => ({ FinalView: ({ onOpenStudio }: { onOpenStudio: () => void }) => <button onClick={onOpenStudio}>返回本集制片台</button> }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { createMemoryRouter, RouterProvider } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App } = await import("antd");
const { apiClient } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { useGlobalAgentStore } = await import("@/stores/use-global-agent-store");
const { default: DramaStudioPage } = await import("@/pages/projects/detail");
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>, router: ReturnType<typeof createMemoryRouter>;
let writes: string[];
beforeEach(() => {
    writes = [];
    castById.clear();
    episodeReads = [];
    episodeShots = [];
    loadingDetail = false;
    detailReadiness = undefined;
    setActiveUserScope("nav-fixture");
    useUserStore.setState({ user: { id: "nav-fixture" } as never, platformIdentity: false, workspaceContext: null });
    summary = {
        project: { id: "work", name: "导航验证", sourceType: "script" },
        production: {
            revision: 1,
            status: "waiting",
            stage: "produce",
            planDone: true,
            sampleApproved: true,
            assetsReleased: true,
            pauseReason: "",
            budgetMicrocredits: 0,
            spentMicrocredits: 0,
            heldMicrocredits: 0,
            chapterCount: 2,
            reservedChapterCount: 0,
            settings: { aspectRatio: "16:9", episodeSeconds: 60, reviewMode: "auto", mediaMode: "manual", videoContinuity: "parallel", concurrency: 4, models: {}, assets: { characterRatio: "1:1" }, storyboard: {} },
        },
        workflow: { primaryAction: { action: "complete", failedCount: 0, awaitingMediaCount: 0 }, phase: "complete", phaseLabel: "已完成", steps: [], progress: 100, totalEpisodes: 2, completedEpisodes: 1, runningJobs: 0, queuedJobs: 0 },
        episodes: [episode("episode-first", 1, "done"), episode("episode-review", 2, "review")],
        jobCounts: {},
        inbox: [],
        inboxCount: 0,
        inboxFailureCount: 0,
        inboxRetryCounts: { all: 0, images: 0, videos: 0 },
        castCount: 0,
    } as unknown as DramaSummary;
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        if (config.method !== "get") writes.push(`${config.method} ${config.url}`);
        const row = summary.episodes.find((episode) => config.url?.endsWith(`/episodes/${episode.id}`));
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: row ? detailFor(row) : { items: [], jobs: [], cast: [], takes: [] } } };
    };
});
test("asset detail owns its navigation while the library retains the project header", async () => {
    castById.set("cast", { id: "cast" });
    await render("/projects/work?view=cast&cast=cast");
    expect(host.querySelector('[aria-label="返回资产列表"]')).not.toBeNull();
    expect(host.querySelector(".drama-assets-workspace-head")).toBeNull();
    expect(host.querySelector(".is-asset-detail-workspace")).not.toBeNull();
    await act(async () => router.navigate("/projects/work?view=cast"));
    expect(nav()).not.toBeNull();
    expect(host.querySelector(".drama-assets-workspace-head")).not.toBeNull();
});
afterEach(async () => {
    await act(async () => root.unmount());
    router.dispose();
    client.clear();
    host.remove();
    expect(writes).toEqual([]);
});
afterAll(() => dom.happyDOM.abort());
async function render(path = "/projects/work") {
    router = createMemoryRouter(
        [
            { path: "/projects/:projectId", element: <DramaStudioPage /> },
            { path: "/projects/:projectId/e/:episodeId", element: <DramaStudioPage /> },
        ],
        { initialEntries: [path] },
    );
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <RouterProvider router={router} />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 25)));
}
const nav = () => host.querySelector('[aria-label="作品内容"]')!;
const stage = (name: string) => [...nav().querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === name)!;
const click = (button: HTMLButtonElement) => act(async () => button.click());
test("project navigation exposes overview, script, assets and production as four distinct entries", async () => {
    await render();
    expect([...nav().querySelectorAll("button")].map((button) => button.textContent)).toEqual(["总览", "剧本大纲", "作品资产", "分集制作"]);
    expect(stage("总览").getAttribute("aria-current")).toBe("step");
    expect(stage("分集制作").getAttribute("aria-current")).toBeNull();
    expect(host.querySelector('[aria-label="项目总览"]')).not.toBeNull();
});
test("script and assets select independently and overview returns to the original project root", async () => {
    await render();
    await click(stage("剧本大纲"));
    expect(router.state.location.search).toBe("?view=script");
    expect(stage("剧本大纲").getAttribute("aria-current")).toBe("step");
    expect(stage("总览").getAttribute("aria-current")).toBeNull();
    await click(stage("作品资产"));
    expect(router.state.location.search).toBe("?view=cast");
    expect(stage("作品资产").getAttribute("aria-current")).toBe("step");
    await click(stage("总览"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("");
    expect(host.querySelector('[aria-label="项目总览"]')).not.toBeNull();
});
test("older held work remains visible across paged history and only one record is shown per job", async () => {
    summary.jobCounts = { running: 0, queued: 2, succeeded: 59, failed: 0 };
    const reads: string[] = [];
    const dependency = { id: "dep", episodeId: "episode-first", kind: "segment_prompt", status: "queued", queueState: "dependency", label: "本段提示词" };
    const held = { ...dependency, id: "old", episodeId: "episode-review", label: "已保留任务", queueState: "held" };
    const original = apiClient.defaults.adapter;
    apiClient.defaults.adapter = async (config) => {
        if (!config.url?.endsWith("/jobs")) return (original as import("axios").AxiosAdapter)(config);
        const { status, cursor } = config.params;
        reads.push(cursor || status);
        const page =
            status === "active"
                ? { jobs: [dependency, held] }
                : cursor
                  ? { jobs: [held] }
                  : {
                        jobs: [dependency, ...Array.from({ length: 59 }, (_, i) => ({ id: String(i), kind: "bible", status: "succeeded" }))],
                        nextCursor: "earlier",
                    };
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: page } };
    };
    await render();
    const settle = () => act(async () => new Promise((resolve) => setTimeout(resolve, 70)));
    await settle();
    expect(reads).toEqual(["all", "active"]);
    expect(cards()[0]!.textContent).toContain("等待依赖");
    expect(cards()[1]!.textContent).toContain("未放行");
    expect(host.querySelectorAll('[aria-label="全剧任务"] .episode-job')).toHaveLength(61);
    await click(cards()[1]!.querySelector<HTMLButtonElement>(".episode-jobs-earlier")!);
    await settle();
    expect(reads).toEqual(["all", "active", "earlier"]);
    expect(cards()[1]!.querySelectorAll(".episode-job")).toHaveLength(1);
    expect(host.querySelector(".episode-jobs-earlier")).toBeNull();
});
test("one execution feed updates overview and both episodes without matching names or reading episode details", async () => {
    const { dramaKeys } = await import("@/lib/drama/drama-query-keys");
    summary.jobCounts = { running: 1, queued: 1, failed: 1, succeeded: 1 };
    summary.episodes[0]!.assetReadiness = { ready: true, total: 1, readyCount: 1, castIds: ["look"], missing: [] };
    summary.episodes[1]!.assetReadiness = { ready: false, total: 1, readyCount: 0, missing: [{ castId: "look", kind: "character", name: "甲", status: "queued" }] };
    const jobs = [
        { id: "im", kind: "cast_image", castId: "look", label: "参考图：甲 · 晚装", status: "running", textChars: 24 },
        { id: "other", kind: "cast_image", castId: "base", label: "参考图：甲 · 原造型", status: "succeeded" },
        { id: "waiting", kind: "segment_prompt", episodeId: "episode-first", label: "视频提示词", status: "queued", wait: "等待上一项", autoRetry: 1, retryLimit: 3 },
        { id: "bad", kind: "script", episodeId: "episode-review", label: "分镜拆解", status: "failed", error: "生成超时" },
    ];
    let reads = 0;
    const original = apiClient.defaults.adapter;
    apiClient.defaults.adapter = async (config) => {
        if (config.url?.endsWith("/jobs")) {
            reads++;
            expect(config.method).toBe("get");
            return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { jobs: jobs.map((job) => ({ ...job })) } } };
        }
        return (original as import("axios").AxiosAdapter)(config);
    };
    await render();
    const flushTasks = () =>
        act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 35));
        });
    await flushTasks();
    expect(reads).toBe(1);
    expect(host.querySelectorAll('[aria-label="全剧任务"] .episode-job')).toHaveLength(4);
    expect(cards().map((card) => card.querySelectorAll(".episode-job").length)).toEqual([2, 2]);
    expect(cards().map((card) => card.querySelector<HTMLElement>(".episode-track i")?.style.transform)).toEqual(["scaleX(1)", "scaleX(0)"]);
    expect(cards()[0]!.textContent).toContain("等待上一项");
    expect(cards()[0]!.textContent).not.toContain("分镜拆解");
    expect(cards()[1]!.textContent).toContain("分镜拆解");
    expect(cards()[1]!.textContent).not.toContain("原造型");
    expect(cards()[1]!.querySelectorAll(".episode-job .oceanway-loader")).toHaveLength(1);
    jobs[0]!.status = "succeeded";
    await act(async () => {
        await client.invalidateQueries({ queryKey: dramaKeys.jobs("work") });
    });
    await flushTasks();
    expect(cards()[1]!.querySelectorAll(".episode-job .oceanway-loader")).toHaveLength(0);
    expect(cards()[1]!.textContent).toContain("已完成");
    await click(stage("分集制作"));
    await flushTasks();
    expect(reads).toBe(2);
    expect(cards()[0]!.textContent).toContain("已完成");
    expect(episodeReads).toEqual([]);
    await click(stage("作品资产"));
    expect(host.querySelector('[aria-label="制作视图"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector('[aria-label="画布视图"]')?.getAttribute("aria-pressed")).toBe("false");
});

const cards = () => [...host.querySelectorAll<HTMLElement>(".episode-production-card")];
const action = (index: number, label: string) => {
    const button = [...cards()[index]!.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.trim() === label);
    expect(button).toBeDefined();
    return button!;
};
const selectedView = () => host.querySelector('[aria-label="本集视图"] [aria-checked="true"]')?.textContent;

test("the episode directory enters the chosen console even while waiting and returns to the directory", async () => {
    await render();
    await click(stage("分集制作"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(stage("分集制作").getAttribute("aria-current")).toBe("step");
    expect(host.querySelector('[aria-label="制片台分集目录"]')).not.toBeNull();
    expect(host.querySelector('[aria-label="项目总览"]')).toBeNull();
    expect(cards()).toHaveLength(2);
    expect(episodeReads).toEqual([]);
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ kind: "drama", projectId: "work", view: "overview" });
    expect(cards()[1]!.textContent).toContain("查看执行队列");
    await click(action(1, "进入制片台"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(router.state.location.search).toContain("layout=console");
    expect(selectedView()).toBe("制片台");
    expect(host.querySelector(".drama-episode-toolbar, .episode-workspace-ratio")).toBeNull();
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "board", episodeId: "episode-review" });
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回分集列表"]')!);
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(stage("分集制作").getAttribute("aria-current")).toBe("step");
});
test("a ready episode with no segments keeps its next step in the empty state only", async () => {
    const episode = summary.episodes[0]!;
    summary.production.status = "waiting";
    episode.nextAction = { ...episode.nextAction, action: "storyboards", reason: "可生成本集分镜与提示词" };
    await render("/projects/work/e/episode-first?tab=board&layout=console");
    expect(host.querySelector(".drama-episode-toolbar")).toBeNull();
    expect(host.querySelectorAll(".drama-main .drama-stage-actions")).toHaveLength(1);
    expect(host.querySelector('.drama-genesis-action [aria-label="第 1 集制作操作"]')).not.toBeNull();
});
test("a ready entry keeps the selected console while reading details and honors missing assets in the response", async () => {
    loadingDetail = true;
    await render("/projects/work?view=studio");
    await click(action(1, "进入制片台"));
    expect(selectedView()).toBe("制片台");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "board", episodeId: "episode-review" });
    expect(host.querySelector('[aria-label="本集制作操作"]')).toBeNull();
    loadingDetail = false;
    detailReadiness = { ready: false, total: 1, readyCount: 0, missing: [{ castId: "new", name: "新增素材", kind: "prop", status: "queued" }] };
    await act(async () => router.revalidate());
    expect(selectedView()).toBe("素材准备");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "cast", episodeId: "episode-review" });
    expect(host.querySelector('[aria-label="第 2 集素材准备"]')).not.toBeNull();
    expect(host.querySelector('[aria-label="本集制作操作"]')).toBeNull();
});
test("production from an episode-level script route also opens the directory without carrying its ID", async () => {
    await render("/projects/work/e/episode-first?view=script");
    await click(stage("分集制作"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ kind: "drama", projectId: "work", view: "overview" });
});
test("an incomplete episode opens its preparation view and keeps separate access to its assets", async () => {
    summary.episodes[1]!.assetReadiness = { ready: false, total: 2, readyCount: 1, missing: [{ castId: "pending", name: "道具", kind: "prop", status: "queued" }] };
    await render("/projects/work?view=studio");
    expect(cards()[0]!.textContent).toContain("进入制片台");
    expect(cards()[1]!.textContent).not.toContain("进入制片台");
    await click(action(1, "准备本集素材"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(selectedView()).toBe("素材准备");
    expect(host.querySelector('[aria-label="第 2 集素材准备"]')).not.toBeNull();
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回分集列表"]')!);
    await click(host.querySelector<HTMLButtonElement>('[aria-label="查看第 2 集资产"]')!);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(router.state.location.search).toBe("?view=cast&assets=required");
    expect(host.querySelector('.drama-audit-episode[aria-pressed="true"]')?.textContent).toContain("第2集");
});
test("without episodes production shows its real empty directory and append action", async () => {
    summary.episodes = [];
    await render();
    await click(stage("分集制作"));
    expect(router.state.location.search).toBe("?view=studio");
    expect(cards()).toHaveLength(0);
    expect(host.textContent).toContain("尚无分集");
    expect(host.textContent).not.toContain("分集资产已就绪");
    expect(host.querySelector('[aria-label="新增分集"]')).not.toBeNull();
    expect(episodeReads).toEqual([]);
});
test("overview production actions use the same production entry and preserve selected episode IDs", async () => {
    await render();
    await click(action(0, "进入制片台"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-first");
    expect(selectedView()).toBe("制片台");
});
test("entering a filtered result uses the episode ID, not its filtered list position", async () => {
    summary.episodes = Array.from({ length: 12 }, (_, index) => episode(`episode-${index + 1}`, index + 1, "done"));
    await render("/projects/work?view=studio");
    expect(cards()).toHaveLength(12);
    const search = host.querySelector<HTMLInputElement>('[aria-label="搜索分集"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(search, "第12集");
        search.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(cards()).toHaveLength(1);
    expect(episodeReads).toEqual([]);
    await click(action(0, "进入制片台"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-12");
    expect(selectedView()).toBe("制片台");
});
test("unverified readiness cannot enter the console and viewing a storyboard still opens its table", async () => {
    const row = summary.episodes[1]!;
    row.shotCount = 4;
    delete row.assetReadiness;
    await render("/projects/work?view=studio");
    expect(action(1, "正在核对素材").disabled).toBe(true);
    await click(action(1, "查看分镜"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(selectedView()).toBe("分镜表");
});
test("directory bracket shortcuts never enter a fallback episode", async () => {
    await render("/projects/work?view=studio");
    await act(async () => window.dispatchEvent(new KeyboardEvent("keydown", { key: "]", bubbles: true })));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(episodeReads).toEqual([]);
});
test("legacy episode console and script deep links keep episode routing and studio query cannot shadow them", async () => {
    await render("/projects/work/e/episode-first?view=studio");
    expect(host.querySelector('[aria-label="本集视图"]')).not.toBeNull();
    expect(host.querySelector('[aria-label="制片台分集目录"]')).toBeNull();
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "board", episodeId: "episode-first" });
    await act(async () => router.navigate("/projects/work/e/episode-first?tab=script"));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-first");
    expect(router.state.location.search).toBe("?tab=board&layout=table");
});
test("final-view return stays in the current episode console rather than the project directory", async () => {
    await render("/projects/work/e/episode-first?tab=final");
    const back = [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "返回本集制片台")!;
    expect(back).toBeDefined();
    await click(back);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-first");
    expect(router.state.location.search).toBe("?tab=board&layout=console");
    expect(host.querySelector('[aria-label="制片台分集目录"]')).toBeNull();
});

test("audit follows episode, required cast and header back without addressing another episode", async () => {
    castById.set("cup", { id: "cup", name: "咖啡杯" });
    summary.episodes[1]!.assetReadiness = { total: 1, ready: true, readyCount: 1, missing: [], items: [{ kind: "prop", name: "咖啡杯", castId: "cup", status: "ready" }] };
    await render("/projects/work/e/episode-first?view=cast&assets=required");
    await click(host.querySelectorAll<HTMLButtonElement>(".drama-audit-episode")[1]!);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 25)));
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "cast", episodeId: "episode-review" });
    expect(host.querySelector('[aria-label="本集必备资产"]')?.textContent).toContain("咖啡杯");
    host.querySelector<HTMLElement>('[aria-label="本集必备资产"]')!.scrollTop = 126;
    await click(host.querySelector<HTMLButtonElement>('[aria-label="管理咖啡杯"]')!);
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ castId: "cup", episodeId: "episode-review" });
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回资产列表"]')!);
    expect(router.state.location.search).toBe("?view=cast&assets=required");
    expect(host.querySelector<HTMLElement>('[aria-label="本集必备资产"]')?.scrollTop).toBe(126);
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回本集制作"]')!);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(selectedView()).toBe("制片台");
});
test("stage action locates failed segment by ID and queue filtering keeps selected episode", async () => {
    const row = summary.episodes[0]!;
    row.nextAction = { ...row.nextAction, action: "retry_failed", nextSegmentId: "seg-07", nextSegmentIndex: 6, reason: "第 7 段后处理失败" };
    await render("/projects/work?view=studio");
    expect(cards()[0]!.textContent?.match(/第 7 段后处理失败/g)).toHaveLength(1);
    await click(action(1, "查看执行队列"));
    expect(new URLSearchParams(router.state.location.search).get("jobEpisode")).toBe("episode-review");
    await click(action(0, "查看第 7 段"));
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(new URLSearchParams(router.state.location.search).get("segmentId")).toBe("seg-07");
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-first");
});
test("project script publishes the selected episode and restores source comparison after settings", async () => {
    await render("/projects/work?view=script&scriptEpisode=episode-review&source=compare");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "script", episodeId: "episode-review" });
    await click(host.querySelector<HTMLButtonElement>('[aria-label="制作设置"]')!);
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回制作内容"]')!);
    expect(new URLSearchParams(router.state.location.search).get("source")).toBe("compare");
    expect(useGlobalAgentStore.getState().page?.context).toMatchObject({ view: "script", episodeId: "episode-review" });
});
test("final page retains prior segment and excludes a recursive final action", async () => {
    await render("/projects/work/e/episode-first?tab=final&segmentId=kept");
    expect(host.querySelector('[aria-label="本集制作操作"]')).toBeNull();
    expect(selectedView()).toBe("剪辑与导出");
    await click([...host.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "返回本集制片台")!);
    expect(new URLSearchParams(router.state.location.search).get("segmentId")).toBe("kept");
});

test("draft with no required references opens the manual first-shot action without executing anything", async () => {
    useUserStore.setState({ platformIdentity: true });
    summary.production.status = "draft";
    summary.episodes[0]!.assetReadiness = { ready: false, total: 0, readyCount: 0, missing: [] };
    await render("/projects/work/e/episode-first?tab=board&layout=table");
    expect(host.textContent).toContain("手工创建首镜头");
    expect(writes).toHaveLength(0);
});

test("audit filters unassigned shots and restores the filter on return from the asset editor", async () => {
    castById.set("cup", { id: "cup", kind: "prop", name: "咖啡杯" });
    castById.set("leo", { id: "leo", kind: "character", name: "李明" });
    episodeShots = [{ id: "shot", position: 0, castIdsJson: '["leo"]', lookCastIdsJson: "[]", propIdsJson: '["cup"]' }] as DramaEpisodeDetail["shots"];
    await render("/projects/work/e/episode-first?view=cast&assets=episodes");
    const propsButton = () => [...host.querySelectorAll<HTMLButtonElement>(".drama-audit-filters button")].find((item) => item.textContent?.includes("道具"))!;
    await click(propsButton());
    const list = () => host.querySelector<HTMLElement>(".drama-audit-content")!;
    expect(list().textContent).toContain("咖啡杯");
    expect(list().textContent).not.toContain("李明");
    await click(list().querySelector<HTMLButtonElement>(".drama-audit-shot-assets button")!);
    await click(host.querySelector<HTMLButtonElement>('[aria-label="返回资产列表"]')!);
    expect(propsButton().getAttribute("aria-pressed")).toBe("true");
});
