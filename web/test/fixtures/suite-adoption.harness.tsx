import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { SuiteSnapshot, SuiteCandidate } from "@/services/api/suite";

const dom = new Window({ url: "https://studio.example.test" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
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
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const saved = new Map<string, unknown>();
const localforage = (await import("localforage")).default;
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => structuredClone(saved.get(key) ?? null),
        setItem: async (key: string, value: unknown) => {
            saved.set(key, structuredClone(value));
            return value;
        },
        removeItem: async (key: string) => {
            saved.delete(key);
        },
    }) as LocalForage;
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { SourceCandidateContent } = await import("@/components/suite/source-candidates");
const { MemoryRouter } = await import("react-router");
const { apiClient, ApiError } = await import("@/services/api/request");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
afterAll(() => dom.happyDOM.abort());
const tick = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20));
    });
const button = (label: string) => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.replaceAll(" ", "") === label.replaceAll(" ", ""));

test("source comparison requires confirmation, cancel does not adopt, and a conflict cannot auto-adopt a newer baseline", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ workspaceContext: { userId: "alice", workspaceId: "space_a", workspaceKind: "personal", workspaceName: "", membershipGeneration: 1, supported: true } });
    const ref = { ownerProduct: "drama" as const, workspaceId: "space_a", projectId: "p" };
    const target = { project: ref, slotId: "still" as const, episodeId: "e", shotId: "s" };
    const media = { assetId: "a", versionId: "v", fileId: "f", sha256: "a".repeat(64) };
    const snapshot: SuiteSnapshot = {
        ref,
        title: "Original source",
        revision: 4,
        actions: ["slot:adopt"],
        sourceUrl: "https://studio.example.test/drama/p",
        truncated: false,
        slots: [{ target, baseline: { sourceRevision: 4, slotRevision: 0 }, label: "镜头一", excerpt: "Original dialogue" }],
    };
    const candidate: SuiteCandidate = {
        payload: { environment: "m2", id: "c", version: 1, actorId: "alice", canvasId: "canvas", commandId: "save", target, baseline: { sourceRevision: 4, slotRevision: 0 }, media },
        resourceId: "r",
        createdAt: new Date().toISOString(),
    };
    const writes: unknown[] = [];
    apiClient.defaults.adapter = async (config) => {
        if (config.method === "post") {
            writes.push(JSON.parse(config.data));
            throw new ApiError("源版本冲突", { status: 409 });
        }
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: config.url?.endsWith("/candidates") ? { items: [candidate], history: [], truncated: false } : snapshot } };
    };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <MemoryRouter>
                        <App>
                            <SourceCandidateContent projectId="p" scope="alice:space_a" />
                        </App>
                    </MemoryRouter>
                </QueryClientProvider>,
            ),
        );
        await tick();
        await tick();
        expect(writes).toHaveLength(0);
        await act(async () => button("比较并采用此版本")!.click());
        expect(document.body.textContent).toContain("确认采用固定图片版本");
        expect(writes).toHaveLength(0);
        await act(async () => button("取消")!.click());
        expect(writes).toHaveLength(0);
        await act(async () => button("比较并采用此版本")!.click());
        await act(async () => button("确认采用此版本")!.click());
        await tick();
        expect(writes).toHaveLength(1);
        expect(writes[0]).toMatchObject({ candidateId: "c", candidateVersion: 1 });
        expect(Object.keys(writes[0] as object).sort()).toEqual(["candidateId", "candidateVersion", "commandId"]);
        expect(document.body.textContent).toContain("源版本冲突");
        await act(async () => button("取消")!.click());
        snapshot.slots[0]!.baseline.slotRevision = 1;
        await act(async () => button("刷新比较")!.click());
        await tick();
        expect(button("比较并采用此版本")?.disabled).toBe(true);
        expect(writes).toHaveLength(1);
        expect(saved.size).toBe(0);
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
    }
});
