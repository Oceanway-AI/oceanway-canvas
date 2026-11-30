import { useState, useLayoutEffect } from "react";
import { createRoot } from "react-dom/client";
import { createBrowserRouter, RouterProvider, Navigate, Outlet } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ConfigProvider } from "antd";
import zhCN from "antd/locale/zh_CN";
import { I18nextProvider } from "react-i18next";
import { Moon, Sun } from "lucide-react";
import { i18n } from "@/i18n";
import { AppFeedbackProvider } from "@/components/layout/app-feedback";
import { getOceanwayAntThemeConfig } from "@/lib/oceanway-theme";
import { setActiveUserScope } from "@/lib/user-scope";
import { useConfigStore } from "@/stores/use-config-store";
import { useModelCatalogStore } from "@/stores/use-model-catalog-store";
import DramaList from "@/pages/projects/index";
import DramaCreate from "@/pages/projects/create";
import DramaStudio from "@/pages/projects/detail";
import "antd/dist/reset.css";
import "@/styles/globals.css";
import "@/styles/shared/model-picker.css";
import "@/styles/shared/overlays.css";
import "@/styles/shared/scrollbars.css";
import "@/styles/oceanway-palette.css";
import "@/styles/oceanway.css";
import "./preview.css";

setActiveUserScope("drama-ui-preview");
useConfigStore.getState().mergeSystemChannels([
    {
        id: "preview",
        name: "演示模型",
        baseUrl: "",
        apiKey: "",
        apiFormat: "openai",
        scope: "system",
        enabled: true,
        models: ["preview-text", "preview-image", "preview-video"],
        modelDetails: ["text", "image", "video"].map((kind) => ({
            model: `preview-${kind}`,
            displayName: `${{ text: "剧本", image: "形象", video: "视频" }[kind]}模型`,
            channelLabel: `${{ text: "剧本", image: "形象", video: "视频" }[kind]}模型`,
            capability: kind as "text" | "image" | "video",
            available: true,
            ...(kind === "video"
                ? {
                      capabilityConfig: {
                          version: 1,
                          video: {
                              references: { promptMaxChars: 12000, minImages: 0, maxImages: 8, maxImageBytes: 20_000_000, maxVideos: 0, maxVideoBytes: 0, maxVideoDurationSeconds: 0, maxAudios: 0, maxAudioBytes: 0, maxAudioDurationSeconds: 0 },
                              duration: { selection: "range" as const, min: 4, max: 15, step: 1, default: 15 },
                              ratios: ["16:9", "9:16"],
                              defaultRatio: "16:9",
                              resolutions: ["720p"],
                              defaultResolution: "720p",
                              generateAudio: { supported: true, default: true },
                              watermark: { supported: false, default: false },
                              operations: ["reference_to_video", "image_to_video", "text_to_video"],
                              defaultOperation: "reference_to_video",
                          },
                      },
                  }
                : {}),
        })),
    },
]);
useModelCatalogStore.setState({ status: "ready", error: null });
const query = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
function PreviewShell() {
    const [dark, setDark] = useState(true);
    useLayoutEffect(() => {
        document.documentElement.classList.toggle("dark", dark);
        document.documentElement.setAttribute("data-oceanway", "");
        document.documentElement.style.colorScheme = dark ? "dark" : "light";
    }, [dark]);
    return (
        <I18nextProvider i18n={i18n}>
            <ConfigProvider locale={zhCN} theme={getOceanwayAntThemeConfig(dark, "classic")} button={{ autoInsertSpace: false }}>
                <AppFeedbackProvider>
                    <QueryClientProvider client={query}>
                        <div className="preview-shell">
                            <button className="preview-theme-toggle" onClick={() => setDark(!dark)} aria-label={dark ? "切换浅色" : "切换深色"} title={dark ? "切换浅色" : "切换深色"}>
                                {dark ? <Sun size={16} /> : <Moon size={16} />}
                            </button>
                            <div className="preview-app">
                                <Outlet />
                            </div>
                        </div>
                    </QueryClientProvider>
                </AppFeedbackProvider>
            </ConfigProvider>
        </I18nextProvider>
    );
}
const router = createBrowserRouter([
    {
        element: <PreviewShell />,
        children: [
            { path: "/", element: <Navigate to="/projects/drama-preview" replace /> },
            { path: "/projects", element: <DramaList /> },
            { path: "/projects/new", element: <DramaCreate /> },
            { path: "/projects/:projectId", element: <DramaStudio /> },
            { path: "/projects/:projectId/e/:episodeId", element: <DramaStudio /> },
        ],
    },
]);
createRoot(document.getElementById("root")!).render(<RouterProvider router={router} />);
