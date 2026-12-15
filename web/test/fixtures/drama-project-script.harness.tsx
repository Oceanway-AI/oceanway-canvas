import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaEpisodeAssetReadiness, DramaSummary } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.test/projects/work?view=script" });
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
mock.module("@/pages/projects/studio/episode-source", () => ({ SourceEditModal: () => null }));
mock.module("@/pages/projects/studio/edit-guard", () => ({ useDramaLocalTransition: () => async (action: () => void) => action() }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { MemoryRouter, useLocation, useSearchParams } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { apiClient } = await import("@/services/api/request");
const { ProjectScript } = await import("@/pages/projects/studio/project-script");
const { useUserStore } = await import("@/stores/use-user-store");
const summary = {
    project: { id: "work", name: "合成剧本", sourceType: "script" },
    production: { status: "paused", logline: "两位朋友在车站重逢", settings: { styleName: "写实", aspectRatio: "9:16" } },
    jobCounts: { running: 0, queued: 0 },
    episodes: [
        { id: "episode-a", number: 1, title: "重逢", stage: "review" },
        { id: "episode-b", number: 2, title: "重逢", stage: "review" },
    ],
} as DramaSummary;
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>;
let location: ReturnType<typeof useLocation>;
let opens: string[], requests: string[];
let readiness: DramaEpisodeAssetReadiness | undefined;
let liveJobs: Array<{ kind: string; status: string; episodeId?: string; error?: string; wait?: string }>;
let withoutShots: boolean;
function Harness() {
    location = useLocation();
    const [params] = useSearchParams();
    return <ProjectScript summary={summary} chapterId={params.get("chapter") || ""} onChapter={() => {}} onEpisode={(id) => opens.push(id)} onChanged={() => {}} />;
}
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40));
    });
const button = (label: string) => [...host.querySelectorAll<HTMLButtonElement>("button")].find((element) => element.getAttribute("aria-label") === label || element.textContent?.replace(/\s/g, "") === label)!;
beforeEach(() => {
    opens = [];
    liveJobs = [];
    withoutShots = false;
    summary.production.logline = "两位朋友在车站重逢";
    requests = [];
    readiness = { ready: true, readyCount: 2, total: 2, missing: [] };
    useUserStore.setState({ user: { id: "script-user" } as never, workspaceContext: null });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        expect(config.method).toBe("get");
        requests.push(config.url || "");
        let data;
        if (config.url === "/dramas/work/live-content") data = { jobs: liveJobs.map((job, index) => ({ job: { ...job, id: String(index) }, items: [] })) };
        else if (config.url === "/dramas/work/chapters")
            data = {
                chapters: [
                    { id: "chapter-a", title: "原文一", wordCount: 6, episodeNumber: 1 },
                    { id: "chapter-b", title: "原文二", wordCount: 6, episodeNumber: 2 },
                ],
            };
        else if (config.url === "/dramas/work/chapters/chapter-a") data = { chapter: { id: "chapter-a", title: "原文一", sourceText: "保留的原始剧本" } };
        else if (config.url === "/dramas/work/chapters/chapter-b") data = { chapter: { id: "chapter-b", title: "原文二", sourceText: "第二集对应的原文" } };
        else if (config.url?.startsWith("/dramas/work/episodes/")) {
            const id = config.url.split("/").at(-1);
            data = {
                episode: { ...summary.episodes.find((item) => item.id === id), projectId: "work", synopsis: id === "episode-a" ? "第一集梗概" : "第二集梗概" },
                shots: withoutShots ? [] : [{ id: `${id}-shot`, scene: "车站", action: id === "episode-a" ? "林舟走近" : "周宁离开", speaker: "林舟", dialogue: "再见" }],
                assetReadiness: readiness,
                chapters: [{ id: id === "episode-a" ? "chapter-a" : "chapter-b", title: id === "episode-a" ? "原文一" : "原文二", wordCount: 6 }],
                segments: [],
            };
        } else throw new Error(`Unexpected ${config.url}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});
afterAll(() => dom.happyDOM.abort());
async function render(entry = "/projects/work?view=script") {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <MemoryRouter initialEntries={[entry]}>
                    <Harness />
                </MemoryRouter>
            </QueryClientProvider>,
        ),
    );
    await flush();
}
test("empty summary follows live analysis without a second request or a permanent spinner", async () => {
    summary.production.logline = "";
    liveJobs = [{ kind: "bible", status: "running" }];
    await render();
    expect(host.querySelector(".drama-script-reader-page .oceanway-loader")).not.toBeNull();
    expect(host.textContent).not.toContain("暂无剧本摘要");
    expect(requests.filter((url) => url.endsWith("live-content"))).toHaveLength(1);
    liveJobs = [{ kind: "cast_image", status: "running" }];
    await act(async () => {
        await client.refetchQueries({ predicate: (q) => q.queryKey.at(-1) === "live-content" });
    });
    await flush();
    expect(host.querySelector(".oceanway-loader")).toBeNull();
    expect(host.textContent).toContain("暂无剧本摘要");
});
test("episode analysis follows its own source extraction, waiting and failure without animating another episode", async () => {
    withoutShots = true;
    readiness = { ready: false, readyCount: 0, total: 0, missing: [] };
    liveJobs = [
        { kind: "cast_extract", episodeId: "episode-a", status: "running" },
        { kind: "script", episodeId: "episode-b", status: "queued", wait: "等待本集素材" },
    ];
    await render("/projects/work?view=script&scriptEpisode=episode-a");
    expect(host.textContent).toContain("第一集梗概");
    expect(host.textContent).toContain("正在解析本集");
    expect(host.textContent).not.toContain("0/0");
    expect(host.querySelector(".drama-script-reader-page .oceanway-loader")).not.toBeNull();
    await act(async () => button("下一集").click());
    await flush();
    expect(host.querySelector(".oceanway-loader")).toBeNull();
    expect(host.textContent).toContain("等待本集素材");
    liveJobs = [{ kind: "script", episodeId: "episode-b", status: "failed", error: "分镜解析失败" }];
    await act(async () => {
        await client.refetchQueries({ predicate: (q) => q.queryKey.at(-1) === "live-content" });
    });
    await flush();
    expect(host.querySelector(".drama-script-reader-page [role=alert]")?.textContent).toContain("分镜解析失败");
    expect(host.querySelector(".oceanway-loader")).toBeNull();
    expect(opens).toEqual([]);
});
test("choosing an episode stays in the script reader and only reads its ID", async () => {
    await render();
    await act(async () => button("阅读第 1 集 重逢").click());
    await flush();
    expect(location.pathname).toBe("/projects/work");
    expect(location.search).toContain("view=script");
    expect(location.search).toContain("scriptEpisode=episode-a");
    expect(host.textContent).toContain("第一集梗概");
    expect(host.textContent).toContain("林舟走近");
    expect(opens).toEqual([]);
});
test("next and previous read distinct same-name episodes without production navigation", async () => {
    await render("/projects/work?view=script&scriptEpisode=episode-a");
    await act(async () => button("下一集").click());
    await flush();
    expect(host.textContent).toContain("第二集梗概");
    expect(host.textContent).not.toContain("第一集梗概");
    await act(async () => button("上一集").click());
    await flush();
    expect(location.search).toContain("scriptEpisode=episode-a");
    expect(opens).toEqual([]);
});
test("only explicit production action opens the selected episode", async () => {
    await render("/projects/work?view=script&scriptEpisode=episode-b");
    await act(async () => button("进入制片台").click());
    expect(opens).toEqual(["episode-b"]);
});
test("source comparison is explicit, beside the script, and follows the selected episode", async () => {
    await render("/projects/work?view=script&scriptEpisode=episode-a");
    expect(host.querySelector('[aria-label="本集原文对照"]')).toBeNull();
    expect(requests).not.toContain("/dramas/work/chapters/chapter-a");
    await act(async () => button("查看原文").click());
    await flush();
    const panel = () => host.querySelector('[aria-label="本集原文对照"]')!;
    expect(panel().textContent).toContain("保留的原始剧本");
    expect(panel().parentElement?.querySelector(":scope > .post-outline-document-scroll")).not.toBeNull();
    expect(host.querySelector("details")).toBeNull();
    expect(button("关闭原文对照").getAttribute("aria-pressed")).toBe("true");
    await act(async () => button("下一集").click());
    await flush();
    await flush();
    expect(panel().textContent).toContain("第二集对应的原文");
    expect(panel().textContent).not.toContain("保留的原始剧本");
    expect(host.textContent).toContain("第二集梗概");
    await act(async () => button("关闭原文对照").click());
    expect(panel()).toBeNull();
    expect(opens).toEqual([]);
});
test("missing assets replace production entry with preparation and keep the script readable", async () => {
    readiness = { ready: false, readyCount: 1, total: 2, missing: [{ kind: "character", castId: "cast-a", name: "林舟", status: "failed" }] };
    await render("/projects/work?view=script&scriptEpisode=episode-a");
    expect(button("进入制片台")).toBeUndefined();
    expect(host.querySelector('[role="status"]')?.textContent).toContain("1/2 已就绪");
    expect(host.textContent).toContain("林舟走近");
    await act(async () => button("准备本集素材").click());
    expect(opens).toEqual(["episode-a"]);
});
test("unknown asset readiness cannot expose a production entry", async () => {
    readiness = undefined;
    await render("/projects/work?view=script&scriptEpisode=episode-a");
    expect(button("正在核对素材").disabled).toBe(true);
    expect(button("进入制片台")).toBeUndefined();
    expect(opens).toEqual([]);
});
test("original chapter deep links remain readable and return to summary", async () => {
    await render("/projects/work?view=script&chapter=chapter-a");
    // The chapter query starts after the chapter index resolves; wait for its
    // observable result instead of assuming both fit in one timer tick.
    const deadline = Date.now() + 2000;
    while (!host.textContent?.includes("保留的原始剧本") && Date.now() < deadline) await flush();
    expect(host.textContent).toContain("保留的原始剧本");
    await act(async () => button("剧本摘要").click());
    await flush();
    expect(location.search).not.toContain("chapter=");
    expect(host.textContent).toContain("两位朋友在车站重逢");
    expect(opens).toEqual([]);
});
