import { expect, test } from "bun:test";
import { resolve } from "node:path";

if (process.env.CANVAS_PANEL_RERENDER_CHILD !== "1") {
    test("measured canvas node panels keep their bounds across parent renders", () => {
        const run = Bun.spawnSync([process.execPath, "test", import.meta.path], {
            cwd: resolve(import.meta.dir, ".."),
            env: { ...process.env, CANVAS_PANEL_RERENDER_CHILD: "1" },
            timeout: 30000,
        });
        expect(run.exitCode, new TextDecoder().decode(run.stderr)).toBe(0);
    }, 35000);
} else {
    const { Window } = await import("happy-dom");
    const dom = new Window({ url: "https://studio.example.test/canvas/test" });
    const observers = new Set<() => void>();
    class LayoutObserver {
        constructor(private callback: () => void) {}
        observe() {
            observers.add(this.callback);
        }
        disconnect() {
            observers.delete(this.callback);
        }
        unobserve() {}
    }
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
        MutationObserver: dom.MutationObserver,
        ResizeObserver: LayoutObserver,
        getComputedStyle: dom.getComputedStyle.bind(dom),
        IS_REACT_ACT_ENVIRONMENT: true,
    }))
        Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
    const { act, createElement } = await import("react");
    const { createRoot } = await import("react-dom/client");
    const { CanvasNodePanelOverlay } = await import("@/components/canvas/canvas-workspace-overlays");
    const { CanvasNodeType } = await import("@/types/canvas");

    test("container resize followed by same-size child render does not restore nominal height positioning", async () => {
        let containerHeight = 700;
        let panelHeight = 318;
        Object.defineProperty(dom.HTMLElement.prototype, "scrollHeight", {
            configurable: true,
            get() {
                return this.hasAttribute("data-canvas-node-panel") ? panelHeight : 0;
            },
        });
        const container = dom.document.createElement("div");
        dom.document.body.append(container);
        Object.defineProperties(container, {
            clientWidth: { get: () => 1100 },
            clientHeight: { get: () => containerHeight },
        });
        container.getBoundingClientRect = () => new dom.DOMRect(0, 0, 1100, containerHeight);
        const root = createRoot(container as unknown as HTMLElement);
        const containerRef = { current: container as unknown as HTMLDivElement };
        const node = { id: "video", title: "Video", type: CanvasNodeType.Video, position: { x: 320, y: 350 }, width: 240, height: 150 };
        const viewport = { x: 0, y: 0, k: 1 };
        const render = (title: string) => createElement(CanvasNodePanelOverlay, { node, viewport, containerRef, allowOverflow: true, children: createElement("section", {}, title) });
        const top = () =>
            Number(
                container
                    .querySelector("[data-canvas-node-panel]")!
                    .getAttribute("style")!
                    .match(/translate3d\([^,]+,\s*([\d.-]+)px/)![1],
            );
        try {
            await act(async () => root.render(render("Agent open")));
            expect(top() + panelHeight).toBeLessThanOrEqual(containerHeight - 12);
            containerHeight = 720;
            await act(async () => {
                for (const observe of [...observers]) observe();
            });
            expect(top() + panelHeight).toBeLessThanOrEqual(containerHeight - 12);
            await act(async () => root.render(render("Agent closed")));
            expect(top() + panelHeight).toBeLessThanOrEqual(containerHeight - 12);
            panelHeight = 800;
            await act(async () => {
                for (const observe of [...observers]) observe();
            });
            const panel = container.querySelector<HTMLElement>("[data-canvas-node-panel]")!;
            expect(top() + parseFloat(panel.style.maxHeight)).toBeLessThanOrEqual(containerHeight - 12);
            expect(panel.style.overflowY).toBe("auto");
        } finally {
            await act(async () => root.unmount());
            container.remove();
            dom.happyDOM.abort();
        }
    });
}
