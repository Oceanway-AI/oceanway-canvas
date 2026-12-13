import { expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { ReactNode } from "react";

const dom = new Window({ url: "http://localhost/" });
Object.assign(globalThis, {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
});
const { act, useEffect } = await import("react");
const { createRoot } = await import("react-dom/client");
let pathname = "/canvas/one";
let mounts = 0;
let unmounts = 0;
function AgentProbe() {
    useEffect(() => {
        mounts++;
        return () => {
            unmounts++;
        };
    }, []);
    return <input aria-label="Agent 草稿" defaultValue="未发送草稿" />;
}
mock.module("react-router", () => ({ useLocation: () => ({ pathname }) }));
mock.module("@/lib/app-product", () => ({ appProduct: "drama" }));
mock.module("@/components/layout/app-top-nav", () => ({ AppWorkspaceShell: ({ children }: { children: ReactNode }) => <main>{children}</main> }));
mock.module("@/components/canvas/use-agent-panel-dock", () => ({ useAgentPanelDock: () => ({ active: false, width: 420 }) }));
mock.module("@/lib/workspace-route-modules", () => ({ preloadWorkspaceNavigationPages: () => {} }));
mock.module("@/stores/use-user-store", () => ({ useUserStore: (select: (s: { user: { id: number } }) => unknown) => select({ user: { id: 1 } }) }));
mock.module("@/stores/use-global-agent-store", () => ({ useGlobalAgentStore: { getState: () => ({ closeAgent: () => {} }) } }));
mock.module("@/layouts/drama-layout", () => ({ default: ({ children }: { children: ReactNode }) => <section>{children}</section> }));
mock.module("@/components/canvas/canvas-cloud-agent-panel", () => ({ CanvasCloudAgentPanel: AgentProbe }));
const { default: UserLayout } = await import("../../src/layouts/user-layout");

test("真实 UserLayout 和 ConfigProvider 在 Studio、影视、Drama 间不重挂 Agent", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const render = async (path: string) => {
        pathname = path;
        await act(async () =>
            root.render(
                <UserLayout>
                    <p>{path}</p>
                </UserLayout>,
            ),
        );
    };
    try {
        await render("/canvas/one");
        const input = host.querySelector("input")!;
        input.value = "只在组件内保留的人工草稿";
        for (const path of ["/projects/film", "/projects", "/drama", "/canvas", "/canvas/one", "/admin", "/projects"]) {
            await render(path);
            expect(host.querySelector("input"), path).toBe(input);
            expect(input.value).toBe("只在组件内保留的人工草稿");
            expect(mounts).toBe(1);
            expect(unmounts).toBe(0);
            expect(Boolean(input.closest("[hidden][inert]"))).toBe(path === "/drama");
        }
    } finally {
        await act(async () => root.unmount());
        host.remove();
        dom.happyDOM.abort();
    }
});
