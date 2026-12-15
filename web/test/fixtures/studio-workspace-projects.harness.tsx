import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { WorkspaceProjectDetail, WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import type { AssetLibraryPickerItem } from "@/components/assets/asset-library-picker-modal";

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

let siteRequests: Array<{ site: string; path: string }> = [];
const siteLinks = await import("@/lib/site-url");
mock.module("@/lib/site-url", () => ({
    ...siteLinks,
    siteURL: async (site: string, path: string) => {
        siteRequests.push({ site, path });
        return `https://${site}.example.test${path}`;
    },
}));
// The shared picker has its own interaction tests; exercise this page's explicit relation write.
mock.module("@/components/assets/asset-library-picker-modal", () => ({
    AssetLibraryPickerModal: ({ onConfirm }: { onConfirm: (ids: string[], items: AssetLibraryPickerItem[]) => Promise<void> }) => (
        <button onClick={() => void onConfirm(["asset-existing"], [{ id: "asset-existing", remoteAssetId: "asset-existing", title: "已有文案", category: "material", kindLabel: "文本" }])}>选择已有素材</button>
    ),
}));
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
const { default: Projects } = await import("@/pages/studio/projects");
const { default: ProjectDetail } = await import("@/pages/studio/project-detail");

const updatedAt = "2026-12-07T01:00:00Z";
const general: WorkspaceProjectSummary = { id: "project-general", name: "通用项目", type: "general", homeSite: "studio", status: "active", revision: 1, updatedAt, mainCanvasId: "canvas-main" };
const drama: WorkspaceProjectSummary = { id: "project-film", name: "影视项目", type: "short-drama", homeSite: "drama", status: "active", revision: 1, updatedAt, mainCanvasId: "canvas-film" };
let detail: WorkspaceProjectDetail;
let requests: Array<{ method: string; path: string; data: Record<string, unknown> }>;
let location = "";
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>;
const adapter = apiClient.defaults.adapter;
const button = (label: string, container: ParentNode = document) => [...container.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label.replace(/\s/g, ""))!;
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 35));
    });
const click = async (element: HTMLElement) => {
    expect(element).toBeTruthy();
    await act(async () => element.click());
    await flush();
};
async function input(label: string, value: string) {
    const field = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[aria-label="${label}"]`)!;
    await act(async () => {
        const prototype = field.tagName === "TEXTAREA" ? dom.HTMLTextAreaElement.prototype : dom.HTMLInputElement.prototype;
        Object.getOwnPropertyDescriptor(prototype, "value")!.set!.call(field, value);
        field.dispatchEvent(new Event("input", { bubbles: true }));
    });
}
function LocationProbe() {
    const current = useLocation();
    location = current.pathname + current.search;
    return null;
}
async function render(entry: string) {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <MemoryRouter initialEntries={[entry]}>
                            <Routes>
                                <Route path="/projects" element={<Projects />} />
                                <Route path="/projects/:projectId" element={<ProjectDetail />} />
                                <Route path="/canvas/:canvasId" element={<div>原画布编辑器</div>} />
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
beforeEach(() => {
    requests = [];
    siteRequests = [];
    location = "";
    detail = { project: { ...general }, content: [], materials: [], canvasUnitLinks: [], canvases: [{ id: "canvas-main", projectId: general.id, title: "主创作画布", role: "main", revision: 1, updatedAt }] };
    setActiveUserScope("studio-test-user");
    useUserStore.setState({
        user: { id: "studio-test-user" } as never,
        platformIdentity: true,
        hydrated: false,
        workspaceContext: { userId: "studio-test-user", workspaceId: "personal", workspaceKind: "personal", workspaceName: "", supported: true, membershipGeneration: 1 },
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? (JSON.parse(String(config.data)) as Record<string, unknown>) : {};
        requests.push({ method: config.method || "", path: config.url || "", data: body });
        let data: unknown;
        if (config.url === "/materials/assets" && config.method === "get") {
            expect(config.params).toMatchObject({ project_id: general.id, project_app: general.homeSite });
            if (config.params.source_type) expect(config.params).toMatchObject({ source_type: "generation", usage: "origin" });
            data = { items: [], total: "0" };
        } else if (config.url === "/workspace/projects" && config.method === "get") data = { items: [general, drama] };
        else if (config.url === "/workspace/projects" && config.method === "post") {
            detail = { project: { ...general, id: "created-project", name: String(body.name), mainCanvasId: undefined }, content: [], materials: [], canvases: [], canvasUnitLinks: [] };
            data = detail.project;
        } else if (config.url === `/workspace/projects/${detail.project.id}`) data = structuredClone(detail);
        else if (config.url === `/projects/${general.id}/units` && config.method === "post") {
            const unit = { id: "content-one", projectId: general.id, kind: String(body.kind), title: String(body.title), sourceText: String(body.sourceText), wordCount: 4, status: "draft", position: 0, revision: 1, createdAt: updatedAt, updatedAt };
            detail.content = [unit];
            data = { unit };
        } else if (config.url === `/projects/${general.id}/assets` && config.method === "post") {
            detail.materials = [{ id: String(body.assetId), title: String(body.title), mediaType: "text", category: "material", status: "active", versionCount: 1, usages: [], position: 0, updatedAt, previewText: "既有素材内容" }];
            data = { asset: detail.materials[0] };
        } else if (config.url === `/workspace/projects/${general.id}/canvases` && config.method === "post") {
            data = { id: "canvas-aux", projectId: general.id, title: body.title, role: body.role, revision: 1, updatedAt };
        } else if (config.url === "/sites") data = { studio: "https://studio.example/dev", drama: "https://drama.example/drama", commerce: "https://commerce.example" };
        else if (config.url === "/workspace/assets/asset-existing/usage")
            data = {
                items: [
                    { project: general, linked: true, locations: [{ kind: "canvas", canvasId: "canvas-aux", nodeId: "manual" }] },
                    {
                        project: drama,
                        linked: true,
                        locations: [
                            { kind: "history", episodeId: "e1", episodeNumber: 1, segmentId: "seg2", segmentIndex: 1, version: 3, position: 2 },
                            { kind: "cast", castId: "look", name: "日装" },
                        ],
                        incomplete: true,
                    },
                    { project: { ...drama, id: "ref" }, linked: true, locations: [] },
                ],
            };
        else throw new Error(`Unexpected request ${config.method} ${config.url}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    apiClient.defaults.adapter = adapter;
});
afterAll(() => dom.happyDOM.abort());

test("list defaults to the professional site's real project and keeps Studio canvas entry explicit", async () => {
    await render("/projects");
    expect(host.querySelector('[data-project-id="project-film"]')).not.toBeNull();
    const canvasLink = [...host.querySelectorAll<HTMLAnchorElement>("a")].find((item) => item.textContent === "在 Studio 编辑主画布")!;
    expect(canvasLink.getAttribute("href")).toBe("/canvas/canvas-film?projectId=project-film&drama=project-film");
    await click(button("在 Drama 打开"));
    expect(siteRequests).toEqual([{ site: "drama", path: "/projects/project-film" }]);
    expect(requests.every((request) => request.method === "get")).toBe(true);
});

test("creating a general project opens its project ID without implicitly creating a canvas", async () => {
    await render("/projects");
    await click(button("新建项目"));
    await input("项目名称", "新品灵感");
    await click(button("创建项目"));
    expect(location).toBe("/projects/created-project");
    expect(requests.filter((request) => request.method === "post")).toEqual([{ method: "post", path: "/workspace/projects", data: { name: "新品灵感", type: "general" } }]);
    expect(button("创建主画布")).toBeTruthy();
});

test("project content, existing material references and auxiliary canvases use the same owning project", async () => {
    await render(`/projects/${general.id}`);
    expect(requests.every((request) => request.method === "get")).toBe(true);
    await click(button("添加内容"));
    await input("内容标题", "创作说明");
    await input("内容正文", "新的文案");
    await click(button("保存内容"));
    expect(host.querySelector('[data-content-id="content-one"]')?.textContent).toContain("创作说明");
    await click([...host.querySelectorAll<HTMLElement>('[role="tab"]')].find((item) => item.textContent?.startsWith("项目素材"))!);
    const selectView = (label: string) => click([...host.querySelectorAll<HTMLElement>("label")].find((item) => item.textContent?.startsWith(label))!);
    expect(host.textContent).toContain("暂无已同步文件");
    await selectView("生成结果");
    expect(host.textContent).toContain("暂无本项目生成的文件");
    expect(requests.filter((r) => r.path === "/materials/assets").map((r) => r.method)).toEqual(["get", "get"]);
    await selectView("项目引用");
    await click(button("添加项目素材"));
    await click(button("选择已有素材"));
    expect(host.querySelector('[data-material-id="asset-existing"]')).not.toBeNull();
    expect(requests.some((r) => r.path.endsWith("/usage"))).toBe(false);
    await click(button("使用位置"));
    await flush();
    expect(document.body.textContent).toContain("仅作参考");
    expect(document.body.textContent).toContain("部分历史或关联记录无法核实");
    expect(document.body.textContent).toContain("第 1 集 · 第 2 段 · 视频 V3 · 参考图 2");
    const urls = Array.from(document.querySelectorAll<HTMLAnchorElement>('a[target="_blank"]')).map((a) => a.href);
    expect(urls).toContain("https://studio.example/dev/canvas/canvas-aux?projectId=project-general&focusNode=manual");
    expect(urls).toContain("https://drama.example/drama/projects/project-film?view=cast&cast=look");
    expect(urls).toContain("https://drama.example/drama/projects/project-film/e/e1?tab=board&layout=console&segmentId=seg2&segment=1");
    expect(requests.filter((r) => r.path.endsWith("/usage")).map((r) => r.method)).toEqual(["get"]);
    await click(document.querySelector<HTMLButtonElement>(".ant-modal-close")!);
    await click([...host.querySelectorAll<HTMLElement>('[role="tab"]')].find((item) => item.textContent?.startsWith("画布"))!);
    expect(host.querySelector('[data-canvas-id="canvas-main"]')).not.toBeNull();
    await click(button("新建辅助画布"));
    await input("画布名称", "备选构图");
    await click(button("创建并打开"));
    expect(location).toBe(`/canvas/canvas-aux?projectId=${general.id}`);
    expect(detail.project.mainCanvasId).toBe("canvas-main");
    expect(requests.filter((request) => request.method === "post")).toEqual([
        { method: "post", path: `/projects/${general.id}/units`, data: { kind: "chapter", title: "创作说明", sourceText: "新的文案" } },
        { method: "post", path: `/projects/${general.id}/assets`, data: { assetId: "asset-existing", category: "material", title: "已有文案", source: "uploaded" } },
        { method: "post", path: `/workspace/projects/${general.id}/canvases`, data: { title: "备选构图", role: "auxiliary" } },
    ]);
});
