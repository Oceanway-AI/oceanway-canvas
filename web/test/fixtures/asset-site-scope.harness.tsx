import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Asset } from "@/stores/use-asset-store";

const dom = new Window({ url: "https://studio.example.test/assets" });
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

test("empty current scope never uses all-site cache; all scope keeps the same asset ID and clears selection on return", async () => {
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
                                acceptRemoteItems
                                multiple={false}
                                items={[{ id: asset.id, remoteAssetId: asset.id, title: asset.title, category: "material", kindLabel: "文本", asset }]}
                                categoryLabels={{ material: "素材" }}
                                mediaKinds={["text"]}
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
        expect(requests[0]).toEqual({ method: "get", site: "current" });
        expect(document.querySelector(`.asset-picker-card-action[title="${asset.title}"]`)).toBeNull();
        await click(button("跨站可用素材"));
        const card = document.querySelector<HTMLButtonElement>(`.asset-picker-card-action[title="${asset.title}"]`)!;
        await click(card);
        await click(button("确认引用"));
        expect(adopted).toEqual([[asset.id]]);
        await click(button("本站素材"));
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
