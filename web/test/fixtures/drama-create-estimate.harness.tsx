import { afterAll, afterEach, beforeEach, expect, test, mock, spyOn } from "bun:test";
import { Window } from "happy-dom";
import type { DramaDraft, DramaEstimate, DramaModelCatalog, DramaSettings } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.example.test/projects/new" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    HTMLInputElement: dom.HTMLInputElement,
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

const { default: localforage } = await import("localforage");
const localDrafts = new Map<string, unknown>();
let delayLocalSecondRead = false,
    localReadCount = 0,
    finishLocalRead: (() => void) | undefined;
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => {
            if (key.includes("creation-form") && delayLocalSecondRead && ++localReadCount === 2)
                await new Promise<void>((resolve) => {
                    finishLocalRead = resolve;
                });
            return localDrafts.get(key) ?? null;
        },
        setItem: async (key: string, value: unknown) => {
            localDrafts.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            localDrafts.delete(key);
        },
    }) as LocalForage;
localforage.getItem = async <T,>(): Promise<T | null> => null;
localforage.setItem = async <T,>(_key: string, value: T) => value;
localforage.removeItem = async () => {};
const { act, StrictMode } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter, Routes, Route, useLocation } = await import("react-router");
const { App } = await import("antd");
const { apiClient, ApiError } = await import("@/services/api/request");
const api = await import("@/services/api/drama");
const { dramaPriceScope, dramaRemainingQuery, prefetchDramaCreation, prefetchDramaRemaining } = await import("@/lib/drama/price-queries");
const creation = await import("@/services/drama-creation-command");
const { useUserStore } = await import("@/stores/use-user-store");
const { setActiveUserScope, captureUserSession } = await import("@/lib/user-scope");
const { DEFAULT_STORYBOARD } = await import("@/lib/drama/storyboard");
const { default: DramaCreatePage } = await import("@/pages/projects/create");
const { DramaFeedbackProvider, DramaFeedbackIssues, useDramaApp } = await import("@/pages/projects/studio/feedback-center");
const user = { id: "fixture-alice", username: "alice", displayName: "Alice", role: "user" as const, status: "active" as const, createdAt: "", updatedAt: "" };
const models: DramaModelCatalog = {
    defaults: { text: { channelId: "platform", modelKey: "text" }, image: { channelId: "platform", modelKey: "image" }, video: { channelId: "platform", modelKey: "video" } },
    options: {
        text: [{ capability: "text", choice: { channelId: "platform", modelKey: "text" }, label: "Text", priceLabel: "" }],
        image: [{ capability: "image", choice: { channelId: "platform", modelKey: "image" }, label: "Image", priceLabel: "", imageRatios: ["16:9", "9:16", "1:1"] }],
        video: [{ capability: "video", choice: { channelId: "platform", modelKey: "video" }, label: "Video", priceLabel: "", maxVideoSeconds: 15, videoRatios: ["16:9", "9:16"], tailFrameChain: true }],
    },
};
const settings: DramaSettings = {
    episodeSeconds: 90,
    episodeMode: "chapter",
    chaptersPerEpisode: 1,
    novelDialogueMode: "verbatim",
    reviewMode: "sample",
    mediaMode: "auto",
    videoContinuity: "scene_tail",
    soundMode: "as_written",
    storyboard: DEFAULT_STORYBOARD,
    aspectRatio: "9:16",
    language: "中文普通话",
    styleName: "写实",
    stylePrompt: "自然光",
    concurrency: 4,
    referenceLimit: 0,
    models: models.defaults,
};
const source = "第1集\n小林站在门前，缓缓推开门。\n小林：我回来了。";
const priced: DramaEstimate = { episodes: 1, shots: 20, images: 12, videos: 6, textCalls: 8, durationMinutes: 1, priced: true, minMicrocredits: 90_000_000, maxMicrocredits: 140_000_001, sampleMicrocredits: 100_000_000, note: "" };
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let client: InstanceType<typeof QueryClient>;
let quote: DramaEstimate;
let quoteError = "";
let waitRecommendation: Promise<void> | undefined;
let waitForSchemes: Promise<void> | undefined;
let draft: DramaDraft | undefined;
let requested: Array<{ method?: string; path?: string; body?: unknown }>;

beforeEach(() => {
    localDrafts.clear();
    delayLocalSecondRead = false;
    localReadCount = 0;
    finishLocalRead = undefined;
    setActiveUserScope(user.id);
    quote = { ...priced };
    quoteError = "";
    waitRecommendation = undefined;
    waitForSchemes = undefined;
    draft = undefined;
    requested = [];
    useUserStore.setState({
        user,
        platformIdentity: true,
        hydrated: false,
        workspaceContext: null,
        features: { ...useUserStore.getState().features, dramaRunBudgetEnabled: true, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, contractVersion: 1, commandOperations: ["draft.create", "draft.save", "production.start"] } },
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? JSON.parse(config.data) : undefined;
        requested.push({ method: config.method, path: config.url, body });
        let data: unknown;
        if (config.url === "/dramas/settings-presets/recommended") {
            await waitRecommendation;
            data = { id: "fixture", name: "默认方案", description: "", settings };
        } else if (config.url === "/dramas/models") data = models;
        else if (config.url === "/dramas/asset-schemes") {
            await waitForSchemes;
            data = { schemes: waitForSchemes ? [{ mode: "fourview", ratio: "16:9" }] : [], characterVariables: [], sceneVariables: [], propVariables: [] };
        } else if (config.url === "/dramas/estimate") {
            if (quoteError) throw new Error(quoteError);
            data = quote;
        } else if (config.url === "/dramas/saved-draft/remaining-estimate") data = { version: "plan-2" };
        else if (config.url === "/dramas/saved-draft/draft") data = draft;
        else throw new Error(`Unexpected request: ${config.method} ${config.url}`);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    mock.restore();
    expect(requested.filter((request) => request.method !== "get").every((request) => request.path === "/dramas/estimate" || request.path === "/dramas/saved-draft/remaining-estimate")).toBe(true);
});
afterAll(() => dom.happyDOM.abort());

test("列表切到创建页复用未完成的配置读取，方案就绪前不询价", async () => {
    let finish!: () => void;
    waitRecommendation = waitForSchemes = new Promise<void>((resolve) => {
        finish = resolve;
    });
    prefetchDramaCreation(client, user.id);
    await render();
    expect(requested.some((r) => r.method === "post")).toBe(false);
    finish();
    for (let i = 0; i < 12 && !requested.some((r) => r.method === "post"); i++) await flush();
    expect(requested.map((r) => r.path).sort()).toEqual(["/dramas/asset-schemes", "/dramas/estimate", "/dramas/models", "/dramas/settings-presets/recommended"]);
});

test("影视创建页只消费个人工作区已校验目录，目录未就绪前不询价，挂载不另拉全量模型", async () => {
    const { useModelCatalogStore } = await import("@/stores/use-model-catalog-store");
    const workspace = { userId: user.id, workspaceId: "personal", workspaceName: "Personal", workspaceKind: "personal" as const, membershipGeneration: 0, supported: true, completeMediaPicker: true, dramaPicker: true, pickerSession: "drama-fixture" };
    useUserStore.setState({ workspaceContext: workspace });
    const before = useModelCatalogStore.getState();
    try {
        prefetchDramaCreation(client, user.id, workspace);
        await render();
        expect(requested.some((r) => r.method === "post")).toBe(false);
        const ready = { status: "ready" as const, verified: true, refreshing: false, error: null };
        await act(async () => useModelCatalogStore.setState({ complete: true, text: ready, media: ready, drama: models }));
        for (let i = 0; i < 12 && !requested.some((r) => r.method === "post"); i++) await flush();
        expect(requested.map((r) => r.path).sort()).toEqual(["/dramas/asset-schemes", "/dramas/estimate", "/dramas/settings-presets/recommended"]);
    } finally {
        await act(async () => useModelCatalogStore.setState({ ...before, drama: undefined }));
    }
});

test("直达作品只按当前版本询价一次，切走、空清单和已入队项不提前询价", async () => {
    const scope = dramaPriceScope(user.id);
    const key = (id: string) => dramaRemainingQuery(scope, id, "plan-2");
    const project = (id: string, prompts: number) => ({ project: { id }, production: { remainingEstimate: { version: "plan-2", prompts, inProgress: 2 } } }) as api.DramaSummary;
    spyOn(api, "getDrama").mockImplementation(async (id) => project(id, id === "queued" ? 0 : 1));
    let current = true;
    const stale = prefetchDramaRemaining(client, scope, "left", () => current);
    current = false;
    await stale;
    await prefetchDramaRemaining(client, scope, "queued", () => true);
    expect(requested).toHaveLength(0);
    await prefetchDramaRemaining(client, scope, "saved-draft", () => true);
    expect(client.getQueryData(key("saved-draft").queryKey)?.version).toBe("plan-2");
    await client.fetchQuery(key("saved-draft"));
    expect(requested).toHaveLength(1);
    expect(client.getQueryData(dramaRemainingQuery(scope, "saved-draft", "plan-3").queryKey)).toBeUndefined();
    expect(client.getQueryData(dramaRemainingQuery(dramaPriceScope("other"), "saved-draft", "plan-2").queryKey)).toBeUndefined();
});

test("待制作询价使用带浏览器来源的 POST，只传清单版本", async () => {
    const quote = await api.getDramaRemainingEstimate("saved-draft", "plan-2");
    expect(quote.version).toBe("plan-2");
    expect(requested).toEqual([{ method: "post", path: "/dramas/saved-draft/remaining-estimate", body: { version: "plan-2" } }]);
});

const flush = () => act(async () => void (await new Promise((resolve) => setTimeout(resolve, 40))));
const budget = () => host.querySelector<HTMLInputElement>('[aria-label="预算上限"]')!;
function CurrentRoute() {
    const location = useLocation();
    return <output data-route>{location.pathname + location.search}</output>;
}
async function render() {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <MemoryRouter initialEntries={[draft ? "/projects/new?draft=saved-draft" : { pathname: "/projects/new", state: { prefill: { name: "合成测试", sourceFormat: "script", text: source } } }]}>
                        <Routes>
                            <Route path="/projects/new" element={<DramaCreatePage />} />
                            <Route path="/projects/:projectId/*" element={null} />
                        </Routes>
                        <CurrentRoute />
                    </MemoryRouter>
                </App>
            </QueryClientProvider>,
        ),
    );
    for (let attempt = 0; attempt < 10 && (!budget() || !requested.some((request) => request.path === "/dramas/estimate")); attempt++) await flush();
    await flush();
}
async function fillBudget(value: string) {
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(budget(), value);
        budget().dispatchEvent(new Event("input", { bubbles: true }));
    });
}
async function refreshQuote() {
    await act(async () => void (await client.invalidateQueries({ queryKey: ["drama-estimate"] })));
    await flush();
}
async function renderUpload(state: unknown) {
    await act(async () =>
        root.render(
            <StrictMode>
                <QueryClientProvider client={client}>
                    <App>
                        <MemoryRouter initialEntries={[{ pathname: "/projects/new", state }]}>
                            <DramaCreatePage />
                            <CurrentRoute />
                        </MemoryRouter>
                    </App>
                </QueryClientProvider>
            </StrictMode>,
        ),
    );
}
async function renderBare(path = "/projects/new") {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <MemoryRouter initialEntries={[path]}>
                        <Routes>
                            <Route path="/projects/new" element={<DramaCreatePage />} />
                            <Route path="/projects" element={<div>短剧首页</div>} />
                        </Routes>
                        <CurrentRoute />
                    </MemoryRouter>
                </App>
            </QueryClientProvider>,
        ),
    );
    for (let attempt = 0; attempt < 8 && !budget() && !host.textContent?.includes("短剧首页"); attempt++) await flush();
    await flush();
}
test("裸创建页没有本机内容或原提交时返回首页，不再提供选择文件页", async () => {
    await renderBare();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects");
    expect(host.textContent).toContain("短剧首页");
    expect(host.querySelector('.drama-compose-empty, .drama-drop, input[type="file"]')).toBeNull();
});
test("旧粘贴地址没有待恢复内容时交回首页粘贴入口", async () => {
    await renderBare("/projects/new?paste=1");
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects?paste=1");
    expect(host.querySelector("textarea")).toBeNull();
});
test("刷新无路由正文时自动恢复完整本机配置且保留未保存基线", async () => {
    await render();
    await fillBudget("77");
    await flush();
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"))!;
    const before = structuredClone(local[1]) as { baseline: { sourceText: string }; value: { sourceText: string; budgetCredits: number; aspectRatio: string; models: DramaSettings["models"] } };
    before.value.aspectRatio = "16:9";
    before.value.models = models.defaults;
    localDrafts.set(local[0], before);
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const send = spyOn(api, "createDrama");
    await renderBare();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new");
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')?.value).toBe("合成测试");
    expect(budget().value).toBe("77");
    expect(host.textContent).not.toContain("发现本机未保存修改");
    const after = localDrafts.get(local[0]) as typeof before;
    expect(after.baseline.sourceText).toBe(before.baseline.sourceText);
    expect(after.value).toMatchObject({ sourceText: source, budgetCredits: 77, aspectRatio: "16:9", models: models.defaults });
    expect(send).not.toHaveBeenCalled();
});
test("仅有未知原提交时从冻结输入回配置并按原号恢复选择范围和预算", async () => {
    const record = savedCreation();
    record.input.chapters = [
        { title: "第1集", text: "第一集正文" },
        { title: "第2集", text: "第二集正文" },
    ];
    record.input.selectedChapters = [1];
    record.input.budgetMicrocredits = 77_000_000;
    spyOn(creation, "observeDramaCreationCommand").mockResolvedValue(null);
    const send = spyOn(api, "createDrama").mockResolvedValue(summary);
    await renderBare();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new");
    expect(budget().value).toBe("77");
    expect(requested.filter((request) => request.path === "/dramas/estimate").at(-1)?.body).toMatchObject({ chapterCount: 1 });
    expect(host.textContent).toContain("已选章节预估");
    expect(host.textContent).toContain("整剧预算上限");
    expect(send).not.toHaveBeenCalled();
    await act(async () => checkSubmission()!.click());
    await flush();
    expect(send).not.toHaveBeenCalled();
    expect(localDrafts.get(pendingKey())).toEqual(record);
    expect(budget().value).toBe("77");
    expect([...localDrafts.keys()].some((key) => key.includes("creation-form"))).toBe(false);
});
test("自动恢复第二次本机读取完成前没有可编辑配置可被晚到内容覆盖", async () => {
    await render();
    await fillBudget("77");
    await flush();
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    delayLocalSecondRead = true;
    await renderBare();
    expect(finishLocalRead).toBeDefined();
    expect(host.querySelector('[placeholder="作品名称"]')).toBeNull();
    expect(host.querySelector('[aria-label="预算上限"]')).toBeNull();
    await act(async () => finishLocalRead!());
    await flush();
    expect(budget().value).toBe("77");
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')?.value).toBe("合成测试");
});
test("原命令投影编辑后的风格和预算再次刷新仍保留且不会清掉真实编辑", async () => {
    const record = savedCreation();
    record.input.settings = { ...settings, styleName: "原冻结风格", stylePrompt: "原冻结风格提示词" };
    spyOn(creation, "observeDramaCreationCommand").mockResolvedValue(null);
    await renderBare();
    expect([...localDrafts.keys()].some((key) => key.includes("creation-form"))).toBe(false);
    await fillBudget("77");
    await flush();
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"))!;
    expect((local[1] as { value: { styleOverride: unknown } }).value.styleOverride).toEqual({ name: "原冻结风格", prompt: "原冻结风格提示词" });
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    await renderBare();
    expect(budget().value).toBe("77");
    expect(requested.filter((request) => request.path === "/dramas/estimate").at(-1)?.body).toMatchObject({ settings: { styleName: "原冻结风格", stylePrompt: "原冻结风格提示词" } });
    expect(localDrafts.has(local[0])).toBe(true);
});
test("仅原命令投影被确认接受后不留下未提交作品副本", async () => {
    const record = savedCreation();
    spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: record.input.commandId!, operation: "production.start", workspaceId: "", state: "accepted", projectId: "created-fixture" } as api.DramaCommandReceipt);
    spyOn(api, "getDrama").mockResolvedValue(summary);
    const send = spyOn(api, "createDrama");
    await renderBare();
    expect(localDrafts.has(pendingKey())).toBe(false);
    expect([...localDrafts.keys()].some((key) => key.includes("creation-form"))).toBe(false);
    expect(send).not.toHaveBeenCalled();
});
test("自动恢复沿原表单校验拒绝损坏内容且保留原缓存", async () => {
    const key = JSON.stringify([user.id, "", "new", "creation-form"]);
    const original = { version: 1, baseline: {}, value: { sourceText: source, pasteText: "", name: "原表单", sourceFormat: "broken", selectedIndexes: [0], models: {}, storyboard: {} }, updatedAt: Date.now() };
    localDrafts.set(key, original);
    const send = spyOn(api, "createDrama");
    await renderBare();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new");
    expect(host.textContent).toContain("本机草稿格式无效");
    expect(localDrafts.get(key)).toBe(original);
    expect(send).not.toHaveBeenCalled();
    expect(host.querySelector(".drama-compose-empty, .drama-drop")).toBeNull();
});
test("上传文件与推荐配置并行读取，等待和首次配置均不闪现文件选择页", async () => {
    let finishFile!: (value: ArrayBuffer) => void;
    let finishRecommendation!: () => void;
    waitRecommendation = new Promise((resolve) => {
        finishRecommendation = resolve;
    });
    const read = mock(
        () =>
            new Promise<ArrayBuffer>((resolve) => {
                finishFile = resolve;
            }),
    );
    const file = { name: "直接配置.txt", size: 100, arrayBuffer: read } as File;
    const stages: boolean[] = [];
    const observer = new dom.MutationObserver(() => stages.push(Boolean(host.querySelector(".drama-compose-empty, .drama-drop"))));
    observer.observe(host, { childList: true, subtree: true });
    await renderUpload({ file });
    await flush();
    expect(read).toHaveBeenCalledTimes(1);
    expect(requested.some((request) => request.path === "/dramas/settings-presets/recommended")).toBe(true);
    expect(requested.some((request) => request.path === "/dramas/models")).toBe(true);
    expect(host.querySelector(".drama-compose")).not.toBeNull();
    expect(host.querySelector(".drama-compose-empty, .drama-drop")).toBeNull();
    await act(async () => finishRecommendation());
    await flush();
    expect(host.querySelector(".drama-compose-empty, .drama-drop")).toBeNull();
    await act(async () => finishFile(new TextEncoder().encode(source).buffer));
    await flush();
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')?.value).toBe("直接配置");
    expect(budget()?.value).toBe("141");
    expect(read).toHaveBeenCalledTimes(1);
    expect(stages.every((stage) => !stage)).toBe(true);
    observer.disconnect();
});
test("画布正文预填从首个表单渲染直接进入配置", async () => {
    quote = { ...priced, priced: false };
    const stages: boolean[] = [];
    const observer = new dom.MutationObserver(() => stages.push(Boolean(host.querySelector(".drama-compose-empty, .drama-drop"))));
    observer.observe(host, { childList: true, subtree: true });
    await renderUpload({ prefill: { name: "画布剧本", sourceFormat: "script", text: source } });
    await flush();
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')?.value).toBe("画布剧本");
    expect(budget()?.value).toBe("");
    expect(stages.every((stage) => !stage)).toBe(true);
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"));
    expect((local?.[1] as { value: { sourceText: string } })?.value.sourceText).toBe(source);
    observer.disconnect();
});
test("上传空文件或读取失败停留配置错误态而不永久等待", async () => {
    const read = mock(() => Promise.resolve(new TextEncoder().encode("   \n").buffer));
    await renderUpload({ file: { name: "空文件.txt", size: 4, arrayBuffer: read } });
    await flush();
    expect(host.textContent).toContain("没有读取到正文");
    expect(host.querySelector('[aria-busy="false"]')).not.toBeNull();
    expect(host.querySelector(".drama-compose-empty, .drama-drop")).toBeNull();
    read.mockRejectedValueOnce(new Error("文件无法读取"));
    const retry = [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.replace(/\s/g, "") === "重新读取")!;
    await act(async () => retry.click());
    await flush();
    expect(host.textContent).toContain("文件无法读取");
    expect(host.querySelector('[aria-busy="false"]')).not.toBeNull();
});
test("文件读取期间切换账号不会把旧上传内容写入新账号表单", async () => {
    let finish!: (value: ArrayBuffer) => void;
    await renderUpload({
        file: {
            name: "旧账号剧本.txt",
            size: 100,
            arrayBuffer: () =>
                new Promise<ArrayBuffer>((resolve) => {
                    finish = resolve;
                }),
        },
    });
    await flush();
    await act(async () => {
        setActiveUserScope("fixture-bob");
        useUserStore.setState({ user: { ...user, id: "fixture-bob" } });
    });
    await flush();
    await act(async () => finish(new TextEncoder().encode(source).buffer));
    await flush();
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')).toBeNull();
    expect(host.textContent).not.toContain("旧账号剧本");
    expect([...localDrafts.entries()].filter(([key]) => key.includes("fixture-bob"))).toHaveLength(0);
});

test("四个配置区域收纳高级控件，原页面不展示长费用说明", async () => {
    quote = { ...priced, note: "这是一段不应常驻页面的费用计算说明" };
    await render();
    const main = host.querySelector(".drama-config-main")!;
    expect([...main.querySelectorAll(".drama-config-heading h2")].map((heading) => heading.textContent)).toEqual(["制作路线", "视觉风格", "参考配置", "模型选择"]);
    for (const name of ["制作路线", "视觉风格", "参考配置", "模型选择"]) expect(main.querySelector(`[aria-label="${name}高级配置"]`)).not.toBeNull();
    expect(main.querySelector(".drama-sbrules, .drama-assets-editor, .drama-style-presets")).toBeNull();
    expect(host.textContent).not.toContain(quote.note);
    expect(host.querySelector(".drama-compose-launch")?.textContent).not.toContain("开工只消耗");
    for (const [name, content] of [
        ["制作路线", "分镜规则"],
        ["参考配置", ""],
        ["模型选择", "文字步骤"],
    ]) {
        await act(async () => (main.querySelector(`[aria-label="${name}高级配置"]`) as HTMLButtonElement).click());
        await flush();
        expect(document.querySelector(".drama-config-panel")?.textContent).toContain(content);
        expect(document.querySelector(".drama-config-modal [role='dialog']")).not.toBeNull();
        expect(document.querySelector(".drama-config-drawer")).toBeNull();
        if (name === "参考配置") expect(document.querySelector(".drama-config-panel")?.textContent).not.toContain("声音与衔接");
        await act(async () => [...document.querySelectorAll<HTMLButtonElement>(".drama-config-modal button")].find((button) => button.textContent?.replace(/\s/g, "") === "完成")!.click());
        await flush();
    }
});

test("集中布局把原文与章节放入弹窗，关闭后保留配置和选择", async () => {
    await render();
    const page = host.querySelector(".drama-compose-focused")!;
    expect(page).not.toBeNull();
    expect(page.querySelector(".drama-compose-novel, .drama-compose-side, .drama-compose-preview")).toBeNull();
    expect(page.querySelector(".drama-create-basics [placeholder='作品名称']")).not.toBeNull();
    const open = () => [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.replace(/\s/g, "") === "查看原文")!.click();
    await act(async () => open());
    await flush();
    expect(document.querySelector(".drama-source-modal .drama-compose-text")?.textContent).toContain("小林：我回来了。");
    expect(document.querySelector(".drama-source-modal .drama-chapter-pick")).not.toBeNull();
    await act(async () => (document.querySelector(".drama-source-modal .ant-modal-close") as HTMLButtonElement).click());
    await flush();
    expect(budget().value).toBe("141");
    await act(async () => open());
    await flush();
    expect(document.querySelector(".drama-source-modal .drama-compose-text")?.textContent).toContain("小林：我回来了。");
});

test("高级面板关闭重开保留字段并纳入同一表单，零生成调用", async () => {
    await render();
    const open = () => (host.querySelector('[aria-label="视觉风格高级配置"]') as HTMLButtonElement).click();
    await act(async () => open());
    await flush();
    expect(document.querySelector("details.drama-style-presets")).toBeNull();
    const presets = document.querySelector(".drama-style-presets");
    expect(presets?.querySelectorAll(".drama-style-swatch img").length).toBeGreaterThan(0);
    const covers = (container: string) => [...document.querySelectorAll<HTMLImageElement>(container + " .drama-visual-option img")].map((img) => img.src);
    expect(covers(".drama-styles")).toHaveLength(4);
    expect(covers(".drama-styles")).toEqual(covers(".drama-visual-selector"));
    await act(async () => [...document.querySelectorAll<HTMLButtonElement>(".drama-config-subnav button")].find((button) => button.textContent === "世界设定")!.click());
    await flush();
    const input = document.querySelector<HTMLTextAreaElement>('.drama-config-panel textarea[placeholder="填写年代、地域、技术、器物及原作允许的例外"]')!;
    expect(input).not.toBeNull();
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(input, "测试世界设定");
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => [...document.querySelectorAll<HTMLButtonElement>(".drama-config-modal button")].find((button) => button.textContent?.replace(/\s/g, "") === "完成")!.click());
    await flush();
    await act(async () => open());
    await flush();
    expect(document.querySelector<HTMLTextAreaElement>('.drama-config-panel textarea[placeholder="填写年代、地域、技术、器物及原作允许的例外"]')?.value).toBe("测试世界设定");
    expect([...localDrafts.values()].some((record) => (record as { value?: { worldNotes?: string } }).value?.worldNotes === "测试世界设定")).toBe(true);
});

test("统一配置窗口跨区域切换，声音及段落衔接归制作路线且不自动派发", async () => {
    await render();
    await act(async () => (host.querySelector('[aria-label="制作路线高级配置"]') as HTMLButtonElement).click());
    await flush();
    const group = (text: string) => [...document.querySelectorAll<HTMLButtonElement>(".drama-config-subnav button")].find((button) => button.textContent === text)!;
    await act(async () => group("声音与衔接").click());
    await flush();
    const continuity = document.querySelector('[role="radiogroup"][aria-label="段落衔接"]')!;
    expect(continuity.closest("section")?.hidden).toBe(false);
    const choices = continuity.querySelectorAll<HTMLButtonElement>('button[role="radio"]');
    const change = [...choices].find((choice) => choice.getAttribute("aria-checked") !== "true")!;
    const chosen = change.textContent;
    await act(async () => change.click());
    const tab = (text: string) => [...document.querySelectorAll<HTMLButtonElement>(".drama-config-tabs button")].find((button) => button.textContent === text)!;
    await act(async () => tab("模型选择").click());
    await flush();
    expect(document.querySelector('[aria-label="模型选择参数"]')).not.toBeNull();
    await act(async () => tab("制作路线").click());
    await flush();
    expect(document.querySelector('[aria-label="段落衔接"] [aria-checked="true"]')?.textContent).toBe(chosen);
    expect(group("声音与衔接").getAttribute("aria-pressed")).toBe("true");
});

test("操作失败收入需处理，不改变正文并按作用域隔离", async () => {
    function Demo() {
        const { message } = useDramaApp();
        return (
            <>
                <main data-stable>分镜内容</main>
                <button onClick={() => message.success({ key: "save", content: "保存成功" })}>模拟保存</button>
                <button onClick={() => message.error({ key: "save", content: "保存失败" })}>模拟失败</button>
                <DramaFeedbackIssues />
            </>
        );
    }
    const show = (scope: string) => (
        <App>
            <DramaFeedbackProvider key={scope} scope={scope}>
                <Demo />
            </DramaFeedbackProvider>
        </App>
    );
    await act(async () => root.render(show("first")));
    const button = (text: string) => [...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === text)!;
    await act(async () => button("模拟保存").click());
    await act(async () => button("模拟失败").click());
    expect(host.querySelector("main")?.textContent).toBe("分镜内容");
    expect(host.querySelector(".drama-task-feedback")?.textContent).toContain("保存失败");
    expect(host.querySelector(".drama-task-feedback")?.textContent).not.toContain("保存成功");
    await act(async () => root.render(show("second")));
    await flush();
    expect(host.textContent).not.toContain("保存失败");
});

test("完整报价显示原费用区间并向上取整填入预算，不自动开工", async () => {
    await render();
    expect(host.querySelector(".drama-compose-estimate")?.textContent).toContain("90–141");
    expect(budget().value).toBe("141");
    expect(requested.some((request) => request.path === "/dramas/estimate")).toBe(true);
});

test("初次打开时等参考图默认规格就绪，只按最终规格估价一次", async () => {
    let showSchemes!: () => void;
    waitForSchemes = new Promise<void>((resolve) => (showSchemes = resolve));
    await render();
    const requests = () => requested.filter((r) => r.path === "/dramas/estimate");
    expect(requests()).toHaveLength(0);
    await act(async () => showSchemes());
    await flush();
    await flush();
    expect(requests()).toHaveLength(1);
    expect(requests()[0].body).toMatchObject({ settings: { assets: { characterRatio: "16:9" } } });
    expect(budget().value).toBe("141");
});

test("整剧建议预算随报价变化，缺价后不沿用旧上限", async () => {
    await render();
    expect(budget().value).toBe("141");
    quote = { ...priced, maxMicrocredits: 300_000_000 };
    await refreshQuote();
    expect(budget().value).toBe("300");
    quote = { ...priced, priced: false };
    await refreshQuote();
    expect(budget().value).toBe("");
    expect(requested.some((r) => r.path.includes("/commands"))).toBe(false);
});

test("本站未开启生成时在按钮内说明原因，保留草稿及手填预算，开放后不自动提交", async () => {
    const features = useUserStore.getState().features;
    useUserStore.setState({ features: { ...features, dramaRunBudgetEnabled: false, dramaEditor: { ...features.dramaEditor!, commandOperations: ["draft.create", "draft.save"] } } });
    await render();
    await fillBudget("77");
    const footer = host.querySelector(".drama-create-launch")!;
    const [start, save] = footer.querySelectorAll<HTMLButtonElement>(":scope > button");
    expect(start.disabled).toBe(true);
    expect(start.textContent).toContain("模型生成未开启");
    expect(save.disabled).toBe(false);
    expect(save.textContent).toContain("保存为草稿");
    expect(footer.querySelector('[role="alert"]')).toBeNull();

    await act(async () => useUserStore.setState({ features }));
    await flush();
    expect(launch().disabled).toBe(false);
    expect(launch().textContent).not.toContain("模型生成未开启");
    expect(budget().value).toBe("77");
    expect(requested.filter((r) => r.method === "post").map((r) => r.path)).toEqual(["/dramas/estimate"]);
});

test("报价刷新保留手动预算，主动清空也不重新填入", async () => {
    await render();
    await fillBudget("77");
    quote = { ...priced, maxMicrocredits: 300_000_000 };
    await refreshQuote();
    expect(budget().value).toBe("77");
    await fillBudget("");
    await refreshQuote();
    expect(["", "0"]).toContain(budget().value);
    expect(launch().disabled).toBe(true);
});

test("已保存草稿预算保持原额", async () => {
    draft = { projectId: "saved-draft", name: "已有草稿", sourceFormat: "script", chapterCount: 1, selectedChapters: [0], settings, budgetMicrocredits: 42_000_000, form: { sourceText: source } } as DramaDraft;
    await render();
    expect(budget().value).toBe("42");
});

const savedDraft = (): DramaDraft => ({ projectId: "saved-draft", productionRevision: 7, name: "已有草稿", sourceFormat: "script", chapterCount: 1, selectedChapters: [0], settings, budgetMicrocredits: 42_000_000, form: { sourceText: source } });
const draftStoryboardButton = () => [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("打开已保存的分镜表"))!;
async function openSavedStoryboard(episodes: Pick<api.DramaEpisodeRow, "number" | "id" | "title">[], planDone = true) {
    draft = savedDraft();
    const read = spyOn(api, "getDrama").mockResolvedValue({ project: { id: draft.projectId }, production: { planDone }, episodes } as api.DramaSummary);
    await render();
    expect(read).not.toHaveBeenCalled();
    expect(host.textContent).not.toContain("换素材");
    await fillBudget("77");
    await act(async () => draftStoryboardButton().click());
    await flush();
    expect(read).toHaveBeenCalledTimes(1);
    expect(requested.filter((request) => request.method !== "get").every((request) => request.path === "/dramas/estimate")).toBe(true);
}
test("已保存的单集草稿按真实分集 ID 打开分镜表，离开前保留手动预算", async () => {
    await openSavedStoryboard([{ id: "stable-one", number: 1, title: "开场" }]);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/saved-draft/e/stable-one?tab=board&layout=table");
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"));
    expect((local?.[1] as { value: { budgetCredits: number } })?.value.budgetCredits).toBe(77);
});
test("多集草稿按所选集进入分镜，不能误进首集", async () => {
    await openSavedStoryboard([
        { id: "one", number: 1, title: "开场" },
        { id: "two", number: 2, title: "回家" },
    ]);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new?draft=saved-draft");
    const second = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("回家"));
    await act(async () => second!.click());
    await flush();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/saved-draft/e/two?tab=board&layout=table");
});
test("无已保存分集且可新增时进入分集目录，不创建或提交", async () => {
    await openSavedStoryboard([]);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/saved-draft?view=studio");
});
test("未分集时留在草稿选择分集方式，不发起提交", async () => {
    await openSavedStoryboard([], false);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new?draft=saved-draft");
    expect(document.querySelector('[aria-label="制作路线参数"]')).not.toBeNull();
    expect(budget().value).toBe("77");
});
test("保存草稿回执未知时检查按钮不再发送保存请求", async () => {
    draft = savedDraft();
    const save = spyOn(api, "saveDramaDraft").mockRejectedValue(new Error("unknown"));
    const observe = spyOn(creation, "observeDramaCreationCommand").mockResolvedValue(null);
    await render();
    const button = [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("保存为草稿"));
    await act(async () => button!.click());
    await flush();
    await act(async () => checkSubmission()!.click());
    await flush();
    expect(save).toHaveBeenCalledTimes(1);
    expect(observe).toHaveBeenCalledTimes(2);
    expect(observe.mock.calls[1][2].input).toEqual(save.mock.calls[0][1]);
    expect(localDrafts.get(creation.dramaCreationCommandKey(captureUserSession(), "", draft.projectId)!)).toEqual(observe.mock.calls[1][2]);
});

test("服务端草稿重开自动恢复未提交修改，不显示原地恢复提示", async () => {
    draft = { projectId: "saved-draft", name: "已有草稿", sourceFormat: "script", chapterCount: 1, selectedChapters: [0], settings, budgetMicrocredits: 42_000_000, form: { sourceText: source } } as DramaDraft;
    await render();
    await fillBudget("77");
    await flush();
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    await render();
    expect(budget().value).toBe("77");
    for (const text of ["发现本机未保存修改", "恢复并核对", "放弃本机修改"]) expect(host.textContent).not.toContain(text);
});

test("明确导入另一份原文不被旧本机稿覆盖，旧稿保留副本", async () => {
    await render();
    await fillBudget("77");
    await flush();
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    await renderUpload({ prefill: { name: "另一份剧本", sourceFormat: "script", text: "第1集\n另一份不同的正文。" } });
    for (let n = 0; n < 10 && !budget(); n++) await flush();
    await flush();
    expect(host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')?.value).toBe("另一份剧本");
    const archived = [...localDrafts.entries()].find(([key]) => key.includes("creation-form-history-"));
    expect((archived?.[1] as { value: { sourceText: string; budgetCredits: number } }).value).toMatchObject({ sourceText: source, budgetCredits: 77 });
    for (const text of ["发现本机未保存修改", "恢复并核对", "放弃本机修改"]) expect(host.textContent).not.toContain(text);
});

test("不完整或无效报价不能自动扩大预算", async () => {
    quote = { ...priced, priced: false, note: "视频模型暂无报价" };
    await render();
    expect(budget().value).toBe("");
    expect(host.textContent).toContain("视频模型暂无报价");
    quote = { ...priced, maxMicrocredits: Number.MAX_SAFE_INTEGER };
    await refreshQuote();
    expect(budget().value).toBe("");
});

test("预估错误在原页面可见且不填预算", async () => {
    quoteError = "所选规格无法报价";
    await render();
    expect(host.textContent).toContain("费用预估失败：所选规格无法报价");
    expect(budget().value).toBe("");
});

test("切换账号后重新请求当前账号报价", async () => {
    draft = { projectId: "saved-draft", name: "已有草稿", sourceFormat: "script", chapterCount: 1, selectedChapters: [0], settings, budgetMicrocredits: 42_000_000, form: { sourceText: source } } as DramaDraft;
    await render();
    const count = requested.filter((request) => request.path === "/dramas/estimate").length;
    quote = { ...priced, maxMicrocredits: 55_000_000 };
    await act(async () => useUserStore.setState({ user: { ...user, id: "fixture-bob", username: "bob" } }));
    for (let attempt = 0; attempt < 10 && requested.filter((request) => request.path === "/dramas/estimate").length === count; attempt++) await flush();
    expect(requested.filter((request) => request.path === "/dramas/estimate").length).toBeGreaterThan(count);
});
test("带原上传信息重开自动恢复本机输入，不出现恢复按钮且不自动开工", async () => {
    await render();
    await fillBudget("77");
    await flush();
    const entry = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"));
    expect(entry).toBeDefined();
    expect((entry![1] as { value: { sourceText: string; budgetCredits: number } }).value).toMatchObject({ sourceText: source, budgetCredits: 77 });
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    await render();
    for (const text of ["发现本机未保存修改", "恢复并核对", "放弃本机修改"]) expect(host.textContent).not.toContain(text);
    expect(budget().value).toBe("77");
    expect(requested.filter((request) => request.method !== "get").every((request) => request.path === "/dramas/estimate")).toBe(true);
});
const launch = () => host.querySelector<HTMLButtonElement>(".drama-compose-launch button.ant-btn-primary")!;
const checkSubmission = () => [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.replace(/\s/g, "") === "检查提交结果");
const summary = { project: { id: "created-fixture" }, production: { revision: 2, hasDraftForm: false } } as api.DramaSummary;
const pendingKey = () => creation.dramaCreationCommandKey(captureUserSession(), "", "")!;
function savedCreation() {
    const record = creation.makeDramaCreationCommand("", "", {
        commandId: "original-fixture-command",
        name: "合成验证",
        chapters: [{ title: "第一集", text: source }],
        settings,
        start: true,
        budgetMicrocredits: 141_000_000,
        sourceFormat: "script",
        episodeMode: "chapter",
    });
    localDrafts.set(pendingKey(), record);
    return record;
}
function expectQuietCreation() {
    for (const text of ["正在确认制作进度", "查询进度", "继续上次提交", "操作详情", "提交编号", "修改已保存到本机", "正在保存到本机"]) expect(host.textContent).not.toContain(text);
}
test("正常创建仅原按钮加载，不出现恢复面板或本机保存说明", async () => {
    let finish!: (value: api.DramaSummary) => void;
    const send = spyOn(api, "createDrama").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    const query = spyOn(api, "getDramaCommand");
    await render();
    expect(launch().disabled).toBe(false);
    expectQuietCreation();
    await act(async () => launch().click());
    await flush();
    expect(send).toHaveBeenCalledTimes(1);
    expect(query).not.toHaveBeenCalled();
    expect(launch().className).toContain("ant-btn-loading");
    expect(checkSubmission()).toBeUndefined();
    expect(localDrafts.has(pendingKey())).toBe(true);
    expectQuietCreation();
    await act(async () => finish(summary));
    await flush();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/created-fixture");
    expect(localDrafts.has(pendingKey())).toBe(false);
});
test("重开已有提交自动查询原号并进入作品，不发送第二次开工", async () => {
    const record = savedCreation();
    const query = spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: record.input.commandId!, operation: "production.start", workspaceId: "", state: "accepted", projectId: "created-fixture" } as api.DramaCommandReceipt);
    spyOn(api, "getDrama").mockResolvedValue(summary);
    const send = spyOn(api, "createDrama");
    await render();
    expect(query).toHaveBeenCalledTimes(1);
    expect(query.mock.calls[0][0]).toBe(record.input.commandId);
    expect(send).not.toHaveBeenCalled();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/created-fixture");
    expectQuietCreation();
    expect(localDrafts.has(pendingKey())).toBe(false);
});
test("明确拒绝自动回到编辑状态，只保留实际错误", async () => {
    const send = spyOn(api, "createDrama").mockImplementation(async (body) => {
        throw new ApiError("作品名称已存在", { status: 409, details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: "production.start" } });
    });
    await render();
    await act(async () => launch().click());
    await flush();
    expect(send).toHaveBeenCalledTimes(1);
    expect(localDrafts.has(pendingKey())).toBe(false);
    expect(launch().disabled).toBe(false);
    expect(host.textContent).toContain("作品名称已存在");
    expect(checkSubmission()).toBeUndefined();
    expectQuietCreation();
});
test("未知提交检查只读原号，不重发、不丢失提交记录和后来编辑的预算", async () => {
    const send = spyOn(api, "createDrama").mockRejectedValueOnce(new Error("network unknown")).mockResolvedValue(summary);
    const observe = spyOn(creation, "observeDramaCreationCommand").mockResolvedValue(null);
    await render();
    await act(async () => launch().click());
    await flush();
    expect(send).toHaveBeenCalledTimes(1);
    expect(observe).toHaveBeenCalledTimes(1);
    expect(checkSubmission()?.disabled).toBe(false);
    expect(checkSubmission()?.className).not.toContain("ant-btn-loading");
    const original = localDrafts.get(pendingKey()) as creation.DramaCreationCommand;
    expect(original.input.commandId).toBe(send.mock.calls[0][0].commandId);
    expectQuietCreation();
    await fillBudget("77");
    await flush();
    await act(async () => checkSubmission()!.click());
    await flush();
    expect(send).toHaveBeenCalledTimes(1);
    expect(observe).toHaveBeenCalledTimes(2);
    expect(observe.mock.calls[1][2]).toEqual(original);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/new");
    expect(localDrafts.get(pendingKey())).toEqual(original);
    expect(checkSubmission()?.disabled).toBe(false);
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"));
    expect((local?.[1] as { value: { budgetCredits: number } })?.value.budgetCredits).toBe(77);
});
test("重开确认拒绝后自动释放命令且保持表单可编辑", async () => {
    const record = savedCreation();
    spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: record.input.commandId!, operation: "production.start", workspaceId: "", state: "rejected", result: { message: "作品名称已存在" } } as api.DramaCommandReceipt);
    const send = spyOn(api, "createDrama");
    await render();
    expect(send).not.toHaveBeenCalled();
    expect(localDrafts.has(pendingKey())).toBe(false);
    expect(launch().disabled).toBe(false);
    expect(host.textContent).toContain("作品名称已存在");
    expectQuietCreation();
});
test("新建明确拒绝后保留同名也能以新编号再次开工", async () => {
    const send = spyOn(api, "createDrama")
        .mockImplementationOnce(async (body) => {
            throw new ApiError("此前提交已拒绝", { status: 409, details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: "production.start" } });
        })
        .mockResolvedValue(summary);
    await render();
    await act(async () => launch().click());
    await flush();
    expect(launch().disabled).toBe(false);
    await act(async () => launch().click());
    await flush();
    expect(send).toHaveBeenCalledTimes(2);
    expect(send.mock.calls[1][0].name).toBe(send.mock.calls[0][0].name);
    expect(send.mock.calls[1][0].commandId).not.toBe(send.mock.calls[0][0].commandId);
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/created-fixture");
});
test("服务端草稿原号确认拒绝后重开保留同名并生成新开工编号", async () => {
    draft = {
        projectId: "saved-draft",
        productionRevision: 7,
        name: "同名草稿",
        sourceFormat: "script",
        chapterCount: 1,
        selectedChapters: [0],
        settings,
        budgetMicrocredits: 42_000_000,
        form: { sourceText: source, startCommandId: "server-rejected-start" },
    } as DramaDraft;
    const query = spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: "server-rejected-start", projectId: "saved-draft", product: "studio", operation: "production.start", workspaceId: "", state: "rejected" } as api.DramaCommandReceipt);
    const save = spyOn(api, "saveDramaDraft").mockResolvedValue({ project: { id: "saved-draft" }, production: { revision: 8, hasDraftForm: false } } as api.DramaSummary);
    await render();
    expect(query).toHaveBeenCalledTimes(1);
    expect(query.mock.calls[0].slice(0, 2)).toEqual(["server-rejected-start", "saved-draft"]);
    expect(save).not.toHaveBeenCalled();
    await act(async () => launch().click());
    await flush();
    expect(save).toHaveBeenCalledTimes(1);
    expect(save.mock.calls[0][1]).toMatchObject({ name: "同名草稿", expectedRevision: 7, budgetMicrocredits: 42_000_000, start: true });
    expect(save.mock.calls[0][1].commandId).not.toBe("server-rejected-start");
    expectQuietCreation();
});
test("服务端草稿仍在接纳中只能回读原号，确认接受才打开作品", async () => {
    draft = {
        projectId: "saved-draft",
        productionRevision: 7,
        name: "原有草稿",
        sourceFormat: "script",
        chapterCount: 1,
        selectedChapters: [0],
        settings,
        budgetMicrocredits: 42_000_000,
        form: { sourceText: source, startCommandId: "server-admitting-start" },
    } as DramaDraft;
    const receipt = { commandId: "server-admitting-start", projectId: "saved-draft", product: "studio", operation: "production.start", workspaceId: "" };
    const read = spyOn(api, "getDramaCommand")
        .mockResolvedValueOnce({ ...receipt, state: "admitting" } as api.DramaCommandReceipt)
        .mockRejectedValueOnce(new Error("network unknown"))
        .mockResolvedValue({ ...receipt, state: "accepted" } as api.DramaCommandReceipt);
    const save = spyOn(api, "saveDramaDraft").mockResolvedValue({ project: { id: "saved-draft" }, production: { revision: 8, hasDraftForm: false } } as api.DramaSummary);
    await render();
    expect(save).not.toHaveBeenCalled();
    expect(launch().disabled).toBe(true);
    await act(async () => checkSubmission()!.click());
    await flush();
    expect(launch().disabled).toBe(true);
    await act(async () => checkSubmission()!.click());
    await flush();
    expect(read.mock.calls.map(([id]) => id)).toEqual(Array(3).fill("server-admitting-start"));
    expect(save).not.toHaveBeenCalled();
    expect(host.querySelector("[data-route]")?.textContent).toBe("/projects/saved-draft");
    expectQuietCreation();
});
test("拒绝后恢复本机稿并修改名称时使用新开工编号，不复活被拒绝的原号", async () => {
    await render();
    await fillBudget("77");
    await flush();
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"))!;
    const cached = local[1] as { value: { startCommandId: string } };
    cached.value.startCommandId = "original-fixture-command";
    await act(async () => root.unmount());
    client.clear();
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const record = savedCreation();
    spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: record.input.commandId!, operation: "production.start", workspaceId: "", state: "rejected", result: { message: "作品名称已存在" } } as api.DramaCommandReceipt);
    const send = spyOn(api, "createDrama").mockResolvedValue(summary);
    await render();
    expect(localDrafts.has(pendingKey())).toBe(false);
    expect(send).not.toHaveBeenCalled();
    expect(host.textContent).not.toContain("恢复并核对");
    expect(budget().value).toBe("77");
    await act(async () => {
        const name = host.querySelector<HTMLInputElement>('[placeholder="作品名称"]')!;
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(name, "全新合成作品");
        name.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(launch().disabled).toBe(false);
    await act(async () => launch().click());
    await flush();
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][0]).toMatchObject({ name: "全新合成作品", budgetMicrocredits: 77_000_000, start: true });
    expect(send.mock.calls[0][0].commandId).not.toBe(record.input.commandId);
    expect(send.mock.calls[0][0].commandId).toBeTruthy();
});
test("草稿保存等待期间的新修改保持本机未保存状态，不混入已提交输入", async () => {
    draft = { projectId: "saved-draft", productionRevision: 7, name: "已有草稿", sourceFormat: "script", chapterCount: 1, selectedChapters: [0], settings, budgetMicrocredits: 42_000_000, form: { sourceText: source } } as DramaDraft;
    let finish!: (value: api.DramaSummary) => void;
    const save = spyOn(api, "saveDramaDraft").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await render();
    const button = [...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === "保存为草稿")!;
    await act(async () => button.click());
    await fillBudget("77");
    await flush();
    await act(async () => finish({ project: { id: "saved-draft" }, production: { revision: 8, hasDraftForm: true } } as api.DramaSummary));
    await flush();
    expect(save.mock.calls[0][1]).toMatchObject({ budgetMicrocredits: 42_000_000, expectedRevision: 7 });
    expect(budget().value).toBe("77");
    const local = [...localDrafts.entries()].find(([key]) => key.includes("creation-form"));
    expect(local).toBeDefined();
    const saved = local![1] as { baseline: { budgetCredits: number }; value: { budgetCredits: number; productionRevision: number } };
    expect(saved.baseline.budgetCredits).toBe(42);
    expect(saved.value).toMatchObject({ budgetCredits: 77, productionRevision: 8 });
    expectQuietCreation();
});
