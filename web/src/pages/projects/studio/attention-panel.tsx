import { useCallback, useState, useSyncExternalStore, type ReactNode } from "react";
import { useQueryClient, type QueryFilters } from "@tanstack/react-query";
import { Button } from "antd";
import { Inbox } from "lucide-react";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { AntTooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { dramaKeys, useDramaQueryScope } from "@/lib/drama/drama-query-keys";
import type { DramaSummary } from "@/services/api/drama";
import { DramaFeedbackIssues, useDramaFeedbackCount } from "./feedback-center";
import "./attention-panel.css";

const contentReads = new Set(["summary", "episode", "chapters", "chapter", "cast"]);

/** Observe the existing readers. Only the visible project's interrupted reads need attention. */
function useInterruptedReads(projectId: string) {
    useDramaQueryScope();
    const client = useQueryClient();
    const cache = client.getQueryCache();
    const projectKey = dramaKeys.resource(projectId);
    const interrupted: QueryFilters = {
        queryKey: projectKey,
        type: "active",
        predicate: ({ queryKey, state }) => {
            const section = queryKey[projectKey.length];
            const refreshingAfterError = state.status === "pending" && state.errorUpdatedAt > 0;
            if (state.status !== "error" && state.fetchStatus !== "paused" && !refreshingAfterError) return false;
            // First-load errors belong to their empty content area. Live progress has no reserved area.
            return section === "live-content" || (state.data !== undefined && contentReads.has(String(section)));
        },
    };
    const subscribe = useCallback(
        (notify: () => void) =>
            cache.subscribe(({ query }) => {
                if (query.queryKey[0] === "drama" && query.queryKey[3] === projectId) notify();
            }),
        [cache, projectId],
    );
    const failed = useSyncExternalStore(subscribe, () => cache.findAll(interrupted).length > 0);
    const [reloading, setReloading] = useState(false);
    const reload = async () => {
        setReloading(true);
        try {
            await client.refetchQueries(interrupted, { cancelRefetch: false });
        } finally {
            setReloading(false);
        }
    };
    return { failed, reload, reloading };
}

export function DramaAttention({ summary, open, onOpenChange, children, className = "btn icon-btn" }: { summary: DramaSummary; open: boolean; onOpenChange: (open: boolean) => void; children: ReactNode; className?: string }) {
    const feedbackCount = useDramaFeedbackCount();
    const { failed, reload, reloading } = useInterruptedReads(summary.project.id);
    const count = summary.inboxCount + feedbackCount + (failed ? 1 : 0);
    const title = failed ? "需处理 · 作品更新中断" : "需处理";
    return (
        <>
            <AntTooltip title={title} placement="bottom">
                <button type="button" className={`${className} drama-attention-trigger`} aria-label={`${title}${count ? `，${count} 项` : ""}`} aria-expanded={open} onClick={() => onOpenChange(!open)}>
                    <Inbox size={17} />
                    <span className="sr-only" role="status">
                        {failed ? "作品更新中断，可在需处理中重新读取" : ""}
                    </span>
                    {count > 0 && <b aria-hidden="true">{count > 99 ? "99+" : count}</b>}
                </button>
            </AntTooltip>
            <AppDrawer open={open} onClose={() => onOpenChange(false)} title="需处理" size="min(800px, 100vw)" flush>
                <div className="drama-root drama-attention-panel">
                    {failed && (
                        <section className="drama-task-feedback flex flex-wrap items-center justify-between gap-3" aria-label="作品更新中断">
                            <div>
                                <strong>作品更新中断</strong>
                                <p>当前显示上次读取的内容。</p>
                            </div>
                            <Button size="small" loading={reloading} onClick={() => void reload()}>
                                重新读取作品
                            </Button>
                        </section>
                    )}
                    <DramaFeedbackIssues />
                    {(!count || summary.inboxCount > 0 || !!summary.inbox?.length) && children}
                </div>
            </AppDrawer>
        </>
    );
}
