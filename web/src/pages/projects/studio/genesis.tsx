import { Button } from "antd";
import { CheckCircle2, Circle, Clapperboard, Loader2, Plus, ScrollText } from "lucide-react";

import type { DramaSummary } from "@/services/api/drama";

import { formatCount } from "../drama-shared";

/** 全剧第一集出现前的状态：让用户知道流水线在做什么，而不是面对空白页。 */
export function StudioGenesis({ summary, starting, onStart, onSource, onAdd }: { summary: DramaSummary; starting: boolean; onStart: () => void; onSource: () => void; onAdd: () => void }) {
    const { production } = summary;
    const bibleDone = production.stage !== "bible";
    const paused = production.status !== "running";
    const steps = [
        { label: `读取小说 · ${formatCount(production.chapterCount)} 章 ${formatCount(production.wordCount)} 字`, done: true },
        { label: "整理角色、道具和场景", done: bibleDone, active: !bibleDone },
        { label: "分集改编：每集开场钩子与结尾悬念", done: summary.episodes.length > 0, active: bibleDone && !summary.episodes.length },
        { label: "各集剧本、分镜与视频提示词", done: false, active: false },
    ];
    return (
        <div className="drama-genesis">
            <div className="drama-genesis-card">
                <Clapperboard className="mx-auto mb-5 size-12 text-[var(--workspace-accent)]" aria-hidden />
                <h2>{paused ? "开始你的分集创作" : "正在准备分集"}</h2>
                <p>可以随时查看原著、编辑资产或添加剧集，已有内容会陆续出现在工作台。</p>
                <div className="flex flex-wrap justify-center gap-3">
                    {paused ? (
                        <Button type="primary" loading={starting} onClick={onStart}>
                            生成分集与分镜
                        </Button>
                    ) : null}
                    <Button icon={<ScrollText className="size-4" />} onClick={onSource}>
                        查看原著
                    </Button>
                    <Button icon={<Plus className="size-4" />} onClick={onAdd}>
                        添加剧集
                    </Button>
                </div>
                <div className="drama-genesis-steps">
                    {steps.map((step) => (
                        <div key={step.label} className={`drama-genesis-step ${step.done ? "is-done" : step.active && !paused ? "is-active" : ""}`}>
                            {step.done ? <CheckCircle2 className="size-4 text-[var(--status-success)]" /> : step.active && !paused ? <Loader2 className="size-4 animate-spin text-[var(--workspace-accent)]" /> : <Circle className="size-4 opacity-35" />}
                            {step.label}
                        </div>
                    ))}
                </div>
            </div>
        </div>
    );
}
