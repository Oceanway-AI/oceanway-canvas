import { dirname, resolve } from "node:path";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

const webDir = dirname(fileURLToPath(import.meta.url));
const appVersion = process.env.CANVAS_BUILD_VERSION?.trim() || readFileSync(resolve(webDir, "../VERSION"), "utf8").trim();
const buildCommit = process.env.CANVAS_BUILD_COMMIT?.trim() || process.env.VITE_BUILD_COMMIT?.trim() || "unknown";
const buildTime = process.env.CANVAS_BUILD_TIME?.trim() || process.env.VITE_BUILD_TIME?.trim() || "unknown";
const appChangelog = readFileSync(resolve(webDir, "../CHANGELOG.md"), "utf8");
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET?.trim() || "http://127.0.0.1:8080";
const appBasePath = (process.env.VITE_APP_BASE_PATH || "/").replace(/\/$/, "");

// Group shared code only when it is used by the same Drama entry points.
// Following dynamic imports here would preload whole workspaces on sign-in.
const startupModules = new Map<string, string>();
function dramaStartupChunk(id: string, graph: { getModuleInfo(id: string): { importedIds: string[] } | null }) {
    if (htmlProduct !== "drama") return;
    if (startupModules.size === 0) {
        const roots = {
            boot: "main.tsx",
            public: "welcome-application.tsx",
            app: "application.tsx",
            session: "lib/user-session.ts",
            shell: "layouts/user-layout.tsx",
            library: "pages/projects/index.tsx",
            create: "pages/projects/create.tsx",
            production: "pages/projects/detail.tsx",
            agent: "components/canvas/canvas-cloud-agent-panel.tsx",
            canvas: "pages/canvas/project.tsx",
        };
        for (const [name, file] of Object.entries(roots)) {
            const modules = new Set([resolve(webDir, "src", file).replaceAll("\\", "/")]);
            for (const key of modules) {
                startupModules.set(key, (startupModules.get(key) ?? "drama") + "-" + name);
                for (const child of graph.getModuleInfo(key)?.importedIds ?? []) modules.add(child);
            }
        }
    }
    return startupModules.get(id);
}

let htmlProduct = "studio";

export default defineConfig({
    base: `${appBasePath}/`,
    plugins: [
        react(),
        {
            name: "app-product-html",
            buildStart() {
                startupModules.clear();
            },
            configResolved(config) {
                htmlProduct = ["studio", "drama", "commerce"].includes(config.env.VITE_APP_PRODUCT) ? config.env.VITE_APP_PRODUCT : "studio";
            },
            transformIndexHtml(html) {
                return html.replace('<html lang="zh-CN"', `<html lang="zh-CN" data-app-product="${htmlProduct}"`);
            },
        },
    ],
    define: {
        __APP_VERSION__: JSON.stringify(appVersion),
        __APP_CHANGELOG__: JSON.stringify(appChangelog),
        "import.meta.env.VITE_APP_VERSION": JSON.stringify(appVersion),
        "import.meta.env.VITE_BUILD_COMMIT": JSON.stringify(buildCommit),
        "import.meta.env.VITE_BUILD_TIME": JSON.stringify(buildTime),
    },
    server: {
        proxy: {
            [`${appBasePath}/api`]: {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
                ws: true,
                rewrite: (path) => path.slice(appBasePath.length),
            },
        },
    },
    resolve: {
        alias: {
            "@": resolve(webDir, "src"),
        },
    },
    build: {
        rolldownOptions: {
            output: {
                strictExecutionOrder: true,
                codeSplitting: {
                    // Keep route-level lazy imports isolated. Recursively merging dependencies
                    // pulls unrelated pages into the initial modulepreload graph.
                    includeDependenciesRecursively: false,
                    minSize: 40 * 1024,
                    groups: [
                        {
                            // Shared interop helpers must not be emitted into a route entry:
                            // AntD would import that entry back and execute its bootstrap early.
                            name: "vendor-babel-runtime",
                            minSize: 0,
                            test: /node_modules[\\/]@babel[\\/]runtime[\\/]/,
                            priority: 40,
                        },
                        {
                            name: "vendor-react",
                            test: /node_modules[\\/](?:react(?:-dom|-router|-router-dom)?|scheduler|zustand|use-sync-external-store|@tanstack[\\/](?:query-core|react-query))[\\/]/,
                            priority: 30,
                        },
                        {
                            name: "vendor-icons",
                            test: /node_modules[\\/](?:lucide-react|@ant-design[\\/]icons)[\\/]/,
                            priority: 20,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 48 * 1024,
                        },
                        {
                            name: "vendor-antd",
                            test: /node_modules[\\/](?:antd|@ant-design|@rc-component|rc-[^\\/]+|dayjs)[\\/]/,
                            priority: 10,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 80 * 1024,
                        },
                        { name: dramaStartupChunk, minShareCount: 2, minSize: 0 },
                    ],
                },
            },
        },
    },
});
