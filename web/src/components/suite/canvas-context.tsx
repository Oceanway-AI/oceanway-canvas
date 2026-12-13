import { DramaRouteSkeleton } from "@/components/drama/drama-loading";
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { useParams, useSearchParams } from "react-router";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { WorkspacePage } from "@/components/layout/workspace-page";
import { getSuiteCanvas, type SuiteSnapshot } from "@/services/api/suite";
import { useUserStore } from "@/stores/use-user-store";
import { SuiteCanvasCandidates } from "./canvas-candidates";
import { bindSuiteSourceContext, suiteSourceContext } from "@/services/suite-source-context";
import { flushSuiteCanvas } from "@/services/suite-canvas-bridge";
import { suiteSourceReturnURL } from "@/lib/suite-canvas-host";
import { appProduct } from "@/lib/app-product";

export const SuiteCanvasSourceContext = createContext<SuiteSnapshot | undefined>(undefined);
export const useSuiteCanvasSource = () => useContext(SuiteCanvasSourceContext);
const SuiteCanvasPanelContext = createContext<(() => void) | undefined>(undefined);
export const useSuiteCanvasPanel = () => useContext(SuiteCanvasPanelContext);
export function SuiteCanvasGuard({ children }: { children: ReactNode }) {
    const enabled = useUserStore((state) => Boolean(state.user));
    return enabled ? <CheckedSuiteCanvas>{children}</CheckedSuiteCanvas> : children;
}
function CheckedSuiteCanvas({ children }: { children: ReactNode }) {
    const { id = "" } = useParams();
    const [params] = useSearchParams();
    const scope = useUserStore((state) => `${state.user?.id || ""}:${state.workspaceContext?.workspaceId || ""}`);
    const [open, setOpen] = useState(false);
    const [saveError, setSaveError] = useState("");
    // Retain source metadata across view switches. Every mount still revalidates it,
    // while the editor independently authorizes its document read before rendering.
    const context = useQuery({ queryKey: ["suite-canvas", scope, id], queryFn: ({ signal }) => getSuiteCanvas(id, signal), retry: false, staleTime: 0, gcTime: 5 * 60_000 });
    if (context.isPending && appProduct === "drama") return <DramaRouteSkeleton />;
    if (context.isPending)
        return (
            <WorkspacePage>
                <p role="status">正在核对画布访问权限…</p>
            </WorkspacePage>
        );
    if (context.error)
        return (
            <WorkspacePage>
                <p role="alert" className="text-destructive">
                    {context.error.message}
                </p>
                <Button onClick={() => void context.refetch()}>重新核验</Button>
            </WorkspacePage>
        );
    const source = context.data.bound ? context.data.snapshot : undefined;
    const nativeDrama = appProduct === "drama" && source?.ref.ownerProduct === "drama";
    const returnToSource = async () => {
        if (!source) return;
        setSaveError("");
        try {
            await flushSuiteCanvas(id);
            const latest = new URLSearchParams(params);
            if (source.ref.ownerProduct === "drama") {
                const focus = suiteSourceContext(source.ref.projectId)?.focus;
                if (focus) latest.set("dramaFocus", focus);
            }
            const url = source.ref.ownerProduct === "drama" ? suiteSourceReturnURL(source, latest) : source.sourceUrl;
            window.location.assign(url);
        } catch (e) {
            setSaveError(e instanceof Error ? e.message : "画布保存失败");
        }
    };
    return (
        <SuiteCanvasSourceContext.Provider value={source}>
            <SuiteCanvasPanelContext.Provider value={source ? () => setOpen(true) : undefined}>
                {source?.ref.ownerProduct === "drama" ? (
                    <SuiteSourceBoundary key={`${scope}:${id}`} canvasId={id} source={source}>
                        {children}
                    </SuiteSourceBoundary>
                ) : (
                    children
                )}
                {source ? (
                    <>
                        {!nativeDrama && (
                            <div data-canvas-no-zoom className="fixed bottom-4 right-4 z-20">
                                <Button onClick={() => setOpen(true)}>来源项目 · {source.ref.ownerProduct === "drama" ? "Drama" : "Commerce"}</Button>
                            </div>
                        )}
                        <AppDrawer title={source.title} open={open} onClose={() => setOpen(false)} size={540}>
                            <div className="mb-4 flex gap-2">
                                {!nativeDrama && <Button onClick={() => void returnToSource()}>返回来源项目</Button>}
                                <Button onClick={() => void context.refetch()}>刷新来源</Button>
                            </div>
                            {saveError ? (
                                <p role="alert" className="text-destructive">
                                    {saveError}
                                </p>
                            ) : null}
                            <p className="mb-4 text-sm text-muted-foreground">{nativeDrama ? "影视节点与制作页联动保存。此处用于比较候选并采用结果，通用节点与画布布局独立保留。" : "来源内容只读展示。画布中的手工节点与布局会独立保存。"}</p>
                            {open ? <SuiteCanvasCandidates key={`${scope}:${id}`} canvasId={id} scope={scope} source={source} /> : null}
                        </AppDrawer>
                    </>
                ) : null}
            </SuiteCanvasPanelContext.Provider>
        </SuiteCanvasSourceContext.Provider>
    );
}

function SuiteSourceBoundary({ canvasId, source, children }: { canvasId: string; source: SuiteSnapshot; children: ReactNode }) {
    const [ready, setReady] = useState(false);
    useEffect(() => {
        const unbind = bindSuiteSourceContext(canvasId, source);
        setReady(true);
        return unbind;
    }, [canvasId, source.ref.projectId]);
    return ready ? children : <p role="status">正在载入项目上下文…</p>;
}
