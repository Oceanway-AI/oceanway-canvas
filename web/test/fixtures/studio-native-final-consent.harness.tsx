import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { GenerationTask } from "@/services/api/task-center";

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
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { TaskDetailModal } = await import("@/pages/tasks/task-detail-modal");
const { apiClient } = await import("@/services/api/request");
afterAll(() => dom.happyDOM.abort());

test("an authoritative native bill is visible without a fabricated reserved state and confirms only its Task", async () => {
    const calls: { method: string | undefined; path: string | undefined; body: unknown }[] = [];
    apiClient.defaults.adapter = async (config) => {
        calls.push({ method: config.method, path: config.url, body: JSON.parse(config.data) });
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: {} } };
    };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const noop = () => {};
    const task: GenerationTask = { id: "native-video", type: "canvas_video", provider: "platform", status: "running", prompt: "Owned fixture", attempts: 1, createdAt: "2026-11-29T00:00:00Z", updatedAt: "2026-11-29T00:00:00Z" };
    const render = (fundsState: string, bill?: { state: "required" | "recorded"; totalPoints: string }) =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <TaskDetailModal
                        task={{ ...task, platformBilling: { fundsState, stateAvailable: fundsState !== "unknown", summary: "", finalWalletConsent: bill } }}
                        loading={false}
                        logs={[]}
                        logsLoading={false}
                        actingId=""
                        canvasName="Fixture"
                        modelName="Video"
                        onClose={noop}
                        onRetry={noop}
                        onExportDiagnostics={noop}
                        onPreviewMedia={noop}
                    />
                </App>
            </QueryClientProvider>,
        );
    const confirmation = () => [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("确认按"));
    try {
        await act(async () => render("unknown", { state: "required", totalPoints: "25.1234" }));
        expect(confirmation()?.textContent).toContain("25.1234");
        expect(document.body.textContent).not.toContain("原先预留");
        expect(document.body.textContent).not.toContain("原单结算");
        await act(async () => confirmation()!.click());
        expect(calls).toEqual([{ method: "post", path: "/tasks/native-video/final-wallet-consent", body: { totalPoints: "25.1234" } }]);
        expect(document.body.textContent).toContain("已确认");
        await act(async () => render("reserved", { state: "required", totalPoints: "26" }));
        expect(confirmation()?.textContent).toContain("26");
        await act(async () => render("unknown", { state: "recorded", totalPoints: "26" }));
        expect(confirmation()).toBeUndefined();
        await act(async () => render("settled"));
        expect(confirmation()).toBeUndefined();
        expect(calls).toHaveLength(1);
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
    }
});
