import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaListItem, DramaListPage } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.example.test/projects" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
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

// Loading another route is outside this page's contract; route state is asserted below.
mock.module("@/lib/workspace-route-modules", () => ({ preloadWorkspaceRoute: () => {} }));
const localforage = (await import("localforage")).default;
localforage.createInstance = () => ({ iterate: async () => undefined, getItem: async () => null, setItem: async (_key: string, value: unknown) => value, removeItem: async () => {} }) as unknown as LocalForage;
localforage.getItem = async <T,>(): Promise<T | null> => null;
localforage.setItem = async <T,>(_key: string, value: T) => value;
localforage.removeItem = async () => {};
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter, Route, Routes, useLocation } = await import("react-router");
const { App, ConfigProvider } = await import("antd");
const { apiClient } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { default: DramaLibrary } = await import("@/pages/projects/index");

const item = (id: string, draft = false): DramaListItem => ({
    project: { id, name: "同名短剧", userId: "library-user", type: "short-drama", updatedAt: "2026-12-04T00:00:00Z" } as DramaListItem["project"],
    status: draft ? "draft" : "completed",
    stage: draft ? "draft" : "done",
    pauseReason: "",
    episodeCount: 2,
    doneCount: draft ? 0 : 2,
    aspectRatio: "9:16",
    spentMicrocredits: 0,
    heldMicrocredits: 0,
    updatedAt: "2026-12-04T00:00:00Z",
    hasDraftForm: draft,
});
const existing = [item("work-one"), item("work-two", true)];
let mode: "ready" | "loading" | "error" | "empty";
let requests: Array<{ method: string; path: string; query?: unknown }>;
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>;
let currentLocation: ReturnType<typeof useLocation> | undefined;
const adapter = apiClient.defaults.adapter;

function LocationProbe() {
    currentLocation = useLocation();
    return <output aria-label="当前路由">{currentLocation.pathname + currentLocation.search}</output>;
}
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 35));
    });
const upload = () => host.querySelector<HTMLElement>('section[aria-label="上传剧本"]');
const button = (text: string) => [...host.querySelectorAll<HTMLButtonElement>("button")].find((element) => element.textContent?.trim() === text)!;
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const modalButton = (text: string) => [...dialog()!.querySelectorAll<HTMLButtonElement>("button")].find((element) => element.textContent?.replace(/\s/g, "") === text)!;
const pasteInput = () => document.querySelector<HTMLTextAreaElement>('[aria-label="剧本文本"]')!;
async function enterPaste(text: string) {
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(pasteInput(), text);
        pasteInput().dispatchEvent(new Event("input", { bubbles: true }));
    });
}
function expectUploadAvailable() {
    expect(upload()).not.toBeNull();
    expect(button("选择文件").disabled).toBe(false);
    expect(button("粘贴文本").disabled).toBe(false);
}

beforeEach(() => {
    mode = "ready";
    requests = [];
    currentLocation = undefined;
    setActiveUserScope("library-user");
    useUserStore.setState({
        user: { id: "library-user" } as never,
        platformIdentity: true,
        hydrated: false,
        workspaceContext: { userId: "library-user", workspaceId: "personal", workspaceKind: "personal", workspaceName: "", supported: true, membershipGeneration: 1 },
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        requests.push({ method: config.method || "", path: config.url || "", query: config.params });
        let data: unknown;
        if (config.url === "/dramas/models") data = { defaults: {}, options: { text: [], image: [], video: [] } };
        else if (config.url === "/dramas/settings-presets/recommended") data = { id: "recommended", name: "默认方案", settings: { models: {} } };
        else if (config.url === "/dramas") {
            if (mode === "loading") return new Promise(() => {});
            if (mode === "error") throw new Error("fixture list unavailable");
            const filtered = Boolean(config.params?.q || config.params?.status);
            data = {
                items: mode === "empty" || filtered ? [] : existing,
                page: 1,
                pageSize: 24,
                total: mode === "empty" || filtered ? 0 : 2,
                hasMore: false,
                statusCounts: mode === "empty" ? { all: 0 } : { all: 2, draft: 1, completed: 1 },
            } satisfies DramaListPage;
        } else throw new Error(`Unexpected request ${config.method} ${config.url}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    expect(requests.filter(({ method }) => method !== "get")).toEqual([]);
    apiClient.defaults.adapter = adapter;
});
afterAll(() => dom.happyDOM.abort());

async function render(entry = "/projects") {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <MemoryRouter initialEntries={[entry]}>
                            <Routes>
                                <Route path="/projects" element={<DramaLibrary />} />
                                <Route path="*" element={<div>目标页面</div>} />
                            </Routes>
                            <LocationProbe />
                        </MemoryRouter>
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    await flush();
}

test("existing projects retain upload before the project list", async () => {
    await render();
    expectUploadAvailable();
    const projects = host.querySelector('section[aria-labelledby="drama-projects-heading"]')!;
    expect(Boolean(upload()!.compareDocumentPosition(projects) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(projects.querySelectorAll("article")).toHaveLength(2);
    expect(host.querySelector("h1")?.textContent).toBe("影视项目");
    expect(requests.some(({ path }) => path === "/dramas/settings-presets/recommended")).toBe(true);
});

for (const state of ["loading", "error", "empty"] as const) {
    test(`${state} project list keeps paste entry available`, async () => {
        mode = state;
        await render();
        expectUploadAvailable();
        const projects = host.querySelector('section[aria-labelledby="drama-projects-heading"]')!;
        const loading = projects.querySelector('[role="status"][aria-busy="true"]');
        if (state === "loading") {
            expect(loading?.getAttribute("aria-label")).toBe("读取影视项目");
            expect(projects.textContent).not.toContain("暂无项目");
        } else {
            expect(loading).toBeNull();
            expect(projects.textContent).toContain(state === "error" ? "项目列表暂时无法读取" : "暂无项目");
        }
        await act(async () => button("粘贴文本").click());
        expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects");
        expect(dialog()?.textContent).toContain("粘贴剧本");
        expect(pasteInput()).not.toBeNull();
        expect(modalButton("下一步").disabled).toBe(true);
    });
}

test("no search matches leaves upload usable", async () => {
    await render();
    const search = host.querySelector<HTMLInputElement>('[aria-label="搜索作品名"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(search, "missing-title");
        search.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await flush();
    expectUploadAvailable();
    expect(host.querySelectorAll("article")).toHaveLength(0);
    expect(host.textContent).toContain("换一个作品名，或清除状态筛选");
    expect(requests.some(({ query }) => (query as { q?: string })?.q === "missing-title")).toBe(true);
});

test("file picker carries the original File to the existing new route without creating work", async () => {
    await render();
    const input = host.querySelector<HTMLInputElement>('input[type="file"]')!;
    const pick = spyOn(input, "click").mockImplementation(() => {});
    await act(async () => button("选择文件").click());
    expect(pick).toHaveBeenCalledTimes(1);
    pick.mockRestore();
    const file = new dom.File(["合成测试剧本"], "script.txt", { type: "text/plain" });
    Object.defineProperty(input, "files", { configurable: true, value: [file] });
    await act(async () => input.dispatchEvent(new Event("change", { bubbles: true })));
    expect(currentLocation?.pathname).toBe("/projects/new");
    expect(currentLocation?.state?.file).toBe(file);
});

test("paste collects text on the homepage before continuing to creation", async () => {
    await render();
    await act(async () => button("粘贴文本").click());
    expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects");
    expect(dialog()?.textContent).toContain("粘贴剧本");
    expect(modalButton("下一步").disabled).toBe(true);
    await enterPaste("  \n合成第一集\n甲：出发。\n  ");
    expect(modalButton("下一步").disabled).toBe(false);
    await act(async () => modalButton("下一步").click());
    expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects/new");
    expect(currentLocation?.state).toEqual({ prefill: { text: "合成第一集\n甲：出发。" } });
});

test("canceling paste stays on the homepage and preserves text for reopening", async () => {
    await render();
    await act(async () => button("粘贴文本").click());
    await enterPaste("保留这段合成正文");
    await act(async () => modalButton("取消").click());
    await flush();
    expect(dialog()).toBeNull();
    expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects");
    expectUploadAvailable();
    await act(async () => button("粘贴文本").click());
    expect(pasteInput().value).toBe("保留这段合成正文");
    await act(async () => modalButton("下一步").click());
    expect(currentLocation?.state).toEqual({ prefill: { text: "保留这段合成正文" } });
});

test("legacy paste query opens the homepage dialog and removes only the consumed parameter", async () => {
    await render("/projects?paste=1&view=recent");
    expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects?view=recent");
    expect(dialog()?.textContent).toContain("粘贴剧本");
    expectUploadAvailable();
    await enterPaste("旧链接的合成正文");
    await act(async () => modalButton("下一步").click());
    expect(currentLocation?.pathname + currentLocation?.search).toBe("/projects/new");
    expect(currentLocation?.state).toEqual({ prefill: { text: "旧链接的合成正文" } });
});

for (const [id, href] of [
    ["work-one", "/projects/work-one"],
    ["work-two", "/projects/new?draft=work-two"],
]) {
    test(`same-name project ${id} opens its own ID route`, async () => {
        await render();
        const cards = [...host.querySelectorAll("article")];
        expect(cards.map((card) => card.querySelector("h3")?.textContent)).toEqual(["同名短剧", "同名短剧"]);
        const links = cards.map((card) => card.querySelector<HTMLAnchorElement>("a")!);
        expect(links.map((link) => link.getAttribute("href"))).toEqual(["/projects/work-one", "/projects/new?draft=work-two"]);
        await act(async () => links.find((link) => link.getAttribute("href") === href)!.click());
        expect(currentLocation?.pathname + currentLocation?.search).toBe(href!);
    });
}
