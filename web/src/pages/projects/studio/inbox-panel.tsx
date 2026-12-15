import { useMemo, useState } from "react";
import { Button } from "antd";
import { AlertCircle, ArrowRight, CheckCheck, Film, Image, Inbox, RotateCcw, ScrollText } from "lucide-react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import type { DramaInboxItem, DramaRetryScope, DramaSummary } from "@/services/api/drama";
import { CAST_KIND_LABEL } from "../drama-shared";
import { dramaFeedback } from "./command-feedback";

const ROW_TYPES = {
    execution_issue: { label: "执行限制", icon: AlertCircle, action: "查看总览", order: 0 },
    images: { label: "图片失败", icon: Image, action: "查看资产", order: 1 },
    videos: { label: "视频失败", icon: Film, action: "查看片段", order: 2 },
    prompt: { label: "提示词失败", icon: ScrollText, action: "查看提示词", order: 3 },
    episode_error: { label: "剧集异常", icon: ScrollText, action: "查看剧集", order: 4 },
    review: { label: "提示词需更新", icon: CheckCheck, action: "查看提示词", order: 5 },
};

function rowType(item: DramaInboxItem): keyof typeof ROW_TYPES {
    if (item.kind === "cast_failed") return "images";
    if (item.kind === "segment_failed") return item.media === "prompt" ? "prompt" : "videos";
    return item.kind;
}

type InboxFilter = "all" | "images" | "videos" | "prompt" | "review";
const FILTERS: { value: InboxFilter; label: string }[] = [
    { value: "all", label: "全部事项" },
    { value: "images", label: "图片" },
    { value: "videos", label: "分镜视频" },
    { value: "prompt", label: "提示词失败" },
    { value: "review", label: "提示词需更新" },
];

export function InboxPanel({
    items,
    total,
    failureCount,
    retryCounts,
    retrying,
    releasing,
    onRetry,
    onOpen,
}: {
    items: DramaInboxItem[];
    total: number;
    failureCount: number;
    retryCounts: DramaSummary["inboxRetryCounts"];
    retrying?: DramaRetryScope;
    releasing: boolean;
    onRetry: (scope: DramaRetryScope) => void;
    onOpen: (item: DramaInboxItem) => void;
}) {
    const [filter, setFilter] = useState<InboxFilter>("all");
    const rows = useMemo(() => items.map((item) => ({ item, type: rowType(item) })).sort((first, second) => ROW_TYPES[first.type].order - ROW_TYPES[second.type].order), [items]);
    const visible = filter === "all" ? rows : rows.filter((row) => row.type === filter);
    // 服务端按全剧的单一类型重试。对象不全或需要恢复既有结果时只引导到对应对象。
    const scope = filter === "images" || filter === "videos" ? filter : undefined;
    const batchAvailable = scope && total === items.length && visible.length > 0 && visible.length === retryCounts[scope] && !visible.some(({ item }) => item.canReprocess);
    return (
        <div className="drama-view drama-inbox">
            <section className="drama-view-main" aria-labelledby="drama-inbox-title">
                <header className="drama-view-head">
                    <div className="drama-inbox-bar">
                        <div className="drama-inbox-heading">
                            <h2 id="drama-inbox-title" className="drama-view-title">
                                需处理的内容
                            </h2>
                            <span>全剧共 {total} 项</span>
                            {failureCount > 0 && <span className="drama-inbox-failures">当前失败 {failureCount} 项</span>}
                        </div>
                    </div>
                </header>
                <div className="drama-view-scroll thin-scrollbar">
                    {total > 0 ? (
                        <div className="drama-inbox-content">
                            <div className="drama-inbox-bar">
                                <div className="thin-scrollbar max-w-full overflow-x-auto">
                                    <SegmentedControl size="sm" ariaLabel="筛选待处理事项" options={FILTERS} value={filter} onChange={setFilter} />
                                </div>
                                {scope && batchAvailable && (
                                    <Button size="small" icon={<RotateCcw className="size-3.5" />} disabled={Boolean(retrying) || releasing} loading={retrying === scope} onClick={() => onRetry(scope)}>
                                        重试全剧失败{scope === "images" ? "图片" : "视频"}（{visible.length} 项）
                                    </Button>
                                )}
                            </div>
                            {batchAvailable && <p className="drama-inbox-note">仅重试列表中的失败项，重新生成可能产生费用。</p>}
                            {visible.length > 0 && (
                                <table className="drama-inbox-table" aria-label="待处理事项">
                                    <thead>
                                        <tr>
                                            <th scope="col">类型</th>
                                            <th scope="col">处理对象</th>
                                            <th scope="col">原因与说明</th>
                                            <th scope="col">操作</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {visible.map(({ item, type }) => {
                                            const { label, icon: Icon } = ROW_TYPES[type];
                                            const budgetIssue = type === "execution_issue" && item.detail === "run_budget_exhausted";
                                            const action = budgetIssue ? "查看预算" : ROW_TYPES[type].action;
                                            return (
                                                <tr key={item.id}>
                                                    <td>
                                                        <span className={`drama-inbox-type is-${item.severity}`}>
                                                            <Icon size={15} />
                                                            {item.canReprocess ? "视频后处理失败" : label}
                                                        </span>
                                                    </td>
                                                    <th scope="row">
                                                        {item.title}
                                                        {item.castKind && <small>{CAST_KIND_LABEL[item.castKind]}</small>}
                                                    </th>
                                                    <td className="drama-inbox-detail">
                                                        {budgetIssue ? "整剧预算不足，原预算上限已保留，可在总览查看余额。" : item.detail ? dramaFeedback(new Error(item.detail), "执行未完成，请打开对象查看原因") : "—"}
                                                        {item.canReprocess && <p>视频已生成，可在片段中重新处理已有视频，无需重新生成。</p>}
                                                    </td>
                                                    <td>
                                                        <Button type="text" size="small" aria-label={`${action}：${item.title}`} onClick={() => onOpen(item)}>
                                                            {action}
                                                            <ArrowRight size={14} />
                                                        </Button>
                                                    </td>
                                                </tr>
                                            );
                                        })}
                                    </tbody>
                                </table>
                            )}
                            {total > items.length ? (
                                <p className="drama-inbox-note">
                                    全剧已列出 {items.length} / {total} 项。本次筛选匹配 {visible.length} 项。
                                </p>
                            ) : visible.length === 0 ? (
                                <p className="drama-inbox-note">当前没有这类待处理事项。</p>
                            ) : null}
                        </div>
                    ) : (
                        <div className="drama-empty is-tall">
                            <Inbox className="size-8" />
                            <strong>一切顺利</strong>
                            <span>当前没有待处理事项。</span>
                        </div>
                    )}
                </div>
            </section>
        </div>
    );
}
