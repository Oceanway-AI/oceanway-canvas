import { CheckCircle2, Circle, Loader2, CircleAlert } from "lucide-react";

import { dramaIsWorking } from "@/lib/drama/use-drama-cast";
import type { DramaSummary } from "@/services/api/drama";

import { formatCount } from "../drama-shared";

/** 全剧第一集出现前的状态：让用户知道流水线在做什么，而不是面对空白页。 */
export function StudioGenesis({ summary, onAdd }: { summary: DramaSummary; onAdd?: () => void }) {
    const { production } = summary;
    const bibleDone = production.status !== "draft" && production.stage !== "bible";
    const idle = !dramaIsWorking(summary);
    const steps = [
        { label: `读取原文 · ${formatCount(production.chapterCount ?? 0)} 章 ${formatCount(production.wordCount ?? 0)} 字`, done: true },
        { label: "整理角色、道具、场景与画面规则", done: bibleDone, active: !bibleDone },
        { label: "分集改编：每集开场钩子与结尾悬念", done: summary.episodes.length > 0, active: bibleDone && !summary.episodes.length },
        { label: "本集资产清单：准备完成后选择下一步", done: false, active: false },
    ];
    return (
        <div className="drama-genesis">
            <div className="drama-genesis-card">
                {idle ? <CircleAlert className="mx-auto mb-5 size-16 text-[var(--status-warning)]" /> : <div className="drama-genesis-orb" aria-hidden />}
                <h2>{idle ? (production.status === "draft" ? "草稿尚无分集" : summary.inboxFailureCount ? "准备过程需要处理" : "尚无分集") : "正在整理原文与分集资产清单"}</h2>
                <p>{idle ? (summary.inboxFailureCount ? "请在顶部“需处理”查看原因。" : production.nextAction?.reason || "可从分集制作中新增分集。") : "进度可在底部执行队列查看。"}</p>
                {idle && production.planDone && onAdd && (
                    <button type="button" className="btn" aria-label="新增分集" onClick={onAdd}>
                        新增分集
                    </button>
                )}
                <div className="drama-genesis-steps">
                    {steps.map((step) => (
                        <div key={step.label} className={`drama-genesis-step ${step.done ? "is-done" : step.active && !idle ? "is-active" : ""}`}>
                            {step.done ? <CheckCircle2 className="size-4 text-[var(--status-success)]" /> : step.active && !idle ? <Loader2 className="size-4 animate-spin text-[var(--workspace-accent)]" /> : <Circle className="size-4 opacity-35" />}
                            {step.label}
                        </div>
                    ))}
                </div>
            </div>
        </div>
    );
}
