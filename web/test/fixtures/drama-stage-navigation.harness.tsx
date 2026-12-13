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
    assetReadiness: { ready: true, total: 0, readyCount: 0, missing: [] },
    finalStale: false,
    error: "",
    revision: 1,
    updatedAt: "",
    stats: { segments: 0, promptReady: 0, videoReady: 0, videoGenerated: 0, failed: 0 },
});
let summary: DramaSummary;
let episodeReads: string[];
const castById = new Map();
const { dramaKeys } = await import("@/lib/drama/drama-query-keys");
mock.module("@/pages/projects/studio/use-studio", () => ({
    dramaKeys,
    isTypingTarget: () => false,
    useDramaSummary: () => ({ data: summary, isLoading: false, isError: false, refetch: async () => {} }),
    useDramaEpisode: (_project: string, row?: DramaEpisodeRow) => {
        if (row) episodeReads.push(row.id);
        return { data: row ? ({ episode: { ...row, projectId: "work", chapterIdsJson: "[]" }, assetReadiness: row.assetReadiness, shots: [], segments: [], chapters: [], jobs: [] } as unknown as DramaEpisodeDetail) : undefined };
    },
    useDramaCast: () => ({ cast: [], byId: castById, isLoading: false, isError: false }),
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
    setActiveUserScope("nav-fixture");
    useUserStore.setState({ user: { id: "nav-fixture" } as never, platformIdentity: false, workspaceContext: null });
    summary = {
        project: { id: "work", name: "导航验证", sourceType: "script" },
        production: {
            revision: 1,
            status: "paused",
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
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items: [], jobs: [], cast: [], takes: [] } } };
    };
});
test("asset detail owns its navigation while the library retains the project header", async () => {
    castById.set("cast", { id: "cast" });
    await render("/projects/work?view=cast&cast=cast");
    expect(host.querySelector(".drama-topbar")).toBeNull();
    expect(host.querySelector(".drama-assets-workspace-head")).toBeNull();
    expect(host.querySelector(".is-asset-detail-workspace")).not.toBeNull();
    await act(async () => router.navigate("/projects/work?view=cast"));
    expect(host.querySelector(".drama-topbar")).not.toBeNull();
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
const nav = () => host.querySelector('[aria-label="作品工作区"]')!;
const stage = (name: string) => [...nav().querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === name)!;
const click = (button: HTMLButtonElement) => act(async () => button.click());
test("project navigation exposes overview, script, assets and production as four distinct entries", async () => {
    await render();
    expect([...nav().querySelectorAll("button")].map((button) => button.textContent)).toEqual(["总览", "剧本", "资产", "制片台"]);
    expect(stage("总览").getAttribute("aria-current")).toBe("page");
    expect(stage("制片台").getAttribute("aria-current")).toBeNull();
    expect(host.querySelector('[aria-label="项目总览"]')).not.toBeNull();
});
test("script and assets select independently and overview returns to the original project root", async () => {
    await render();
    await click(stage("剧本"));
    expect(router.state.location.search).toBe("?view=script");
    expect(stage("剧本").getAttribute("aria-current")).toBe("page");
    expect(stage("总览").getAttribute("aria-current")).toBeNull();
    await click(stage("资产"));
    expect(router.state.location.search).toBe("?view=cast");
    expect(stage("资产").getAttribute("aria-current")).toBe("page");
    await click(stage("总览"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("");
    expect(host.querySelector('[aria-label="项目总览"]')).not.toBeNull();
});
test("production first shows the whole episode directory and only selecting an episode enters its console", async () => {
    await render();
    await click(stage("制片台"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(stage("制片台").getAttribute("aria-current")).toBe("page");
    expect(stage("总览").getAttribute("aria-current")).toBeNull();
    expect(host.querySelector('[aria-label="制片台分集目录"]')).not.toBeNull();
    expect(host.querySelectorAll(".drama-episode-card").length).toBe(2);
    expect(host.querySelector('[aria-label="制作轨迹"]')).toBeNull();
    expect(host.querySelector('[aria-label="作品制作数据"]')).toBeNull();
    expect(host.querySelector(".drama-overview-side")).toBeNull();
    expect(episodeReads).toEqual([]);
    expect(useGlobalAgentStore.getState().page?.context).toEqual({ kind: "drama", projectId: "work", view: "overview" });
    await click(host.querySelectorAll<HTMLButtonElement>(".drama-episode-card footer .ant-btn-primary")[1]!);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(host.querySelector('[aria-label="作品工作区"]')).toBeNull();
    expect(host.querySelectorAll("nav.drama-episode-views").length).toBe(1);
    const selected = [...host.querySelectorAll<HTMLButtonElement>('[aria-label="本集视图"] button')].find((button) => button.textContent === "制片台");
    expect(selected?.getAttribute("aria-checked")).toBe("true");
    await click([...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "返回制片台")!);
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(stage("制片台").getAttribute("aria-current")).toBe("page");
});
test("production from an episode-level script route also opens the directory without carrying its ID", async () => {
    await render("/projects/work/e/episode-first?view=script");
    await click(stage("制片台"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(useGlobalAgentStore.getState().page?.context).toEqual({ kind: "drama", projectId: "work", view: "overview" });
});
test("an incomplete episode remains browsable and its asset action selects that exact episode", async () => {
    summary.episodes[1]!.assetReadiness = { ready: false, total: 2, readyCount: 1, missing: [{ castId: "pending", name: "道具", kind: "prop", status: "queued" }] };
    await render("/projects/work?view=studio");
    const cards = [...host.querySelectorAll(".drama-episode-card")];
    expect(cards[0]!.textContent).not.toContain("先完成本集资产");
    const button = [...cards[1]!.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "先完成本集资产")!;
    expect(button).toBeDefined();
    expect(cards[1]!.querySelector<HTMLButtonElement>("footer .ant-btn-primary")!.disabled).toBe(false);
    await click(button);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-review");
    expect(router.state.location.search).toBe("?view=cast&assets=episodes");
});
test("without episodes production shows its real empty directory and append action", async () => {
    summary.episodes = [];
    await render();
    expect(stage("制片台").disabled).toBe(false);
    await click(stage("制片台"));
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    expect(stage("制片台").getAttribute("aria-current")).toBe("page");
    expect(host.textContent).toContain("分集规划完成后");
    expect(host.textContent).toContain("追加一集");
    expect(episodeReads).toEqual([]);
});
test("overview production actions use the same production entry and preserve selected episode IDs", async () => {
    await render();
    const open = [...host.querySelectorAll<HTMLButtonElement>('[aria-label="项目总览"] button')].find((button) => button.textContent?.trim() === "打开制片台")!;
    await click(open);
    expect(router.state.location.pathname).toBe("/projects/work");
    expect(router.state.location.search).toBe("?view=studio");
    await act(async () => router.navigate("/projects/work"));
    const enter = host.querySelector<HTMLButtonElement>(".drama-episode-card footer .ant-btn-primary")!;
    expect(enter.textContent).toBe("进入制片台");
    await click(enter);
    expect(router.state.location.pathname).toBe("/projects/work/e/episode-first");
});
test("directory shows every episode and keeps search and matrix on the same project route", async () => {
    summary.episodes = Array.from({ length: 12 }, (_, index) => episode(`episode-${index + 1}`, index + 1, "done"));
    await render("/projects/work?view=studio");
    expect(host.querySelectorAll(".drama-episode-card").length).toBe(12);
    const search = host.querySelector<HTMLInputElement>('[aria-label="搜索分集"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(search, "第12集");
        search.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(host.querySelectorAll(".drama-episode-card").length).toBe(1);
    await click([...host.querySelectorAll<HTMLButtonElement>('[aria-label="分集展示方式"] button')].find((button) => button.textContent === "矩阵")!);
    expect(router.state.location.search).toContain("view=studio");
    expect(host.querySelector('[aria-label="分集制作进度"]')).not.toBeNull();
    expect(episodeReads).toEqual([]);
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
    expect(host.querySelector("nav.drama-episode-views")).not.toBeNull();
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
