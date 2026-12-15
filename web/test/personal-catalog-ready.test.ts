import { afterAll, afterEach, beforeEach, expect, spyOn, test } from "bun:test";
import { resolve } from "node:path";

if (process.env.PERSONAL_CATALOG_CHILD !== "1") {
    test("personal catalog readiness through the real session entry", () => {
        const run = Bun.spawnSync([process.execPath, "test", import.meta.path], { cwd: resolve(import.meta.dir, ".."), env: { ...process.env, PERSONAL_CATALOG_CHILD: "1" }, timeout: 30000 });
        expect(run.exitCode, new TextDecoder().decode(run.stderr)).toBe(0);
    }, 35000);
} else {
    const { Window } = await import("happy-dom");
    const dom = new Window({ url: "https://studio.example.test/create" });
    for (const [key, value] of Object.entries({
        window: dom,
        document: dom.document,
        navigator: dom.navigator,
        localStorage: dom.localStorage,
        sessionStorage: dom.sessionStorage,
        HTMLElement: dom.HTMLElement,
        SVGElement: dom.SVGElement,
        Element: dom.Element,
        Node: dom.Node,
        Event: dom.Event,
        CustomEvent: dom.CustomEvent,
        ShadowRoot: dom.ShadowRoot,
        MutationObserver: dom.MutationObserver,
        ResizeObserver: dom.ResizeObserver,
        getComputedStyle: dom.getComputedStyle.bind(dom),
        IS_REACT_ACT_ENVIRONMENT: true,
    })) {
        Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    }
    const { default: localforage } = await import("localforage");
    const storage = new Map<string, unknown>();
    localforage.getItem = async <T>(key: string) => (storage.get(key) as T) ?? null;
    localforage.setItem = async <T>(key: string, value: T) => {
        storage.set(key, value);
        return value;
    };
    localforage.removeItem = async (key: string) => {
        storage.delete(key);
    };
    const { apiClient, ApiError } = await import("@/services/api/request");
    const { applyUserSession, refreshSystemChannels, ensurePlatformModelDetail } = await import("@/lib/user-session");
    const { useUserStore } = await import("@/stores/use-user-store");
    const { useConfigStore } = await import("@/stores/use-config-store");
    const { useModelCatalogStore, assertCatalogSubmission } = await import("@/stores/use-model-catalog-store");
    const { resetRemoteUserDataSync } = await import("@/services/user-data-sync");
    const { platformAgentImagePolicy } = await import("@/lib/platform-models");
    const { act, createElement } = await import("react");
    const { createRoot } = await import("react-dom/client");
    const { ModelPicker } = await import("@/components/model-picker");
    const { AuthSessionHydrator } = await import("@/components/auth/auth-session-hydrator");
    const { invalidateAuthSessionCache } = await import("@/services/api/auth");
    const user = (id = "1") => ({ id, username: id, displayName: id, role: "user" as const, status: "active" as const, createdAt: "2026-12-03", updatedAt: "2026-12-03" });
    const models = () => useConfigStore.getState().config.channels.flatMap((c) => c.models);
    const textPage = (names = ["text-default"], cursor = "") => ({
        source: "platform",
        catalogRevision: "text-v1",
        hasMore: Boolean(cursor),
        nextCursor: cursor,
        channels: [
            {
                id: "oceanway-platform",
                name: "OceanWay",
                displayName: "OceanWay",
                models: names.map((name) => ({
                    id: name,
                    modelKey: name,
                    capability: "text",
                    displayName: name,
                    available: true,
                    priceLabel: "",
                    icon: "",
                    pricingMode: "platform",
                    protocol: "openai-chat",
                    platform: {
                        state: "summary",
                        model_name: name,
                        model_type: "text",
                        is_default: name === "text-default",
                        invocation_status: "published_text",
                        text_capability_complete: true,
                        text_capability_revision: "text-cap-1",
                        price: { status: "available", version: "p1", rates: { input: "1" }, rate_unit: "million_tokens" },
                        content: { text_capability: { context_window_tokens: 10000, max_output_tokens: 1000, max_images: 2, max_image_bytes: 1048576 } },
                        image_input_policy: { max_images_per_inspection: 2, max_image_observations_per_run: 4, max_source_image_bytes: 1048576, max_encoded_images_bytes: 4194304, max_request_bytes: 8388608 },
                    },
                })),
            },
        ],
    });
    const form = (kind: "image" | "video") => ({
        editor: "studio-native.v1",
        kind,
        default_variant: "v1",
        variants: [
            {
                id: "v1",
                gateway_protocol: "media",
                specifications_schema: { type: "object", properties: {} },
                defaults: {},
                binding: { id: "native", protocol: "media", path: "/generate", method: "POST", modes: ["async"], parameter_rules: {}, native_reference_inputs: [] },
            },
        ],
    });
    async function packet(names = ["image-default", "wan-last"], revision = "a".repeat(64)) {
        const forms: Record<string, ReturnType<typeof form>> = {};
        const rows = [];
        for (const [index, name] of names.entries()) {
            const kind = name.startsWith("image") ? "image" : "video";
            const value = form(kind);
            const hash = new Bun.CryptoHasher("sha256").update(JSON.stringify(value)).digest("hex");
            forms[hash] = value;
            rows.push({
                id: index + 1,
                model_name: name,
                model_type: kind,
                model_series: kind,
                logical_model: name,
                form_revision: hash,
                is_default: name.endsWith("default"),
                submission: "workbench",
                price: { status: "available", version: "p1", rate_unit: "second", rates: { seconds: "150" } },
                capability_revision: "c1",
                connection_revision: 1,
            });
        }
        return { version: "picker-media.v2", scope_revision: "b".repeat(64), revision, reset: true, item_count: rows.length, form_count: Object.keys(forms).length, forms, upsert: rows, order: rows.map((r) => r.id) };
    }
    function deferred<T>() {
        let resolve!: (value: T) => void;
        let reject!: (error: unknown) => void;
        const promise = new Promise<T>((yes, no) => {
            resolve = yes;
            reject = no;
        });
        return { promise, resolve, reject };
    }
    let readText: (cursor: string) => Promise<unknown>;
    let readMedia: () => Promise<unknown>;
    let reads: string[];
    let workspaceDenial: number | undefined;
    let dramaPicker = false;
    beforeEach(async () => {
        invalidateAuthSessionCache();
        await applyUserSession({ provider: "platform", user: null });
        storage.clear();
        dom.localStorage.clear();
        dom.sessionStorage.clear();
        dom.happyDOM.setURL("https://studio.example.test/create");
        reads = [];
        workspaceDenial = undefined;
        dramaPicker = false;
        readText = async () => textPage();
        readMedia = () => packet();
        apiClient.defaults.adapter = async (config) => {
            reads.push(config.url!);
            if (config.url === "/auth/workspace-context" && workspaceDenial) throw new ApiError("当前空间已不可用", { status: workspaceDenial });
            let data: unknown;
            if (config.url === "/model-catalog/summaries") {
                if (dramaPicker) expect(config.params.model_type).toBe("text");
                data = await readText(config.params?.cursor || "");
            } else if (config.url === "/model-catalog/media-snapshot") data = await readMedia();
            else if (config.url === "/auth/workspace-context")
                data = {
                    userId: useUserStore.getState().user!.id,
                    workspaceId: "personal",
                    workspaceName: "Personal",
                    workspaceKind: "personal",
                    membershipGeneration: 0,
                    supported: true,
                    completeMediaPicker: true,
                    dramaPicker,
                    pickerSession: "session-" + useUserStore.getState().user!.id,
                };
            else if (config.url === "/user-data/snapshot") data = { assets: [], projects: [] };
            else if (config.url === "/auth/session") data = { provider: "platform", user: user() };
            else throw new Error(`Unexpected request ${config.url}`);
            return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } };
        };
    });
    afterEach(() => resetRemoteUserDataSync());
    afterAll(() => dom.happyDOM.abort());

    test("Drama uses the verified Studio domains, defaults and unchanged media forms without a second model list", async () => {
        dramaPicker = true;
        const initial = await packet(["image-default", "video-default", "wan-last"]);
        const drama = Object.fromEntries(
            Object.entries(initial.forms).map(([hash, form]) => [hash, { capability: form.kind, ...(form.kind === "video" ? { tailFrameChain: true, videoRatios: ["9:16"], maxVideoSeconds: 15 } : { imageRatios: ["16:9"] }) }]),
        );
        readMedia = async () => ({ ...initial, drama });
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels({ reusePagination: true });
        const first = useModelCatalogStore.getState().drama!;
        expect(first.defaults.video.modelKey).toBe("video-default");
        expect(first.defaults.text.modelKey).toBe("text-default");
        expect(first.options.video[1]).toMatchObject({ tailFrameChain: true, maxVideoSeconds: 15, videoRatios: ["9:16"] });
        expect(first.options.image[0].imageRatios).toEqual(["16:9"]);
        expect(reads.filter((path) => path.startsWith("/model-catalog/")).sort()).toEqual(["/model-catalog/media-snapshot", "/model-catalog/summaries"]);
        readMedia = async () => ({ version: initial.version, scope_revision: initial.scope_revision, revision: initial.revision, base: initial.revision, unchanged: true, item_count: initial.item_count, form_count: initial.form_count });
        await refreshSystemChannels();
        expect(useModelCatalogStore.getState().drama).toEqual(first);
        expect(reads).not.toContain("/dramas/models");
        expect(reads).not.toContain("/model-catalog/detail");
        await applyUserSession({ provider: "platform", user: null });
        expect(useModelCatalogStore.getState().drama).toBeUndefined();
    });

    test("Drama rejects media with missing projection rather than reading a fallback catalog", async () => {
        dramaPicker = true;
        await applyUserSession({ provider: "platform", user: user() });
        expect(useModelCatalogStore.getState().media.verified).toBe(false);
        expect(useModelCatalogStore.getState().drama?.options.video).toHaveLength(0);
        expect(useModelCatalogStore.getState().drama?.defaults.text.modelKey).toBe("text-default");
        const start = reads.length;
        const valid = await packet(["image-default", "video-default"]);
        readMedia = async () => ({ ...valid, drama: Object.fromEntries(Object.entries(valid.forms).map(([hash, form]) => [hash, { capability: form.kind }])) });
        await refreshSystemChannels({ reusePagination: true });
        expect(reads.slice(start).filter((path) => path.startsWith("/model-catalog/"))).toEqual(["/model-catalog/media-snapshot"]);
        expect(useModelCatalogStore.getState().drama?.defaults.video.modelKey).toBe("video-default");
        expect(reads).not.toContain("/dramas/models");
    });

    test("slow text last page does not block complete image/video controls", async () => {
        const last = deferred<unknown>();
        readText = async (cursor) => (cursor ? last.promise : textPage(["text-first"], "last"));
        await applyUserSession({ provider: "platform", user: user() });
        expect(useUserStore.getState().hydrated).toBe(true);
        expect(useModelCatalogStore.getState().media).toMatchObject({ status: "ready", verified: true });
        expect(useModelCatalogStore.getState().text.status).toBe("loading");
        expect(models()).toContain("wan-last");
        expect(models()).not.toContain("text-first");
        last.resolve(textPage(["text-default"]));
        await refreshSystemChannels();
        expect(models()).toContain("text-first");
        expect(models()).toContain("text-default");
        expect(useConfigStore.getState().config.textModel).toBe("oceanway-platform::text-default");
        const count = reads.length;
        await ensurePlatformModelDetail("oceanway-platform::text-default");
        await ensurePlatformModelDetail("oceanway-platform::wan-last");
        expect(reads.length).toBe(count);
        const text = useConfigStore.getState().config.channels[0].modelDetails!.find((m) => m.model === "text-default")!.platform!;
        expect(text.state).toBe("summary");
        expect(platformAgentImagePolicy(text)?.max_images_per_inspection).toBe(2);
    });

    test("catalog reads overlap slow local draft hydration and publish only after hydration", async () => {
        const restored = deferred<void>();
        const started = deferred<void>();
        const previous = localforage.getItem;
        localforage.getItem = async <T>(key: string) => {
            if (useUserStore.getState().workspaceContext?.pickerSession) {
                started.resolve();
                await restored.promise;
            }
            return previous<T>(key);
        };
        try {
            const loading = applyUserSession({ provider: "platform", user: user() });
            await started.promise;
            expect(reads).toContain("/model-catalog/media-snapshot");
            expect(reads).toContain("/model-catalog/summaries");
            expect(useUserStore.getState().hydrated).toBe(false);
            expect(models()).not.toContain("wan-last");
            restored.resolve();
            await loading;
            expect(models()).toContain("wan-last");
        } finally {
            restored.resolve();
            localforage.getItem = previous;
        }
    });

    test("media failure does not invalidate text and a text workspace does not wait for media", async () => {
        const media = deferred<unknown>();
        readMedia = () => media.promise;
        dom.happyDOM.setURL("https://studio.example.test/create?mode=text");
        await applyUserSession({ provider: "platform", user: user() });
        expect(useModelCatalogStore.getState().text.verified).toBe(true);
        expect(models()).toContain("text-default");
        media.reject(new ApiError("media unavailable", { status: 503 }));
        await refreshSystemChannels();
        expect(useModelCatalogStore.getState().text.verified).toBe(true);
        expect(useModelCatalogStore.getState().media.verified).toBe(false);
        expect(() => assertCatalogSubmission("text")).not.toThrow();
        expect(() => assertCatalogSubmission("video")).toThrow();
    });

    test("an incomplete selectable text summary cannot announce ready or trigger a detail scan", async () => {
        readText = async () => {
            const page = textPage(["text-default", "text-last"]);
            page.channels[0].models[1].platform.text_capability_complete = false;
            return page;
        };
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        expect(useModelCatalogStore.getState().text).toMatchObject({ status: "error", verified: false });
        expect(models()).not.toContain("text-last");
        expect(models()).toContain("wan-last");
        expect(reads).not.toContain("/model-catalog/detail");
    });

    test("hot updates keep the full old version until the replacement is ready", async () => {
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        const next = deferred<unknown>();
        readMedia = () => next.promise;
        const refreshing = refreshSystemChannels();
        const alsoRefreshing = refreshSystemChannels();
        expect(models()).toContain("wan-last");
        expect(useModelCatalogStore.getState().media.status).toBe("ready");
        next.resolve(await packet(["image-default", "wan-new"], "c".repeat(64)));
        await Promise.all([refreshing, alsoRefreshing]);
        expect(models()).toContain("wan-new");
        expect(models()).not.toContain("wan-last");
        expect(useModelCatalogStore.getState().media.refreshing).toBe(false);
    });

    test("temporary failure preserves controls and selected drafts but blocks new media submission", async () => {
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        useConfigStore.getState().updateConfig("model", "oceanway-platform::wan-last");
        const old = useConfigStore.getState().config.channels[0].modelDetails;
        readMedia = async () => {
            throw new ApiError("offline", { status: 503 });
        };
        await refreshSystemChannels();
        expect(models()).toContain("wan-last");
        expect(useConfigStore.getState().config.channels[0].modelDetails?.find((m) => m.model === "wan-last")?.platform).toEqual(old?.find((m) => m.model === "wan-last")?.platform);
        expect(useModelCatalogStore.getState().media).toMatchObject({ status: "ready", verified: false, error: "offline" });
        expect(() => assertCatalogSubmission("video")).toThrow();
        expect(() => assertCatalogSubmission("text")).not.toThrow();
    });

    test("confirmed media denial removes only the revoked domain", async () => {
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        readMedia = async () => {
            throw new ApiError("revoked", { status: 403 });
        };
        await refreshSystemChannels();
        expect(models()).not.toContain("wan-last");
        expect(models()).toContain("text-default");
        expect(dom.sessionStorage.getItem("studio:personal-media-picker:v2")).toBeNull();
    });

    test("a revoked catalog during quote preparation prevents the first generation POST", async () => {
        const { submitPlatformTask } = await import("@/services/platform-task-submission");
        await applyUserSession({ provider: "platform", user: user() });
        const quote = deferred<{ previewUserId: string; previewBinding: string; capability_revision: string; connection_revision: number; price_version: string; wallet_points: string; allowed: boolean; combination_supported: boolean }>();
        let posts = 0;
        const pending = submitPlatformTask(
            { commandId: "quote-revoked", type: "canvas_video", prompt: "frame", platform: { expectedPriceVersion: "p1" } },
            {
                scope: () => "catalog-quote",
                preview: () => quote.promise,
                create: async () => {
                    posts++;
                    return { id: "unexpected" } as import("@/services/api/task-center").GenerationTask;
                },
                recover: async () => {
                    throw new Error("not submitted");
                },
            },
        );
        const media = useModelCatalogStore.getState().media;
        useModelCatalogStore.setState({ media: { ...media, verified: false } });
        quote.resolve({ previewUserId: "catalog-quote", previewBinding: "quote", capability_revision: "a".repeat(64), connection_revision: 1, price_version: "p1", wallet_points: "1", allowed: true, combination_supported: true });
        await expect(pending).rejects.toThrow("模型目录暂时无法确认");
        expect(posts).toBe(0);
    });

    test("unconfirmed catalog blocks a new media command while an already sent command recovers by its original ID", async () => {
        const { submitPlatformTask } = await import("@/services/platform-task-submission");
        const input = { commandId: "catalog-original", type: "canvas_video", prompt: "frame", platform: { mediaGenerationV1: true, expectedPriceVersion: "p1" } };
        await applyUserSession({ provider: "platform", user: user() });
        let posts = 0;
        const deps = {
            scope: () => "catalog-recovery",
            create: async () => {
                posts++;
                throw new Error("lost create response");
            },
            recover: async () => {
                throw new Error("original pending");
            },
        };
        await expect(submitPlatformTask(input, deps)).rejects.toThrow("original pending");
        const media = useModelCatalogStore.getState().media;
        useModelCatalogStore.setState({ media: { ...media, verified: false } });
        const recovered = await submitPlatformTask(input, { ...deps, recover: async (id) => ({ id }) as import("@/services/api/task-center").GenerationTask });
        expect(recovered.id).toBe("catalog-original");
        expect(posts).toBe(1);
        await expect(submitPlatformTask({ ...input, commandId: "catalog-new" }, deps)).rejects.toThrow("模型目录暂时无法确认");
        expect(posts).toBe(1);
    });

    test("old identity's late snapshot cannot overwrite the next identity", async () => {
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        const old = deferred<unknown>();
        readMedia = () => old.promise;
        const refresh = refreshSystemChannels();
        await Promise.resolve();
        readMedia = () => packet(["image-default", "wan-account-2"]);
        await applyUserSession({ provider: "platform", user: user("2") });
        old.resolve(await packet(["image-default", "wan-old"]));
        await refresh;
        expect(models()).toContain("wan-account-2");
        expect(models()).not.toContain("wan-old");
    });

    test("a cold old session returning after account switch cannot replace remote sync ownership", async () => {
        const remoteSync = await import("@/services/user-data-sync");
        const initialized = spyOn(remoteSync, "initializeRemoteUserDataSession");
        const oldMedia = deferred<unknown>();
        const waiting = new Promise<void>((resolve) => {
            const stop = useModelCatalogStore.subscribe((state) => {
                if (useUserStore.getState().user?.id === "1" && state.media.refreshing) {
                    stop();
                    resolve();
                }
            });
        });
        readMedia = () => oldMedia.promise;
        try {
            const alice = applyUserSession({ provider: "platform", user: user("1") });
            await waiting;
            readMedia = () => packet(["image-default", "wan-account-2"]);
            await applyUserSession({ provider: "platform", user: user("2") });
            expect(initialized.mock.calls.map(([owner]) => owner)).toEqual(["2"]);
            oldMedia.resolve(await packet(["image-default", "wan-account-1"]));
            await alice;
            expect(initialized.mock.calls.map(([owner]) => owner)).toEqual(["2"]);
            expect(useUserStore.getState().user?.id).toBe("2");
            expect(useUserStore.getState().hydrated).toBe(true);
            expect(remoteSync.hasRemoteUserDataSyncSession()).toBe(true);
            expect(models()).toContain("wan-account-2");
            expect(models()).not.toContain("wan-account-1");
        } finally {
            initialized.mockRestore();
        }
    });

    test("text startup unauthorized response prevents a late media startup from restoring private cache", async () => {
        const lateMedia = deferred<unknown>();
        const text = deferred<unknown>();
        readMedia = () => lateMedia.promise;
        readText = () => text.promise;
        const denied = new Promise<void>((resolve) => {
            const stop = useModelCatalogStore.subscribe((state) => {
                if (state.complete && state.text.status === "error") {
                    stop();
                    resolve();
                }
            });
        });
        const startup = applyUserSession({ provider: "platform", user: user() });
        text.reject(new ApiError("session revoked", { status: 401 }));
        await denied;
        expect(dom.sessionStorage.getItem("studio:personal-media-picker:v2")).toBeNull();
        lateMedia.resolve(await packet());
        await startup;
        expect(models()).not.toContain("wan-last");
        expect(dom.sessionStorage.getItem("studio:personal-media-picker:v2")).toBeNull();
        expect(useModelCatalogStore.getState().media.verified).toBe(false);
    });

    test("the actual text picker selects a complete summary locally without loading layout", async () => {
        readText = async () => textPage(["text-default", "text-last"]);
        await applyUserSession({ provider: "platform", user: user() });
        await refreshSystemChannels();
        const selected: string[] = [];
        function Picker() {
            const config = useConfigStore((state) => state.config);
            return createElement(ModelPicker, { config, capability: "text", value: "oceanway-platform::text-default", onChange: (model: string) => selected.push(model) });
        }
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const before = reads.length;
        try {
            await act(async () => root.render(createElement(Picker)));
            await act(async () => host.querySelector<HTMLButtonElement>("button")!.click());
            const series = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("text-last"));
            await act(async () => series!.click());
            const last = document.querySelector<HTMLButtonElement>('[data-model-picker-item][data-model-id="text-last"]');
            expect(last).not.toBeNull();
            await act(async () => last!.click());
            expect(selected).toEqual(["oceanway-platform::text-last"]);
            expect(reads.length).toBe(before);
            expect(host.querySelector('[aria-busy="true"]')).toBeNull();
            expect(host.textContent).not.toContain("正在加载");
            expect(host.querySelector("[role=status]")).toBeNull();
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });

    test("focus refresh and offline/online reuse the mounted session without removing controls", async () => {
        dom.happyDOM.setURL("https://studio.example.test/platform/login/complete");
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        function verifiedMedia() {
            if (useModelCatalogStore.getState().media.verified) return Promise.resolve();
            return new Promise<void>((resolve) => {
                const stop = useModelCatalogStore.subscribe((state) => {
                    if (state.media.verified) {
                        stop();
                        resolve();
                    }
                });
            });
        }
        try {
            await act(async () => root.render(createElement(AuthSessionHydrator, { children: createElement("span", null, "workspace") })));
            await act(async () => {
                await verifiedMedia();
            });
            expect(models()).toContain("wan-last");
            await act(async () => dom.dispatchEvent(new dom.Event("offline")));
            expect(models()).toContain("wan-last");
            expect(useModelCatalogStore.getState().media.verified).toBe(false);
            readMedia = () => packet(["image-default", "wan-updated"], "d".repeat(64));
            await act(async () => {
                dom.dispatchEvent(new dom.Event("online"));
                await verifiedMedia();
            });
            expect(models()).toContain("wan-updated");
            expect(models()).not.toContain("wan-last");
            readMedia = () => packet(["image-default", "wan-focus"], "e".repeat(64));
            const changed = new Promise<void>((resolve) => {
                const stop = useConfigStore.subscribe(() => {
                    if (models().includes("wan-focus")) {
                        stop();
                        resolve();
                    }
                });
            });
            await act(async () => {
                dom.dispatchEvent(new dom.Event("focus"));
                await changed;
            });
            expect(models()).toContain("wan-focus");
            expect(reads.filter((path) => path === "/model-catalog/media-snapshot")).toHaveLength(3);
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });

    test.each([401, 403])("workspace denial %s on focus clears scope and fences late catalog responses", async (status) => {
        dom.happyDOM.setURL("https://studio.example.test/platform/login/complete");
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const ready = new Promise<void>((resolve) => {
            const stop = useModelCatalogStore.subscribe((state) => {
                if (state.media.verified) {
                    stop();
                    resolve();
                }
            });
        });
        try {
            await act(async () => root.render(createElement(AuthSessionHydrator, { children: createElement("span", null, "workspace") })));
            await act(async () => {
                await ready;
            });
            expect(models()).toContain("wan-last");
            const late = deferred<unknown>();
            readMedia = () => late.promise;
            let pendingRefresh!: Promise<void>;
            await act(async () => {
                pendingRefresh = refreshSystemChannels();
            });
            workspaceDenial = status;
            const denied = new Promise<void>((resolve) => {
                const stop = useModelCatalogStore.subscribe((state) => {
                    if (!state.media.verified && state.media.error) {
                        stop();
                        resolve();
                    }
                });
            });
            await act(async () => {
                dom.dispatchEvent(new dom.Event("focus"));
                await denied;
            });
            await act(async () => {
                late.resolve(await packet());
                await pendingRefresh;
            });
            expect(() => assertCatalogSubmission("video")).toThrow();
            expect(models()).toEqual([]);
            expect(dom.sessionStorage.getItem("studio:personal-media-picker:v2")).toBeNull();
            expect(useUserStore.getState().workspaceError).toBe("当前空间已不可用");
            await act(async () => {
                await refreshSystemChannels();
            });
            expect(models()).toEqual([]);
            // Only a successful workspace recheck may restore the controls.
            workspaceDenial = undefined;
            readMedia = () => packet();
            const restored = new Promise<void>((resolve) => {
                const stop = useModelCatalogStore.subscribe((state) => {
                    if (state.media.verified) {
                        stop();
                        resolve();
                    }
                });
            });
            await act(async () => {
                dom.dispatchEvent(new dom.Event("focus"));
                await restored;
            });
            expect(useUserStore.getState().workspaceError).toBeNull();
            expect(models()).toContain("wan-last");
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });
}
