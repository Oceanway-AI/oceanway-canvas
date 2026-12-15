import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Asset } from "@/stores/use-asset-store";

const dom = new Window({ url: "https://studio.example.test/assets" });
for (const [key, value] of Object.entries({
    window: dom,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    HTMLImageElement: dom.HTMLImageElement,
    Image: dom.Image,
    MutationObserver: dom.MutationObserver,
    IntersectionObserver: dom.IntersectionObserver,
    location: dom.location,
    Document: dom.Document,
    localStorage: dom.localStorage,
    sessionStorage: dom.sessionStorage,
    matchMedia: dom.matchMedia.bind(dom),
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
const localforage = (await import("localforage")).default;
localforage.createInstance = () => ({ iterate: async () => undefined, getItem: async () => null, setItem: async (_key: string, value: unknown) => value, removeItem: async () => {} }) as unknown as LocalForage;
localforage.getItem = async <T,>(): Promise<T | null> => null;
localforage.setItem = async <T,>(_key: string, value: T) => value;
localforage.removeItem = async () => {};
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { apiClient } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { AssetLibraryPickerModal } = await import("@/components/assets/asset-library-picker-modal");
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40));
    });
const button = (label: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label.replace(/\s/g, ""))!;
const click = async (element: HTMLElement) => {
    expect(element).toBeTruthy();
    await act(async () => element.click());
    await flush();
};
afterAll(() => dom.happyDOM.abort());

test("empty Platform scope never uses creative cache; explicit selection preserves the local asset ID and switching clears it", async () => {
    const asset: Asset = {
        id: "existing-cross-site",
        title: "跨站文案",
        kind: "text",
        category: "material",
        status: "confirmed",
        coverUrl: "",
        tags: [],
        source: "",
        createdAt: "2026-12-07T00:00:00Z",
        updatedAt: "2026-12-07T00:00:00Z",
        data: { content: "已有内容" },
    };
    const requests: Array<{ method: string; site: string }> = [];
    const adopted: string[][] = [];
    const original = apiClient.defaults.adapter;
    apiClient.defaults.adapter = async (config) => {
        if (config.url === "/materials/assets") {
            requests.push({ method: config.method || "", site: "files" });
            return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items: [], total: "0", limit: 40, page: 1 } } };
        }
        expect(config.url).toBe("/assets");
        requests.push({ method: config.method || "", site: config.params.site });
        const assets = config.params.site === "all" ? [asset] : [];
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { assets, total: assets.length, page: 1, pageSize: 40, hasMore: false, kindCounts: {}, categoryCounts: {}, folderCounts: {} } } };
    };
    setActiveUserScope("scope-user");
    useUserStore.setState({ user: { id: "scope-user" } as never, hydrated: true, platformIdentity: true });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <ConfigProvider theme={{ token: { motion: false } }}>
                        <App>
                            <AssetLibraryPickerModal
                                open
                                remoteLibrary
                                fileSelection
                                acceptRemoteItems
                                multiple={false}
                                items={[{ id: asset.id, remoteAssetId: asset.id, title: asset.title, category: "material", kindLabel: "文本", asset }]}
                                categoryLabels={{ material: "素材" }}
                                mediaKinds={["image", "text"]}
                                onClose={() => {}}
                                confirmLabel={() => "确认引用"}
                                onConfirm={(ids, items) => {
                                    adopted.push(ids);
                                    expect(items?.find((item) => item.id === asset.id)?.remoteAssetId).toBe(asset.id);
                                }}
                            />
                        </App>
                    </ConfigProvider>
                </QueryClientProvider>,
            ),
        );
        await flush();
        expect(requests[0]).toEqual({ method: "get", site: "files" });
        expect(document.querySelector(`.asset-picker-card-action[title="${asset.title}"]`)).toBeNull();
        await click(button("专业资产"));
        const card = document.querySelector<HTMLButtonElement>(`.asset-picker-card-action[title="${asset.title}"]`)!;
        await click(card);
        await click(button("确认引用"));
        expect(adopted).toEqual([[asset.id]]);
        await click(button("全部文件"));
        expect(document.querySelector(`.asset-picker-card-action[title="${asset.title}"]`)).toBeNull();
        expect(button("确认引用").disabled).toBe(true);
        expect(requests.some((request) => request.site === "all")).toBe(true);
        expect(requests.every((request) => request.method === "get")).toBe(true);
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
        apiClient.defaults.adapter = original;
    }
});

test("a free canvas inserts the chosen file version directly without creating a project or professional asset", async () => {
    const { CanvasProjectAssetModal } = await import("@/components/canvas/canvas-project-asset-modal");
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const original = apiClient.defaults.adapter;
    const inserted: unknown[] = [];
    const calls: string[] = [];
    useUserStore.setState({ user: { id: "scope-user" } as never, hydrated: true, platformIdentity: true });
    apiClient.defaults.adapter = async (config) => {
        calls.push(config.method + " " + config.url);
        const data =
            config.url === "/materials/assets"
                ? {
                      items: [{ asset_id: "source", title: "自由画布插图", kind: "image", source_type: "upload", state: "ready", origin_app: "studio", version: { version_id: "v7" }, file: { file_id: "f", byte_length: "120", content_type: "image/png" } }],
                      total: "1",
                      page: 1,
                      limit: 40,
                  }
                : { resource: { id: "image-v7", status: "ready", kind: "image", provider: "platform", width: 32, height: 64 } };
        if (config.method === "post") expect(JSON.parse(config.data)).toEqual({ assetId: "source", versionId: "v7" });
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <ConfigProvider theme={{ token: { motion: false } }}>
                        <App>
                            <CanvasProjectAssetModal
                                open
                                onClose={() => {}}
                                onInsert={(payloads) => {
                                    inserted.push(...payloads);
                                }}
                            />
                        </App>
                    </ConfigProvider>
                </QueryClientProvider>,
            ),
        );
        await flush();
        await click(document.querySelector<HTMLButtonElement>('.asset-picker-card-action[title="自由画布插图"]')!);
        expect(calls).toEqual(["get /materials/assets"]);
        await click(button("引入已选资产（1）"));
        expect(inserted).toMatchObject([{ kind: "image", storageKey: "resource:image-v7" }]);
        expect(calls).toEqual(["get /materials/assets", "post /resources/adopt"]);
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
        apiClient.defaults.adapter = original;
    }
});

test("the real library defaults to authorized files, keeps site assets separate, and drops previous membership results", async () => {
    const { MemoryRouter } = await import("react-router");
    const { default: AssetsPage } = await import("@/pages/assets");
    const original = apiClient.defaults.adapter;
    const calls: string[] = [];
    const workspaceContext = { userId: "scope-user", workspaceId: "personal", workspaceName: "", workspaceKind: "personal" as const, supported: true, membershipGeneration: 1 };
    useUserStore.setState({ user: { id: "scope-user" } as never, hydrated: true, platformIdentity: true, workspaceContext });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let hasAccess = true;
    apiClient.defaults.adapter = async (config) => {
        const path = config.url || "";
        calls.push(config.method + " " + path);
        if (path === "/materials/assets" && !hasAccess) return { config, headers: {}, status: 200, statusText: "OK", data: { code: 403, data: null, msg: "unavailable" } };
        const data =
            path === "/materials/assets"
                ? {
                      items: [
                          {
                              asset_id: "img",
                              title: "跨端原图",
                              kind: "image",
                              source_type: "upload",
                              state: "ready",
                              origin_app: "studio",
                              version: { version_id: "img-v1" },
                              file: { file_id: "f", byte_length: "120", content_type: "image/png" },
                              tags: [],
                          },
                      ],
                      total: "1",
                      page: 1,
                      limit: 40,
                  }
                : path === "/asset-folders"
                  ? { folders: [] }
                  : { assets: [], total: 0, categoryCounts: {}, kindCounts: {}, folderCounts: {} };
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
    const choose = (title: string) => click([...host.querySelectorAll<HTMLElement>("label")].find((item) => item.textContent === title)!);
    try {
        await act(async () =>
            root.render(
                <MemoryRouter initialEntries={["/assets"]}>
                    <QueryClientProvider client={client}>
                        <ConfigProvider theme={{ token: { motion: false } }}>
                            <App>
                                <AssetsPage />
                            </App>
                        </ConfigProvider>
                    </QueryClientProvider>
                </MemoryRouter>,
            ),
        );
        await flush();
        expect(host.textContent).toContain("1 个文件");
        expect(host.textContent).toContain("跨端原图");
        expect(calls.sort()).toEqual(["get /materials/assets", "get /materials/storage"]);
        await choose("专业资产");
        expect(host.textContent).not.toContain("跨端原图");
        expect(calls).toContain("get /assets");
        await choose("全部文件");
        expect(host.textContent).toContain("跨端原图");
        hasAccess = false;
        await act(async () => useUserStore.setState({ workspaceContext: { ...workspaceContext, membershipGeneration: 2 } }));
        await flush();
        expect(host.textContent).not.toContain("跨端原图");
        expect(calls.filter((call) => call === "get /materials/assets")).toHaveLength(3);
        expect(calls.every((call) => call.startsWith("get "))).toBe(true);
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
        apiClient.defaults.adapter = original;
    }
});
