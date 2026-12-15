import { lazy, Suspense, useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { useLocation } from "react-router";
import { ConfigProvider } from "antd";

import { AppWorkspaceShell } from "@/components/layout/app-top-nav";
import { useAgentPanelDock } from "@/components/canvas/use-agent-panel-dock";
import { cn } from "@/lib/utils";
import { isSpatialWorkbenchPath } from "@/lib/workspace-routes";
import { getWorkspaceAntThemeConfig } from "@/lib/app-theme";
import { preloadWorkspaceNavigationPages } from "@/lib/workspace-route-modules";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { isFocusedDramaPath } from "@/lib/drama/workspace-route";
import { isDramaProductPath, isDramaProjectLibraryPath, isDramaWorkspacePath } from "@/lib/drama/product-navigation";
import { appProduct } from "@/lib/app-product";
import { useSuiteCanvasHostStore } from "@/stores/use-suite-canvas-host-store";
import { useWorkspaceThemeScope } from "@/stores/use-workspace-theme-scope";
import "@/styles/workspace-product.css";
import "@/styles/workspace-menus.css";

const workspaceTheme = getWorkspaceAntThemeConfig();
// ConfigProvider 在 theme 从 undefined 切到对象时会更换 Provider 层级并重挂子树。
// 保持同一层级，让路由切换只改变主题，保留唯一 Agent 的草稿和事件订阅。
const inheritedTheme = {};
const DramaLayout = lazy(() => import("./drama-layout"));
// 平台唯一的 Agent 面板按需加载，不拖慢首屏；画布编辑器只发布画布上下文，不再自己渲染面板。
const GlobalAgentPanel = lazy(() => import("@/components/canvas/canvas-cloud-agent-panel").then((module) => ({ default: module.CanvasCloudAgentPanel })));

export default function UserLayout({ children }: { children: ReactNode }) {
    const { pathname, search } = useLocation();
    const adminWorkspace = pathname === "/admin" || pathname.startsWith("/admin/");
    const spatialWorkbench = isSpatialWorkbenchPath(pathname);
    const canvasEditor = /^\/canvas\/[^/]+(?:\/|$)/.test(pathname);
    const embeddedCanvas = canvasEditor && new URLSearchParams(search).get("suiteEmbed") === "drama" && window.parent !== window;
    const hostedCanvasId = useSuiteCanvasHostStore((state) => state.canvasId);
    const hostedCanvas = canvasEditor && pathname === `/canvas/${encodeURIComponent(hostedCanvasId)}`;
    const focusedDrama = isFocusedDramaPath(pathname);
    const dramaWorkspace = isDramaWorkspacePath(pathname, appProduct);
    const dramaProduction = appProduct === "drama" && (focusedDrama || canvasEditor);
    const dramaLibrary = isDramaProjectLibraryPath(pathname, appProduct);
    useWorkspaceThemeScope(dramaProduction || dramaLibrary ? "dark" : undefined);
    const dramaProduct = (appProduct === "drama" && isDramaProductPath(pathname)) || dramaWorkspace;
    const dramaLanding = dramaProduct && !dramaWorkspace;
    const productWorkspace = !adminWorkspace && !canvasEditor && !dramaLanding;
    const userId = useUserStore((state) => state.user?.id);
    // Agent 停靠在画布右侧时，工作区让出同样的宽度，画布、顶栏和角落控件都不被遮挡。
    const agentDock = useAgentPanelDock();
    const agentDocked = Boolean(userId) && canvasEditor && agentDock.active;
    const creationWorkspace = pathname === "/" || pathname === "/create";
    const wasCanvasEditorRef = useRef(canvasEditor);
    // 从画布编辑器回到创作首页时收起 Agent：画布里停靠在右侧的面板到首页会变成浮窗，挡住首页。
    // 只收起面板，对话和运行照常继续；在绘制前收起，首页不会先闪出浮窗。
    useLayoutEffect(() => {
        const leftCanvasEditor = wasCanvasEditorRef.current && !canvasEditor;
        wasCanvasEditorRef.current = canvasEditor;
        if (leftCanvasEditor && creationWorkspace) useGlobalAgentStore.getState().closeAgent();
    }, [canvasEditor, creationWorkspace]);
    // 登录后空闲预取侧栏页面代码，首次切换页面不再闪出加载提示。
    useEffect(() => {
        if (userId && appProduct !== "drama") preloadWorkspaceNavigationPages();
    }, [userId]);

    useLayoutEffect(() => {
        // Ant Design 浮层挂载在 body，必须用路由级标记隔离用户工作台与画布编辑器、运营后台。
        document.body.classList.toggle("app-user-overlays", !adminWorkspace && !dramaLanding);
        document.body.classList.toggle("app-spatial-overlays", spatialWorkbench);
        document.body.classList.toggle("app-product-overlays", productWorkspace);
        return () => {
            document.body.classList.remove("app-user-overlays");
            document.body.classList.remove("app-spatial-overlays");
            document.body.classList.remove("app-product-overlays");
        };
    }, [adminWorkspace, spatialWorkbench, productWorkspace, dramaLanding]);

    // 所有登录页面共用同一个面板实例：跨路由不卸载，对话、运行和事件流都不中断。
    const globalAgent = userId ? (
        <div hidden={dramaLanding || hostedCanvas} inert={dramaLanding || hostedCanvas}>
            <Suspense fallback={null}>
                <GlobalAgentPanel key={userId} />
            </Suspense>
        </div>
    ) : null;

    return (
        <ConfigProvider
            theme={productWorkspace ? workspaceTheme : inheritedTheme}
            select={productWorkspace ? { classNames: { popup: { root: "workspace-quiet-popup" } } } : undefined}
            dropdown={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
            popover={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
        >
            {adminWorkspace ? (
                children
            ) : dramaProduct ? (
                <DramaLayout workspace={dramaWorkspace} production={dramaProduction}>
                    {dramaWorkspace ? (
                        <div
                            className={cn("app-user-workspace h-full min-h-0 overflow-hidden text-foreground", spatialWorkbench && "app-spatial-workspace", productWorkspace && "app-product-workspace", dramaLibrary && "drama-project-library")}
                            style={agentDocked ? { paddingRight: agentDock.width } : undefined}
                            data-agent-docked={agentDocked || undefined}
                        >
                            {children}
                        </div>
                    ) : (
                        children
                    )}
                </DramaLayout>
            ) : (
                <div
                    className={cn("app-user-workspace h-dvh overflow-hidden text-foreground", spatialWorkbench && "app-spatial-workspace", productWorkspace && "app-product-workspace")}
                    style={agentDocked ? { paddingRight: agentDock.width } : undefined}
                    data-agent-docked={agentDocked || undefined}
                >
                    {focusedDrama || embeddedCanvas ? children : <AppWorkspaceShell>{children}</AppWorkspaceShell>}
                </div>
            )}
            {globalAgent}
        </ConfigProvider>
    );
}
