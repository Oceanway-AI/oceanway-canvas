import { expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { ReactNode } from "react";

const dom = new Window({ url: "http://localhost/projects" });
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
const product = process.env.DRAMA_TEST_PRODUCT || "drama";
mock.module("@/lib/app-product", () => ({ appProduct: product, productHomePaths: { studio: "/", drama: "/drama", commerce: "/ecommerce" } }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { RouterProvider } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const page = (name: string) => () => <div data-original-page={name}>{name}</div>;
mock.module("@/pages/studio/projects", () => ({ default: page("studio-projects") }));
mock.module("@/pages/studio/project-detail", () => ({ default: page("studio-detail") }));
const DramaProductPage = (await import("../../src/pages/drama")).default;
mock.module("@/pages/studio/projects", () => ({ default: page("studio-projects") }));
mock.module("@/pages/studio/project-detail", () => ({ default: page("studio-detail") }));
mock.module("@/lib/workspace-route-modules", () => ({
    preloadWorkspaceRoute: async () => {},
    preloadWorkspaceNavigationPages: () => {},
    preloadWorkspaceRoute: () => {},
    workspaceRoutePages: {
        projects: page("projects"),
        projectCreate: page("create-project"),
        projectDetail: page("project-detail"),
        assets: page("assets"),
        settings: page("settings"),
        tasks: page("tasks"),
        canvas: page("canvases"),
        canvasProject: page("canvas-editor"),
        create: page("create"),
        ecommerce: page("commerce"),
        drama: DramaProductPage,
    },
}));
mock.module("@/components/auth/require-auth", () => ({ RequireAuth: ({ children }: { children: ReactNode }) => children }));
mock.module("@/components/auth/require-feature", () => ({ RequireFeature: ({ children }: { children: ReactNode }) => children }));
mock.module("@/components/auth/studio-route-boundary", () => ({ StudioRouteBoundary: ({ children }: { children: ReactNode }) => children }));
mock.module("@/components/layout/app-top-nav", () => ({ AppWorkspaceShell: ({ children }: { children: ReactNode }) => <div data-studio-shell>{children}</div> }));
mock.module("@/components/canvas/use-agent-panel-dock", () => ({ useAgentPanelDock: () => ({ active: false, width: 420 }) }));
mock.module("@/components/canvas/canvas-cloud-agent-panel", () => ({ CanvasCloudAgentPanel: () => <input aria-label="Agent 草稿" defaultValue="draft" /> }));
mock.module("@/components/suite/canvas-context", () => ({ SuiteCanvasGuard: ({ children }: { children: ReactNode }) => children }));
const { useUserStore } = await import("../../src/stores/use-user-store");
useUserStore.setState({ user: { id: "101", username: "free-user" } as never });
await import("../../src/layouts/drama-layout");
await import("../../src/layouts/user-layout");
const { router } = await import("../../src/router");

test("original route components stay in their configured product and preserve one Agent", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const query = new QueryClient();
    const open = async (path: string) => {
        await act(async () => {
            await router.navigate(path);
        });
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 10));
        });
    };
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={query}>
                    <RouterProvider router={router} />
                </QueryClientProvider>,
            ),
        );
        await open("/projects");
        const input = host.querySelector("input[aria-label='Agent 草稿']")!;
        (input as HTMLInputElement).value = "kept draft";
        const productProjects = product === "drama" ? "projects" : product === "studio" ? "studio-projects" : "commerce";
        const targets = [
            ["/projects", productProjects],
            ["/projects/new", product === "drama" ? "create-project" : productProjects],
            ["/projects/film-1", product === "drama" ? "project-detail" : product === "studio" ? "studio-detail" : "commerce"],
            ["/projects/film-1/e/episode-2?segmentId=segment-3", product === "drama" ? "project-detail" : productProjects],
            ["/assets", "assets"],
            ["/settings?section=preferences", "settings"],
            ["/tasks", "tasks"],
            ["/canvas", "canvases"],
            ["/canvas/canvas-1", "canvas-editor"],
        ];
        for (const [path, component] of targets) {
            await open(path);
            expect(host.querySelector(`[data-original-page="${component}"]`), path).not.toBeNull();
            expect(Boolean(host.querySelector('[data-ow-product="drama"]')), path).toBe(product === "drama");
            expect(host.querySelector("input[aria-label='Agent 草稿']")).toBe(input);
            expect((input as HTMLInputElement).value).toBe("kept draft");
            if (path.startsWith("/canvas/")) expect(input.closest("[hidden]"), "native editor Agent available").toBeNull();
        }
        if (product === "drama") {
            for (const [path, component] of [
                ["/drama/film", "projects"],
                ["/drama/space", "projects"],
                ["/drama/assets?tab=files#selected", "assets"],
                ["/drama/account?section=preferences", "settings"],
            ]) {
                await open(path);
                if (path.startsWith("/drama/assets")) expect(router.state.location).toMatchObject({ pathname: "/assets", search: "?tab=files", hash: "#selected" });
                expect(host.querySelector(`[data-original-page="${component}"]`), path).not.toBeNull();
                expect(host.querySelector('[data-ow-product="drama"]')).not.toBeNull();
            }
            for (const path of ["/drama/scripts", "/drama/restyle", "/drama/team"]) {
                await open(path);
                expect(host.textContent).toContain("暂未开放");
                expect(host.querySelector('a[href="/drama/film"]'), "usable film-project return").not.toBeNull();
                expect(host.querySelector("form")).toBeNull();
            }
        } else {
            for (const path of ["/drama/film", "/drama/space", "/drama/assets", "/drama/account", "/drama/scripts"]) {
                await open(path);
                expect(router.state.location.pathname).toBe(product === "commerce" ? "/ecommerce" : "/");
                expect(host.querySelector('[data-ow-product="drama"]')).toBeNull();
            }
        }
    } finally {
        await act(async () => root.unmount());
        router.dispose();
        query.clear();
        host.remove();
        dom.happyDOM.abort();
    }
});
