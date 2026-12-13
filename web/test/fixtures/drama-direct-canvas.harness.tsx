import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://test.example/drama/canvas" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    ShadowRoot: dom.ShadowRoot,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { value, configurable: true, writable: true });

mock.module("@/lib/site-url", () => ({ siteURL: async (site: string, path: string) => `https://test.example/${site}${path}` }));
mock.module("@/services/user-data-sync", () => ({ loadAssetsForUse: async () => {}, localSavedRemotePendingMessage: () => "pending", saveRemoteUserDataNow: async () => {} }));
mock.module("@/stores/canvas/use-canvas-store", () => ({ useCanvasStore: { getState: () => ({ projects: [{ id: "local-copy", projectId: "new-film", updatedAt: "2099-01-01" }] }) } }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter, useLocation } = await import("react-router");
const { apiClient } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { default: DramaCanvasLibrary } = await import("@/pages/drama/canvas-library");
const { DramaStudioCanvasAction } = await import("@/pages/drama/studio-canvas-action");

const film = { id: "film", name: "已有影视项目", type: "short-drama", homeSite: "drama", mainCanvasId: "main", status: "active", revision: 1, updatedAt: "2026-12-07" };
const draft = { ...film, id: "new-film", name: "未建画布项目", mainCanvasId: undefined };
const originalAdapter = apiClient.defaults.adapter;
let calls: Array<{ path: string; method: string; params: unknown; data: unknown }>;
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>;
let releaseRead: (() => void) | undefined;
let deferRead = false;
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 35));
    });
const button = (text: string, scope: Element = host) => [...scope.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.trim() === text)!;
function Location() {
    const location = useLocation();
    return <output data-location>{location.pathname + location.search}</output>;
}

beforeEach(() => {
    dom.location.href = "https://test.example/drama/canvas";
    setActiveUserScope("101");
    useUserStore.setState({ user: { id: "101" } as never, platformIdentity: true, workspaceContext: { userId: "101", workspaceId: "personal", workspaceKind: "personal", workspaceName: "", supported: true, membershipGeneration: 1 } });
    calls = [];
    deferRead = false;
    releaseRead = undefined;
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        const path = config.url!;
        calls.push({ path, method: config.method!, params: config.params, data: config.data });
        let data: unknown;
        if (path === "/workspace/projects") data = { items: [film, draft] };
        else if (path === "/workspace/projects/film")
            data = {
                project: film,
                canvases: [
                    { id: "main", projectId: "film", title: "整剧", role: "main" },
                    { id: "aux", projectId: "film", title: "辅助设定", role: "auxiliary" },
                ],
                content: [],
                materials: [],
                canvasUnitLinks: [],
            };
        else if (path === "/dramas/new-film/canvas") data = { canvasId: "", canvasCount: 0 };
        else if (path === "/workspace/projects/new-film/canvases") data = { id: "created-main", projectId: "new-film", title: "整剧", role: "main", revision: 1 };
        else if (path === "/dramas/film/canvas") {
            if (deferRead)
                await new Promise<void>((resolve) => {
                    releaseRead = resolve;
                });
            data = { canvasId: "main", canvasCount: 2 };
        } else throw new Error(`Unexpected API ${path}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});

afterEach(async () => {
    releaseRead?.();
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    apiClient.defaults.adapter = originalAdapter;
});
afterAll(async () => {
    await dom.happyDOM.abort();
});

test("directory stays read-only until explicitly opening a missing main canvas", async () => {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <MemoryRouter initialEntries={["/canvas"]}>
                    <DramaCanvasLibrary />
                    <Location />
                </MemoryRouter>
            </QueryClientProvider>,
        ),
    );
    await flush();
    expect(calls).toHaveLength(1);
    expect(calls[0].params).toMatchObject({ site: "drama" });
    expect(host.querySelector('a[href="/canvas/main?drama=film"]')).not.toBeNull();
    const cards = host.querySelectorAll("article");
    await act(async () => button("查看辅助画布", cards[0]).click());
    await flush();
    expect(host.querySelector('a[href="/canvas/aux?drama=film"]')).not.toBeNull();
    expect(calls.every((call) => call.method === "get")).toBe(true);
    await act(async () => button("打开整剧画布", cards[1]).click());
    await flush();
    expect(host.querySelector("[data-location]")?.textContent).toBe("/canvas/created-main?drama=new-film");
    const writes = calls.filter((call) => call.method === "post");
    expect(writes).toHaveLength(1);
    expect(writes[0].path).toBe("/workspace/projects/new-film/canvases");
    expect(JSON.parse(writes[0].data as string)).toMatchObject({ role: "main" });
});

test("Studio opens the same canvas without a ticket and account changes cancel navigation", async () => {
    await act(async () => root.render(<DramaStudioCanvasAction project={film} />));
    await act(async () => button("在 Studio 继续创作").click());
    await flush();
    expect(dom.location.href).toBe("https://test.example/studio/canvas/main?drama=film");
    expect(calls.map((call) => call.path)).toEqual(["/dramas/film/canvas"]);
    dom.location.href = "https://test.example/drama/canvas";
    deferRead = true;
    await act(async () => button("在 Studio 继续创作").click());
    await flush();
    expect(releaseRead).toBeDefined();
    setActiveUserScope("202");
    await act(async () => releaseRead!());
    await flush();
    expect(dom.location.pathname).toBe("/drama/canvas");
    expect(host.querySelector('[role="alert"]')).not.toBeNull();
});
