import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import DramaProductPage from "@/pages/drama";
import DramaLayout from "@/layouts/drama-layout";
import { dramaProductModule, dramaProductModules, dramaProductTitle, isDramaProductPath, isDramaProjectLibraryPath, isDramaWorkspacePath } from "@/lib/drama/product-navigation";
import { StudioRouteBoundary } from "@/components/auth/studio-route-boundary";
import { workspaceNavActiveId } from "@/components/layout/workspace-sidebar-nav";
import { useUserStore } from "@/stores/use-user-store";

function render(path: string) {
    return renderToStaticMarkup(
        <MemoryRouter initialEntries={[path]}>
            <DramaProductPage />
        </MemoryRouter>,
    );
}

describe("Drama product framework", () => {
    test("only the Drama project library and its two aliases share the production palette without entering the editor", () => {
        for (const path of ["/projects", "/projects/", "/drama/film", "/drama/space/"]) {
            expect(isDramaProjectLibraryPath(path, "drama")).toBe(true);
            expect(isDramaWorkspacePath(path, "drama")).toBe(true);
            expect(isDramaProjectLibraryPath(path, "studio")).toBe(false);
            expect(isDramaProjectLibraryPath(path, "commerce")).toBe(false);
        }
        for (const path of ["/projects/new", "/projects/film/e/ep", "/projectship", "/drama", "/drama/film/other", "/drama/assets", "/settings"]) {
            expect(isDramaProjectLibraryPath(path, "drama")).toBe(false);
        }
    });
    test("workspace hosting requires exact routes and the configured product", () => {
        for (const path of ["/projects", "/projects/new", "/projects/film/e/ep", "/canvas", "/canvas/one", "/assets", "/settings", "/tasks"]) {
            expect(isDramaWorkspacePath(path, "drama")).toBe(true);
            expect(isDramaWorkspacePath(path, "studio")).toBe(false);
            expect(isDramaWorkspacePath(path, "commerce")).toBe(false);
        }
        for (const path of ["/projectship", "/canvases", "/assets-private", "/settings/unknown", "/drama/scripts/private", "/drama", "/ecommerce"]) expect(isDramaWorkspacePath(path, "drama")).toBe(false);
    });
    test("home is the discovery center with product banners and no source branding or business editor", () => {
        const html = render("/drama");
        for (const title of ["创作工坊", "爆款 AI 剧", "免费资产", "剧本广场", "IP 广场", "首页轮播"]) expect(html).toContain(title);
        for (const path of ["/drama/film", "/canvas", "/drama/assets", "/drama/scripts"]) expect(html).toContain(`href="${path}"`);
        expect(html).toContain("OceanWay Drama");
        expect(html).not.toMatch(/跳跃视界|tiaoyue|来源|查看原作|原站|收录|限时五折|href="https?:\/\//);
        expect(html).toContain('aria-label="搜索作品"');
        expect(html.match(/class="discovery-work-card"/g)).toHaveLength(20);
        expect(html.match(/class="discovery-quick-card"/g)).toHaveLength(4);
        expect(html).toContain("/welcome/wing-it/banner.webp");
        expect(html).toContain("/brand/drama/discovery/work-20.jpg");
        expect(html).not.toMatch(/<(form|textarea)\b/);
        expect(html).not.toContain("drama-product-module");
    });

    test("each module can be reopened directly with its own title and home link", () => {
        for (const module of dramaProductModules) {
            const html = render(module.path + "/");
            expect(html).toContain(module.title);
            expect(html).toContain('href="/drama"');
            expect(dramaProductTitle(module.path)).toBe(`${module.title} · Drama`);
            if (module.entry) expect(html).toContain(`href="${module.entry.path}"`);
            else expect(html).toContain("暂未开放");
        }
    });

    test("unknown module URLs have a recoverable missing-page state", () => {
        for (const path of ["/drama/missing", "/drama/scripts/private-object"]) {
            expect(dramaProductModule(path)).toBeUndefined();
            expect(render(path)).toContain("页面未找到");
        }
        expect(isDramaProductPath("/dramatic")).toBe(false);
        expect(isDramaProductPath("/projects/film-1")).toBe(false);
        expect(workspaceNavActiveId("/projects/film-1")).toBe("projects");
    });

    test("Drama renders its original shell with active module navigation and Studio handoff", () => {
        const client = new QueryClient();
        const html = renderToStaticMarkup(
            <QueryClientProvider client={client}>
                <MemoryRouter initialEntries={["/drama/scripts"]}>
                    <DramaLayout>
                        <DramaProductPage />
                    </DramaLayout>
                </MemoryRouter>
            </QueryClientProvider>,
        );
        client.clear();
        expect(html).toContain('data-ow-product="drama"');
        expect(html).toContain('class="post-studio-rail"');
        expect(html).toContain('aria-label="剧本" aria-current="page"');
        expect(html).toContain('aria-label="打开主导航"');
        expect(html).toMatch(/<footer class="pw-footer">.*<a href="\/projects"[^>]*>Studio /);
        expect(html).not.toContain("app-workspace-sidebar");
        expect(html).not.toContain("app-page-header");
    });

    test("the existing feature gate protects direct framework links", () => {
        const before = useUserStore.getState().features;
        try {
            useUserStore.setState({ features: { ...before, shortDramaEnabled: false } });
            const html = renderToStaticMarkup(
                <MemoryRouter initialEntries={["/drama/scripts"]}>
                    <StudioRouteBoundary>
                        <DramaProductPage />
                    </StudioRouteBoundary>
                </MemoryRouter>,
            );
            expect(html).toContain("暂不可用");
            expect(html).not.toContain("剧本工作区筹备中");
        } finally {
            useUserStore.setState({ features: before });
        }
    });
});
