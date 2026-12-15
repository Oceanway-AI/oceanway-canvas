import { createContext, useContext, useMemo, type ReactNode } from "react";
import { App, Button } from "antd";
import type { MessageInstance, ArgsProps } from "antd/es/message/interface";
import { create } from "zustand";
import { useUserStore } from "@/stores/use-user-store";

type Entry = { key: string | number; content: ReactNode };
const EMPTY: Entry[] = [];
const useFeedback = create<{ scopes: Record<string, Entry[]>; record: (scope: string, entry: Entry) => void; clear: (scope: string, key: Entry["key"]) => void }>((set) => ({
    scopes: {},
    record: (scope, entry) => set(({ scopes }) => ({ scopes: { ...scopes, [scope]: [entry, ...(scopes[scope] || []).filter((item) => item.key !== entry.key)].slice(0, 20) } })),
    clear: (scope, key) =>
        set((state) => {
            const entries = state.scopes[scope];
            if (!entries?.some((item) => item.key === key)) return state;
            return { scopes: { ...state.scopes, [scope]: entries.filter((item) => item.key !== key) } };
        }),
}));
const FeedbackContext = createContext<{ scope: string; message: MessageInstance } | null>(null);

/** Instant feedback stays visible; unresolved client errors share the top attention panel. */
export function DramaFeedbackProvider({ children, scope = "" }: { children: ReactNode; scope?: string }) {
    const app = App.useApp();
    const identity = useUserStore((state) => `${state.user?.id || "guest"}:${state.workspaceContext?.workspaceId || ""}`);
    const scoped = `${identity}:${scope}`;
    const message = useMemo(() => {
        const open: MessageInstance["open"] = (config) => {
            // 只有能按对象和操作追踪恢复的提示才计入需处理。普通校验与服务端业务问题不再重复留存。
            if (config.key != null) {
                if (config.type === "error" || config.type === "warning") useFeedback.getState().record(scoped, { key: config.key, content: config.content });
                if (config.type === "success") useFeedback.getState().clear(scoped, config.key);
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
            <strong>操作提示</strong>
            {entries.map((entry) => (
                <div key={entry.key} role="status" className="drama-task-feedback-item flex items-center justify-between gap-3">
                    {entry.content}
                    <Button size="small" type="text" onClick={() => useFeedback.getState().clear(feedback.scope, entry.key)}>
                        清除提示
                    </Button>
                </div>
            ))}
        </section>
    );
}
