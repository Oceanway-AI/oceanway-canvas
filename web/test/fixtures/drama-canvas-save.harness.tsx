import { afterAll, expect, test, mock, spyOn } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasNodeData } from "@/types/canvas";
const dom = new Window({ url: "https://drama.example.test/canvas/c" });
for (const key of ["document", "navigator", "HTMLElement", "Element", "Node", "Event"] as const) Object.defineProperty(globalThis, key, { configurable: true, value: dom[key] });
Object.assign(globalThis, { window: dom, IS_REACT_ACT_ENVIRONMENT: true });
const { act, createContext, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { createMemoryRouter, RouterProvider } = await import("react-router");
mock.module("@/pages/projects/studio/edit-guard", () => ({ DramaEditContext: createContext(null) }));
let rejectWrite = false;
let writes = 0;
mock.module("@/services/drama-canvas-edit", () => ({
    saveDramaCanvasBinding: async (node: CanvasNodeData) => {
        writes++;
        if (rejectWrite) throw new Error("版本冲突，当前修改保留");
        return { revision: 2, value: node.metadata?.content };
    },
}));
const { useDramaCanvasEdits } = await import("@/pages/canvas/use-drama-canvas-edits");
const { CanvasSyncStatus } = await import("@/pages/canvas/canvas-sync-status");
const { useSyncProgressStore } = await import("@/stores/use-sync-progress-store");
afterAll(() => {
    mock.restore();
    dom.happyDOM.abort();
});

test("canvas flush skips clean readers, waits for writes but not refetch, and retains failed edits", async () => {
    const client = new QueryClient();
    let finishRead!: () => void;
    const refresh = spyOn(client, "invalidateQueries").mockImplementation(
        () =>
            new Promise<void>((r) => {
                finishRead = r;
            }),
    );
    let controller!: ReturnType<typeof useDramaCanvasEdits>;
    let edit!: (value: string) => void;
    let current!: CanvasNodeData[];
    function Editor() {
        const [nodes, setNodes] = useState<CanvasNodeData[]>([
            { id: "n", type: "text", metadata: { content: "原文", dramaBinding: { projectId: "p", id: "chapter", kind: "chapter", field: "sourceText", revision: 1, baseline: "原文" } } } as CanvasNodeData,
        ]);
        const ref = useRef(nodes);
        ref.current = nodes;
        current = nodes;
        controller = useDramaCanvasEdits("p", nodes, ref, setNodes);
        edit = (value) => setNodes((rows) => rows.map((n) => ({ ...n, metadata: { ...n.metadata, content: value } })));
        return <span role="status">{controller.error || (controller.saving ? "saving" : "idle")}</span>;
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const router = createMemoryRouter([{ path: "*", element: <Editor /> }]);
    await act(async () => {
        root.render(
            <QueryClientProvider client={client}>
                <RouterProvider router={router} />
            </QueryClientProvider>,
        );
    });
    await act(async () => {
        await controller.flush();
    });
    expect(refresh).not.toHaveBeenCalled();
    expect(writes).toBe(0);
    await act(async () => {
        edit("手工修改");
    });
    let finished = false;
    await act(async () => {
        await controller.flush().then(() => {
            finished = true;
        });
    });
    expect(finished).toBe(true);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(writes).toBe(1);
    expect(controller.dirty).toBe(false);
    finishRead();
    rejectWrite = true;
    await act(async () => {
        edit("下一处手工修改");
    });
    await act(async () => {
        await expect(controller.flush()).rejects.toThrow("版本冲突");
    });
    expect(controller.dirty).toBe(true);
    expect(current[0].metadata?.content).toBe("下一处手工修改");
    expect(host.textContent).toContain("版本冲突");
    await act(async () => {
        root.unmount();
    });
    client.clear();
    host.remove();
}, 2000);

test("failed canvas sync displays a failure instead of an endless spinner", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    useSyncProgressStore.getState().setProjectProgress("c", { phase: "error", message: "画布保存超过上限", localPhase: "saved", errorKind: "network" });
    await act(async () => {
        root.render(<CanvasSyncStatus projectId="c" />);
    });
    expect(host.querySelector('[role="status"]')?.getAttribute("aria-label")).toContain("画布保存超过上限");
    expect(host.querySelector(".animate-spin")).toBeNull();
    await act(async () => {
        root.unmount();
    });
    host.remove();
});
