import { createContext, useContext, useMemo, type ReactNode } from "react";
import { App, Button } from "antd";
import type { MessageInstance, ArgsProps } from "antd/es/message/interface";
import { create } from "zustand";
import { useUserStore } from "@/stores/use-user-store";

type Entry = { key: string | number; content: ReactNode; type: ArgsProps["type"] };
const EMPTY: Entry[] = [];
const useFeedback = create<{ scopes: Record<string, Entry[]>; record: (scope: string, entry: Entry) => void; clear: (scope: string) => void }>((set) => ({
    scopes: {},
    record: (scope, entry) => set(({ scopes }) => ({ scopes: { ...scopes, [scope]: [entry, ...(scopes[scope] || []).filter((item) => item.key !== entry.key)].slice(0, 20) } })),
    clear: (scope) => set(({ scopes }) => ({ scopes: { ...scopes, [scope]: [] } })),
}));
const FeedbackContext = createContext<{ scope: string; message: MessageInstance } | null>(null);

/** Instant feedback stays visible; unresolved client errors share the top attention panel. */
export function DramaFeedbackProvider({ children, scope = "" }: { children: ReactNode; scope?: string }) {
    const app = App.useApp();
    const identity = useUserStore((state) => `${state.user?.id || "guest"}:${state.workspaceContext?.workspaceId || ""}`);
    const scoped = `${identity}:${scope}`;
    const message = useMemo(() => {
        const open: MessageInstance["open"] = (config) => {
            if (config.type === "error" || config.type === "warning") {
                useFeedback.getState().record(scoped, { key: config.key ?? (typeof config.content === "string" ? config.content : Date.now()), content: config.content, type: config.type });
            }
            return app.message.open(config);
        };
        const typed =
            (type: ArgsProps["type"]): MessageInstance["info"] =>
            (content, duration, onClose) => {
                const config = content && typeof content === "object" && "content" in content ? (content as ArgsProps) : { content: content as ReactNode };
                return open({ ...config, type, duration: typeof duration === "number" ? duration : config.duration, onClose: config.onClose || (typeof duration === "function" ? duration : onClose) });
            };
        return { ...app.message, open, success: typed("success"), error: typed("error"), warning: typed("warning"), info: typed("info"), loading: typed("loading") } satisfies MessageInstance;
    }, [app.message, scoped]);
    return <FeedbackContext value={{ scope: scoped, message }}>{children}</FeedbackContext>;
}

export function useDramaApp() {
    const app = App.useApp();
    const feedback = useContext(FeedbackContext);
    return feedback ? { ...app, message: feedback.message } : app;
}

export function useDramaFeedbackCount() {
    const feedback = useContext(FeedbackContext);
    return useFeedback((state) => (feedback ? state.scopes[feedback.scope]?.length || 0 : 0));
}

export function DramaFeedbackIssues() {
    const feedback = useContext(FeedbackContext);
    const entries = useFeedback((state) => (feedback ? state.scopes[feedback.scope] || EMPTY : EMPTY));
    if (!feedback || !entries.length) return null;
    return (
        <section className="drama-task-feedback" aria-label="操作提示">
            <div className="flex items-center justify-between gap-3">
                <strong>操作提示</strong>
                <Button size="small" type="text" onClick={() => useFeedback.getState().clear(feedback.scope)}>
                    清除提示
                </Button>
            </div>
            <p>以下操作需要检查；制作任务的执行状态见底部队列。</p>
            {entries.map((entry) => (
                <div key={entry.key} role="status" className="drama-task-feedback-item">
                    {entry.content}
                </div>
            ))}
        </section>
    );
}
