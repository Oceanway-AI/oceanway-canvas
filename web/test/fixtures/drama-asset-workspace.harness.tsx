import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaCast, DramaSummary, DramaTake } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.example.test/projects/work?view=cast" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLSelectElement: dom.HTMLSelectElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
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
const { act, useState } = await import("react");
mock.module("@/components/cached-resource-image", () => ({ CachedResourceImage: ({ storageKey, alt }: { storageKey: string; alt: string }) => <img data-resource={storageKey} alt={alt} /> }));
mock.module("@/components/layout/studio-account-bar", () => ({ StudioAccountBar: () => null }));
const localforage = (await import("localforage")).default;
const stored = new Map<string, unknown>();
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => stored.get(key) ?? null,
        setItem: async (key: string, value: unknown) => {
            stored.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            stored.delete(key);
        },
        iterate: async () => {},
    }) as unknown as LocalForage;
localforage.getItem = async <T,>(): Promise<T | null> => null;
localforage.setItem = async <T,>(_key: string, value: T) => value;
localforage.removeItem = async () => {};
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { CastPanel } = await import("@/pages/projects/studio/panels");
const { ProductionHeader } = await import("@/pages/projects/original/production-workspace");
const { DramaEditContext, useDramaEditGuard } = await import("@/pages/projects/studio/edit-guard");
const { createMemoryRouter, RouterProvider, useSearchParams } = await import("react-router");
const { dramaKeys } = await import("@/lib/drama/drama-query-keys");
const { useUserStore } = await import("@/stores/use-user-store");
const { useGlobalAgentStore } = await import("@/stores/use-global-agent-store");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { apiClient } = await import("@/services/api/request");
const api = await import("@/services/api/drama");

const cast = (id: string, kind: DramaCast["kind"], name: string, extra: Partial<DramaCast> = {}): DramaCast => ({
    id,
    projectId: "work",
    assetId: `asset-${id}`,
    assetVersionId: `version-${id}`,
    revision: 2,
    kind,
    name,
    aliasesJson: "[]",
    role: "",
    description: "",
    appearance: `${name}的描述`,
    imagePrompt: `${name}的图片提示词`,
    voiceInstructions: "",
    importance: 0,
    imageVersion: 2,
    imageResourceId: `${id}-current`,
    imageStatus: "ready",
    locked: false,
    position: 0,
    ...extra,
});
const rows = [cast("hero", "character", "陈观"), cast("second", "character", "李青"), cast("look", "character", "陈观", { parentId: "hero", lookName: "夜行", imageResourceId: "look-image" }), cast("scene", "scene", "院落"), cast("prop", "prop", "信封")];
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>, router: ReturnType<typeof createMemoryRouter>;
let selected: string;
let setRows: (rows: DramaCast[]) => void;
let releases: number;
let writes: Array<{ path?: string; method?: string }>;
let reads: string[];
let promptPreviews: Array<{ path: string; input: Record<string, unknown> }>;
const adapter = apiClient.defaults.adapter;
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30));
    });
const button = (label: string, scope: ParentNode = host) => [...scope.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.getAttribute("aria-label") === label || item.textContent?.replace(/\s/g, "") === label)!;
const click = async (label: string, scope: ParentNode = host) => {
    expect(button(label, scope)).toBeDefined();
    await act(async () => button(label, scope).click());
    await flush();
};
async function fill(label: string, text: string, scope: ParentNode = host) {
    const input = scope.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[aria-label="${label}"]`)!;
    const prototype = input.tagName === "TEXTAREA" ? dom.HTMLTextAreaElement.prototype : dom.HTMLInputElement.prototype;
    await act(async () => {
        Object.getOwnPropertyDescriptor(prototype, "value")!.set!.call(input, text);
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
}
async function metadata() {
    if (button("形象资料与更多操作").getAttribute("aria-expanded") !== "true") await click("形象资料与更多操作");
}
async function history() {
    const summary = [...host.querySelectorAll<HTMLElement>("details > summary")].find((item) => item.textContent?.trim() === "更换")!;
    expect(summary).toBeDefined();
    await act(async () => summary.click());
    await click("历史记录");
}
function Page({ initialRows }: { initialRows: DramaCast[] }) {
    const [params, setParams] = useSearchParams();
    const focus = params.get("cast") || "";
    const setFocus = (id: string) => setParams(id ? { view: "cast", cast: id } : { view: "cast" });
    const { barrier, dialog } = useDramaEditGuard("work");
    const [cast, updateCast] = useState(initialRows);
    selected = focus;
    setRows = updateCast;
    return (
        <DramaEditContext value={barrier}>
            {focus ? <ProductionHeader title="合成作品" stage="assets" context={{ title: "资产详情", backLabel: "返回资产列表", onBack: () => setFocus("") }} onStage={() => {}} onSettings={() => {}} canvas={null} tools={[]} /> : null}
            <CastPanel
                projectId="work"
                productionRevision={4}
                cast={cast}
                ratios={{ character: "16:9" }}
                focusId={focus}
                assetsPending
                releasing={false}
                onFocus={setFocus}
                onOpenInbox={() => {}}
                onChanged={() => {}}
                onReleaseAssets={() => {
                    releases++;
                }}
                onOpenCanvas={() => {}}
            />
            {dialog}
        </DramaEditContext>
    );
}
async function render(initial = "", initialRows = rows) {
    router = createMemoryRouter([{ path: "/projects/work", element: <Page initialRows={initialRows} /> }], { initialEntries: [`/projects/work?view=cast${initial ? `&cast=${encodeURIComponent(initial)}` : ""}`] });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <div className="drama-root">
                            <RouterProvider router={router} />
                        </div>
                    </App>
                </ConfigProvider>
            </QueryClientProvider>,
        ),
    );
    await flush();
}
beforeEach(() => {
    stored.clear();
    releases = 0;
    writes = [];
    reads = [];
    promptPreviews = [];
    setActiveUserScope("asset-user");
    useUserStore.setState({ user: { id: "asset-user" } as never, platformIdentity: false, workspaceContext: null });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    client.setQueryData(dramaKeys.summary("work"), {
        production: { settings: { models: { image: { channelId: "platform", modelKey: "published-image" }, characterImage: { channelId: "platform", modelKey: "character-image" } }, assets: { characterRatio: "16:9", resolution: "2k" } } },
    } as DramaSummary);
    apiClient.defaults.adapter = async (config) => {
        if (config.method === "post" && config.url === "/resources/access") {
            const requests = JSON.parse(config.data) as Array<{ resourceId: string; purpose: string; variant: string }>;
            if (requests.length > 0 && requests.every(({ resourceId, purpose }) => resourceId === "look-image" && purpose === "display")) {
                reads.push(config.url);
                const items = requests.map(({ resourceId, variant }) => ({
                    resourceId,
                    access: { resourceId, url: "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==", requestedVariant: variant, actualVariant: variant, delivery: "cdn" },
                }));
                return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items } } };
            }
        }
        if (config.method === "post" && config.url?.endsWith("/image-prompt")) {
            promptPreviews.push({ path: config.url, input: JSON.parse(config.data || "{}") });
            return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { imagePrompt: `免费预览 ${config.url}`, imageStyleId: "", imageStyleName: "", imageStylePrompt: "" } } };
        }
        if (config.method !== "get") {
            writes.push({ method: config.method, path: config.url });
            throw new Error("unexpected write");
        }
        reads.push(config.url || "");
        let data: unknown;
        if (config.url?.endsWith("/impact")) data = { episodes: 1, segments: 2, items: [] };
        else if (config.url === "/assets" && config.params?.referenceProjectId === "work" && config.params?.site === "all") {
            const assets = ["text", "audio", "image", "video"].map((kind) => ({
                id: kind + "-ref",
                title: "样例" + kind,
                coverUrl: "",
                kind,
                category: "material",
                status: "confirmed",
                tags: [],
                createdAt: "2026-12-01",
                updatedAt: "2026-12-01",
                source: "uploaded",
                data: kind === "text" ? { content: "保留原文" } : { storageKey: "resource:" + kind, url: "", dataUrl: "", width: 240, height: 160, bytes: 60, mimeType: kind === "image" ? "image/png" : kind === "audio" ? "audio/mpeg" : "video/mp4" },
            }));
            data = { assets, kindCounts: { text: 1, audio: 1, image: 1, video: 1 }, categoryCounts: { material: 4 }, folderCounts: {}, page: 1, pageSize: 24, total: 4, hasMore: false };
        } else if (config.url === "/sites") data = { studio: "https://studio.example", drama: "https://drama.example/drama", commerce: "https://shop.example" };
        else if (config.url === "/workspace/assets/asset-look/usage")
            data = {
                freeCanvases: [{ id: "solo", title: "合成作品", nodes: ["hand"], materialSync: "pending" }],
                items: [
                    {
                        materialSync: "failed",
                        project: { id: "work", homeSite: "drama", name: "合成作品", mainCanvasId: "main" },
                        linked: true,
                        locations: [
                            { kind: "cast", name: "陈观 · 夜行", castId: "look" },
                            { kind: "canvas", name: "同名", canvasId: "aux", nodeId: "m1" },
                            { kind: "canvas", name: "同名", canvasId: "main", nodeId: "m2" },
                            { kind: "history", version: 1, position: 2, segmentIndex: 1, episodeNumber: 1, episodeId: "e", segmentId: "s" },
                        ],
                    },
                ],
            };
        else if (config.url === "/voice-profiles") data = { profiles: [] };
        else if (config.url === "/dramas/work/takes")
            data = {
                takes: [
                    { id: "old-take", resourceId: "hero-old", version: 1, current: false, source: "pipeline", createdAt: "2026-12-03T00:00:00Z" },
                    { id: "new-take", resourceId: "hero-current", version: 2, current: true, source: "pipeline", createdAt: "2026-12-04T00:00:00Z" },
                ] as DramaTake[],
            };
        else throw new Error(`unexpected read ${config.url}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    router?.dispose();
    client.clear();
    host.remove();
    mock.restore();
    apiClient.defaults.adapter = adapter;
    expect(writes).toEqual([]);
    expect(releases).toBe(0);
});
afterAll(() => dom.happyDOM.abort());

test("project references open on demand and keep all four media types separate from required cards", async () => {
    await render();
    expect(reads).not.toContain("/assets");
    await click("项目素材");
    await flush();
    expect(reads.filter((path) => path === "/assets")).toHaveLength(1);
    for (const kind of ["text", "audio", "image", "video"]) expect(button("预览 样例" + kind, document), document.body.textContent?.slice(-220)).toBeDefined();
    await click("预览 样例text", document);
    expect(document.body.textContent).toContain("保留原文");
    expect(host.querySelectorAll(".production-asset-card")).toHaveLength(2);
    expect(reads.some((path) => path.endsWith("/usage"))).toBe(false);
});
test("look usage opens the exact card or segment without replacing the edited page", async () => {
    await render("look");
    await click("使用位置");
    await flush();
    expect(reads).toContain("/workspace/assets/asset-look/usage");
    expect(document.querySelector('a[href="https://drama.example/drama/projects/work?view=cast&cast=look"]')).toBeTruthy();
    expect(document.querySelector('a[href="https://studio.example/canvas/solo?focusNode=hand"]')).toBeTruthy();
    expect(document.querySelector('a[href="https://drama.example/drama/canvas/aux?projectId=work&drama=work&focusNode=m1"]')?.textContent).toContain("辅助画布 · 同名 · m1");
    expect(document.querySelector('a[href*="focusNode=m2"]')?.textContent).toContain("主画布 · 同名 · m2");
    expect(document.body.textContent).toContain("目录待同步");
    expect(document.body.textContent).toContain("目录同步失败");
    expect(document.querySelector('a[href*="segmentId=s"]')?.textContent).toContain("视频 V1 · 参考图 2");
    expect(router.state.location.search).toContain("cast=look");
});
test("library uses three categories and shows character appearances without opening an editor", async () => {
    await render();
    expect([...host.querySelectorAll('[role="tab"]')].map((item) => item.textContent)).toEqual(["角色2", "场景1", "道具1"]);
    expect(host.querySelectorAll("article")).toHaveLength(2);
    expect(host.querySelector('[aria-label="陈观的造型"]')).not.toBeNull();
    expect(host.querySelector('[aria-label="资产详情"]')).toBeNull();
    expect(reads).toEqual([]);
});
test("image placeholders follow each cast and look, separating queued retries, active work and failures", async () => {
    client.setQueryData(dramaKeys.resource("work", "live-content"), {
        jobs: [
            { job: { kind: "cast_image", status: "queued", castId: "look", autoRetry: 1, wait: "等待配额" } },
            { job: { kind: "cast_image", status: "failed", castId: "second", error: "绘图服务不可用" } },
            { job: { kind: "cast_image", status: "queued", castId: "hero", wait: "等待账号空位" } },
        ],
    });
    await render("", [
        cast("hero", "character", "陈观", { imageStatus: "running", imageResourceId: "" }),
        cast("second", "character", "李青", { imageStatus: "failed", imageResourceId: "" }),
        cast("look", "character", "陈观", { imageStatus: "queued", imageResourceId: "", parentId: "hero", lookName: "夜行" }),
        cast("third", "character", "赵齐", { imageStatus: "running", imageResourceId: "" }),
        cast("fourth", "character", "李四", { imageStatus: "draft", imageResourceId: "" }),
        cast("old", "character", "林舟", { imageStatus: "running" }),
    ]);
    const card = (id: string) => host.querySelector(`[data-asset-group="${id}"]`)!;
    expect(card("hero").textContent).toContain("排队中");
    expect(card("hero").textContent).toContain("等待重试");
    expect(card("hero").querySelector(".oceanway-loader")).toBeNull();
    expect(card("second").querySelector(".is-failed")?.textContent).toContain("生成失败");
    expect(card("second").querySelector(".oceanway-loader")).toBeNull();
    expect(card("third").querySelector(".oceanway-loader")).not.toBeNull();
    expect(card("fourth").textContent).toContain("待生成");
    expect(card("old").querySelector(".drama-asset-state")?.textContent).toContain("生成中");
    expect(reads).toEqual([]);
    expect(host.querySelector(".drama-asset-library-filters")?.textContent).toContain("等待中");
    await click("等待中1");
    expect(host.querySelectorAll(".production-asset-card")).toHaveLength(1);
    expect(card("hero")).not.toBeNull();
});
test("running image generation does not trap navigation in the detail workspace", async () => {
    await render("hero");
    await act(async () => setRows(rows.map((item) => (item.id === "hero" ? { ...item, imageStatus: "running" } : item))));
    expect(button("返回资产列表").disabled).toBe(false);
    await click("切换资产 李青");
    expect(selected).toBe("second");
});
test("name search includes child appearances and categories remain independent", async () => {
    await render();
    await fill("搜索资产名称", "夜行");
    expect(host.querySelectorAll("article")).toHaveLength(1);
    expect(button("编辑陈观")).toBeDefined();
    await click("场景1");
    expect(host.querySelector<HTMLInputElement>('[aria-label="搜索资产名称"]')?.value).toBe("");
    expect(button("编辑院落")).toBeDefined();
    await click("道具1");
    expect(button("编辑信封")).toBeDefined();
});
test("selected character opens the preview and compact prompt editor with metadata controls", async () => {
    await render();
    await click("编辑陈观");
    expect(selected).toBe("hero");
    expect(host.querySelector('[aria-label="资产详情"]')).not.toBeNull();
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-current");
    expect(host.querySelector(".drama-composer-model")?.textContent).toContain("character-image");
    expect(host.querySelector('[aria-label="图片规格"]')?.textContent).toContain("16:9");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe(rows[0]!.imagePrompt);
    expect(host.querySelector('[aria-label="外貌描述"]')).toBeNull();
    expect(host.querySelector('[aria-label="角色造型序列"]')?.querySelectorAll(".drama-asset-appearance-card")).toHaveLength(2);
    expect(button("新增子形象")).toBeDefined();
    expect(button("重新生成")).toBeDefined();
    await click("编辑基础造型资料");
    expect(document.querySelector("section.drama-asset-advanced h4")?.textContent).toContain("当前资产高级设置");
    expect(document.querySelector("details.drama-asset-advanced")).toBeNull();
    expect(button("编辑资产资料与素材", document)).toBeDefined();
    expect(button("保存设定", document).disabled).toBe(true);
    expect(button("添加造型", document)).toBeDefined();
    expect(reads.filter((path) => path.includes("takes"))).toHaveLength(0);
});
test("history is preview only and returning current restores the effective image", async () => {
    await render("hero");
    await history();
    expect(reads.some((path) => path === "/dramas/work/takes")).toBe(true);
    await click("预览 V1，不切换当前版本");
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-old");
    expect(selected).toBe("hero");
    expect([...host.querySelectorAll("button")].some((item) => item.textContent?.includes("设为当前"))).toBe(false);
    await click("返回当前形象");
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-current");
});
test("current preview follows a newly adopted image while explicit history stays fixed", async () => {
    await render("hero");
    await history();
    await click("预览当前版本 V2");
    await act(async () => setRows(rows.map((item) => (item.id === "hero" ? { ...item, imageResourceId: "hero-updated", imageVersion: 3 } : item))));
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-updated");
    expect(host.querySelector(".drama-asset-current-image")).toBeNull();
    await click("预览 V1，不切换当前版本");
    await act(async () => setRows(rows.map((item) => (item.id === "hero" ? { ...item, imageResourceId: "hero-latest", imageVersion: 4 } : item))));
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-old");
    expect(host.querySelector(".drama-asset-preview-tools")?.textContent).toContain("历史 V1");
    await click("返回当前形象");
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:hero-latest");
});
test("appearance selection keeps the original cast identity and does not create children", async () => {
    spyOn(api, "listDramaCast").mockResolvedValue({ cast: rows });
    await render("hero");
    await click("切换到夜行");
    expect(selected).toBe("look");
    await click("编辑夜行资料");
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:look-image");
    expect(button("删除造型", document)).toBeDefined();
    await click("编辑资产资料与素材", document);
    const current = document.querySelector<HTMLSelectElement>('[aria-label="当前资产形象"]')!;
    expect(current.value).toBe("look");
    expect(current.selectedOptions[0]?.textContent).toBe("夜行");
    await act(async () => document.querySelector<HTMLButtonElement>(".ant-modal-close")!.click());
    await flush();
    await click("切换到基础造型");
    expect(selected).toBe("hero");
});
test("failed dirty save blocks sibling navigation and keeps the original input", async () => {
    const save = spyOn(api, "updateDramaCast").mockRejectedValue(new Error("save conflict"));
    await render("hero");
    await fill("生成提示词", "本地新描述");
    await click("切换资产 李青");
    expect(save).toHaveBeenCalledWith("work", "hero", { expectedRevision: 2, imagePrompt: "本地新描述" });
    expect(selected).toBe("hero");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("本地新描述");
});
test("a late successful save cannot replace input edited while switching assets", async () => {
    let finish!: (value: { cast: DramaCast }) => void;
    const save = spyOn(api, "updateDramaCast").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await render("hero");
    await fill("生成提示词", "切换前版本");
    await click("切换资产 李青");
    expect(selected).toBe("hero");
    expect(save).toHaveBeenCalledWith("work", "hero", { imagePrompt: "切换前版本", expectedRevision: 2 });
    await fill("生成提示词", "保存期间新输入");
    await act(async () => finish({ cast: { ...rows[0]!, revision: 3, imagePrompt: "切换前版本" } }));
    await flush();
    expect(save).toHaveBeenCalledTimes(1);
    expect(selected).toBe("hero");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("保存期间新输入");
    await click("返回资产列表");
    expect(button("保存后离开", document)).toBeDefined();
    expect(selected).toBe("hero");
});
test("returning to grid saves dirty input before navigating without generating", async () => {
    const save = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: { ...rows[0]!, revision: 3, imagePrompt: "已保存描述" } });
    await render("hero");
    await fill("生成提示词", "已保存描述");
    expect(host.querySelectorAll('[aria-label="返回资产列表"]')).toHaveLength(1);
    await click("返回资产列表");
    expect(save).not.toHaveBeenCalled();
    expect(selected).toBe("hero");
    await click("保存后离开", document);
    expect(save).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledWith("work", "hero", { expectedRevision: 2, imagePrompt: "已保存描述" });
    expect(selected).toBe("");
    expect(host.querySelector('[aria-label="资产详情"]')).toBeNull();
    expect(host.querySelectorAll("article")).toHaveLength(2);
});
test("polling a new revision retains dirty fields and makes save unavailable", async () => {
    await render("scene");
    await fill("生成提示词", "本地院落");
    await act(async () => setRows(rows.map((item) => (item.id === "scene" ? { ...item, revision: 3, imagePrompt: "另一版本" } : item))));
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("本地院落");
    expect(host.textContent).toContain("该设定已有新版本");
    await metadata();
    expect(button("保存设定", document).disabled).toBe(true);
    expect(host.querySelector('[aria-label="角色造型序列"]')).toBeNull();
});
test("aliases are searchable but independent roots never merge or save over the other character", async () => {
    const alias = cast("alias-root", "character", "主角", { aliasesJson: '["陈观"]' });
    const save = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: { ...alias, revision: 3, imagePrompt: "新外观" } });
    await render();
    await act(async () => setRows([...rows, alias]));
    expect([...host.querySelectorAll("article[data-asset-group]")].map((item) => item.getAttribute("data-asset-group"))).toEqual(["hero", "second", "alias-root"]);
    await fill("搜索资产名称", "陈观");
    expect(host.querySelectorAll("article[data-asset-group]")).toHaveLength(2);
    expect(button("编辑陈观")).toBeDefined();
    await click("编辑主角");
    expect(selected).toBe(alias.id);
    expect(host.querySelector(".drama-asset-visual-head h2")?.textContent).toContain("主角");
    expect(host.querySelectorAll(".drama-asset-appearance-card")).toHaveLength(1);
    await fill("生成提示词", "新外观");
    await metadata();
    await click("保存设定", document);
    expect(save).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledWith("work", alias.id, { imagePrompt: "新外观", expectedRevision: 2 });
    await click("层级视图");
    expect(host.querySelector('[data-appearance-node="alias-root"]')).not.toBeNull();
    expect(host.querySelector('[data-child="alias-root"]')).toBeNull();
    expect(host.querySelector('[data-appearance-node="hero"]')).toBeNull();
});
test("same-group appearance changes retain history layout but isolate historical preview", async () => {
    const takes = spyOn(api, "listDramaTakes").mockResolvedValue({ takes: [{ id: "old-hero", resourceId: "hero-old", version: 1, current: false, source: "pipeline", createdAt: "2026-12-03T00:00:00Z" } as DramaTake] });
    await render("hero");
    await history();
    await click("预览 V1，不切换当前版本");
    await click("层级视图");
    await click("切换到夜行");
    expect(host.querySelector('[aria-label="层级视图"]')?.getAttribute("aria-pressed")).toBe("true");
    expect(host.querySelector('[aria-label="图片历史"]')).not.toBeNull();
    expect(host.querySelector(".drama-asset-preview img")?.getAttribute("data-resource")).toBe("resource:look-image");
    expect(takes).toHaveBeenCalledWith("work", "look", "cast", expect.anything());
});
test("orphan appearances remain visible and tree does not drop deeper descendants", async () => {
    await render();
    await act(async () => setRows([...rows, cast("orphan", "character", "失联形象", { parentId: "absent", lookName: "失联形象" }), cast("deep", "character", "陈观", { parentId: "look", lookName: "冬衣" })]));
    expect(button("编辑失联形象")).toBeDefined();
    await click("编辑陈观");
    await click("层级视图");
    expect(button("切换到冬衣")).toBeDefined();
    expect(host.querySelectorAll(".drama-asset-appearance-card")).toHaveLength(3);
    expect(host.querySelector('[data-parent="hero"][data-child="look"]')).not.toBeNull();
    expect(host.querySelector('[data-parent="look"][data-child="deep"]')).not.toBeNull();
});
test("creating an appearance reloads the saved parent revision and never generates", async () => {
    const fresh = { ...rows[0]!, revision: 3, imagePrompt: "父形象新提示词" };
    const save = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: fresh });
    const listing = spyOn(api, "listDramaCast").mockResolvedValue({ cast: [fresh, ...rows.slice(1)] });
    const added = cast("new-look", "character", "陈观", { parentId: "hero", lookName: "制服" });
    const add = spyOn(api, "addDramaCastLook").mockResolvedValue({ look: added });
    await render("hero");
    await fill("生成提示词", fresh.imagePrompt);
    await click("新增子形象");
    expect(save).toHaveBeenCalledTimes(1);
    expect(listing).toHaveBeenCalledWith("work");
    await fill("造型名", "制服", document);
    await fill("造型外观", "蓝色制服", document);
    await click("确认保存", document);
    expect(add).toHaveBeenCalledWith("work", "hero", expect.objectContaining({ parentRevision: 3, lookName: "制服", appearance: "蓝色制服" }));
    expect([...router.state.blockers.values()].map((item) => item.state)).not.toContain("blocked");
    expect(selected).toBe("new-look");
});
test("closing a filled appearance dialog never creates it", async () => {
    spyOn(api, "listDramaCast").mockResolvedValue({ cast: rows });
    const add = spyOn(api, "addDramaCastLook");
    await render("hero");
    await click("新增子形象");
    await fill("造型名", "未保存", document);
    await fill("造型外观", "描述", document);
    const close = document.querySelector<HTMLButtonElement>(".ant-modal-close")!;
    await act(async () => close.click());
    await flush();
    expect(add).not.toHaveBeenCalled();
    expect(selected).toBe("hero");
    expect(document.querySelector('[aria-label="造型名"]')).toBeNull();
});
test("a late parent read cannot open a dialog after switching assets", async () => {
    let finish!: (value: { cast: DramaCast[] }) => void;
    spyOn(api, "listDramaCast").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await render("hero");
    await click("新增子形象");
    await click("切换资产 李青");
    await act(async () => finish({ cast: rows }));
    await flush();
    expect(selected).toBe("second");
    expect(document.querySelector('[aria-label="造型名"]')).toBeNull();
});
test("category navigation waits for dirty member save and selects the requested asset type", async () => {
    const save = spyOn(api, "updateDramaCast")
        .mockRejectedValueOnce(new Error("save conflict"))
        .mockResolvedValue({ cast: { ...rows[0]!, revision: 3, imagePrompt: "保留描述" } });
    await render("hero");
    await fill("生成提示词", "保留描述");
    const chooseScene = async () => {
        const select = host.querySelector<HTMLSelectElement>('[aria-label="资产类型"]')!;
        await act(async () => {
            select.value = "scene";
            select.dispatchEvent(new Event("change", { bubbles: true }));
        });
        await flush();
    };
    await chooseScene();
    expect(selected).toBe("hero");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("保留描述");
    await chooseScene();
    expect(save).toHaveBeenCalledTimes(2);
    expect([...router.state.blockers.values()].map((item) => item.state)).not.toContain("blocked");
    expect(selected).toBe("scene");
    expect(host.querySelector<HTMLSelectElement>('[aria-label="资产类型"]')?.value).toBe("scene");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("院落的图片提示词");
});

test("main prompt saves only the changed prompt when appearance is empty", async () => {
    const original = cast("hero", "character", "陈观", { appearance: "", description: "原剧本中的人物描述", imagePrompt: "原提示词" });
    const save = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: { ...original, revision: 3, imagePrompt: "修改后的生成提示词" } });
    const generate = spyOn(api, "regenerateDramaCast");
    await render("hero", [original, ...rows.slice(1)]);
    await fill("生成提示词", "修改后的生成提示词");
    await metadata();
    expect(button("保存设定", document).disabled).toBe(false);
    await click("保存设定", document);
    expect(save).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledWith("work", "hero", { imagePrompt: "修改后的生成提示词", expectedRevision: 2 });
    expect(generate).not.toHaveBeenCalled();
    expect(promptPreviews).toEqual([]);
});

test("blank prompt compiles a free preview without persisting or making the form dirty", async () => {
    const original = cast("hero", "character", "陈观", { appearance: "", description: "沿剧本人物描述生成", imagePrompt: "" });
    const save = spyOn(api, "updateDramaCast");
    const generate = spyOn(api, "regenerateDramaCast");
    await render("hero", [original, ...rows.slice(1)]);
    expect(promptPreviews).toEqual([{ path: "/dramas/work/cast/hero/image-prompt", input: { imageStyleId: "", imageStyleName: "", imageStylePrompt: "" } }]);
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("免费预览 /dramas/work/cast/hero/image-prompt");
    await metadata();
    expect(button("保存设定", document).disabled).toBe(true);
    await click("切换资产 李青");
    expect(selected).toBe("second");
    expect(save).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
});

test("clearing a custom prompt keeps the input empty and persists only that deliberate change", async () => {
    const original = rows[0]!;
    const save = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: { ...original, revision: 3, imagePrompt: "" } });
    await render("hero");
    await fill("生成提示词", "");
    await flush();
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("");
    await metadata();
    await click("保存设定", document);
    expect(save).toHaveBeenCalledTimes(1);
    expect(save).toHaveBeenCalledWith("work", "hero", { imagePrompt: "", expectedRevision: 2 });
});

test("a late free prompt preview cannot replace a different group's prompt", async () => {
    let finish!: (value: Awaited<ReturnType<typeof api.rebuildDramaCastImagePrompt>>) => void;
    const preview = spyOn(api, "rebuildDramaCastImagePrompt").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    const save = spyOn(api, "updateDramaCast");
    await render("hero", [{ ...rows[0]!, imagePrompt: "" }, ...rows.slice(1)]);
    expect(preview).toHaveBeenCalledTimes(1);
    await click("切换资产 李青");
    await act(async () => finish({ imagePrompt: "陈观的迟到预览" }));
    await flush();
    expect(selected).toBe("second");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe(rows[1]!.imagePrompt);
    expect(save).not.toHaveBeenCalled();
});

test("same-group appearances isolate their free preview and edited prompt", async () => {
    let finish!: (value: Awaited<ReturnType<typeof api.rebuildDramaCastImagePrompt>>) => void;
    spyOn(api, "rebuildDramaCastImagePrompt").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    const save = spyOn(api, "updateDramaCast");
    const saveLook = spyOn(api, "updateDramaCastLook");
    await render("hero", [{ ...rows[0]!, imagePrompt: "" }, ...rows.slice(1)]);
    await click("切换到夜行");
    await fill("生成提示词", "夜行的独立提示词");
    await act(async () => finish({ imagePrompt: "基础形象的迟到预览" }));
    await flush();
    expect(selected).toBe("look");
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("夜行的独立提示词");
    expect(save).not.toHaveBeenCalled();
    expect(saveLook).not.toHaveBeenCalled();
});

test("a late free preview does not overwrite a prompt typed for the same appearance", async () => {
    let finish!: (value: Awaited<ReturnType<typeof api.rebuildDramaCastImagePrompt>>) => void;
    spyOn(api, "rebuildDramaCastImagePrompt").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await render("hero", [{ ...rows[0]!, imagePrompt: "" }, ...rows.slice(1)]);
    await fill("生成提示词", "我自己的提示词");
    await act(async () => finish({ imagePrompt: "迟到的默认预览" }));
    await flush();
    expect(host.querySelector<HTMLTextAreaElement>('[aria-label="生成提示词"]')?.value).toBe("我自己的提示词");
});

test("asset detail can hide only the launcher while preserving the active agent session", () => {
    const store = useGlobalAgentStore;
    const page = { context: { kind: "drama" as const, projectId: "work", view: "cast" as const }, label: "资产" };
    store.getState().reset();
    const dock = store.getState().dock;
    try {
        store.getState().setPage(page);
        store.getState().requestPrefill({ text: "继续查看作品资产" });
        store.getState().beginPageActivity({ id: "asset-read", kind: "reading", label: "读取资产" });
        const prefill = store.getState().prefillRequest;
        const activity = store.getState().pageActivity;
        store.getState().setPage({ ...page, hideLauncher: true });
        expect(store.getState().page?.hideLauncher).toBe(true);
        expect(store.getState().open).toBe(true);
        expect(store.getState().prefillRequest).toBe(prefill);
        expect(store.getState().pageActivity).toBe(activity);
        expect(store.getState().dock).toBe(dock);
        store.getState().setPage(page);
        expect(store.getState().page?.hideLauncher).toBeUndefined();
        expect(store.getState().open).toBe(true);
        expect(store.getState().prefillRequest).toBe(prefill);
        expect(store.getState().pageActivity).toBe(activity);
    } finally {
        store.getState().reset();
    }
});

test("selected appearance generation saves dirty input before a fresh read and only opens confirmation", async () => {
    const sequence: string[] = [];
    const fresh = { ...rows[0]!, revision: 3, imagePrompt: "批量前保存的新提示词" };
    let finishSave!: (value: { cast: DramaCast }) => void;
    const save = spyOn(api, "updateDramaCast").mockImplementation(() => {
        sequence.push("save");
        return new Promise((resolve) => {
            finishSave = resolve;
        });
    });
    const listing = spyOn(api, "listDramaCast").mockImplementation(async () => {
        sequence.push("list");
        return { cast: [fresh, ...rows.slice(1)] };
    });
    const execute = spyOn(api, "executeDramaAction");
    const generate = spyOn(api, "regenerateDramaCast");
    await render("hero");
    await fill("生成提示词", fresh.imagePrompt);
    await click("多选");
    await click("选择基础造型");
    await click("选择夜行");
    await click("生成所选");
    expect(sequence).toEqual(["save"]);
    expect(listing).not.toHaveBeenCalled();
    expect(document.querySelector(".drama-batch-preview")).toBeNull();
    await act(async () => finishSave({ cast: fresh }));
    await flush();
    expect(sequence).toEqual(["save", "list"]);
    expect(save).toHaveBeenCalledWith("work", "hero", { imagePrompt: fresh.imagePrompt, expectedRevision: 2 });
    expect(listing).toHaveBeenCalledTimes(1);
    expect(listing).toHaveBeenCalledWith("work");
    const modal = document.querySelector<HTMLElement>(".ant-modal")!;
    expect(modal.textContent).toContain("生成所选形象");
    expect([...modal.querySelectorAll(".drama-batch-preview section > strong")].map((item) => item.textContent)).toEqual(["陈观", "陈观 · 夜行"]);
    expect(modal.textContent).toContain("已选择 2 项");
    expect(selected).toBe("hero");
    expect(execute).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
    await click("关闭", modal);
    expect(document.querySelector(".drama-batch-preview")).toBeNull();
});

test("a locked appearance still permits manual replacement and adding a child without generation", async () => {
    const locked = { ...rows[0]!, locked: true };
    const listing = spyOn(api, "listDramaCast").mockResolvedValue({ cast: [locked, ...rows.slice(1)] });
    const generate = spyOn(api, "regenerateDramaCast");
    const execute = spyOn(api, "executeDramaAction");
    const add = spyOn(api, "addDramaCastLook");
    await render("hero", [locked, ...rows.slice(1)]);
    expect(button("重新生成").disabled).toBe(true);
    const summary = [...host.querySelectorAll<HTMLElement>("details > summary")].find((item) => item.textContent?.trim() === "更换")!;
    await act(async () => summary.click());
    expect(button("本地上传").disabled).toBe(false);
    expect(button("从素材库选择").disabled).toBe(false);
    const fileInput = host.querySelector<HTMLInputElement>('input[type="file"]')!;
    const chooseFile = spyOn(fileInput, "click").mockImplementation(() => {});
    await click("本地上传");
    expect(chooseFile).toHaveBeenCalledTimes(1);
    expect(button("新增子形象").disabled).toBe(false);
    await click("新增子形象");
    expect(listing).toHaveBeenCalledWith("work");
    expect(document.querySelector('[aria-label="造型名"]')).not.toBeNull();
    await act(async () => document.querySelector<HTMLButtonElement>(".ant-modal-close")!.click());
    await flush();
    expect(add).not.toHaveBeenCalled();
    expect(execute).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
});
