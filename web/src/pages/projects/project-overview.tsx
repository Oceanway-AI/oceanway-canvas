import { BookOpen, Clapperboard } from "lucide-react";
import { useState } from "react";
import { EpisodeJobs } from "./original/episode-jobs";
import { JobDetailModal } from "./studio/job-detail";
import { useOverviewJobs } from "./studio/use-job-pages";
import type { DramaJob, DramaEpisodeRow, DramaSummary } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { DramaRemainingCost } from "./studio/remaining-cost";
import { StudioGenesis } from "./studio/genesis";
import { formatCredits } from "./drama-shared";
import { useDramaRunBudget } from "./studio/run-budget";
import { EpisodeOverview } from "./original/episode-overview";

type OverviewTab = "script" | "board" | "final";
type OverviewStage = "overview" | "script" | "assets" | "studio" | "final";
type Props = {
    summary: DramaSummary;
    onLocateJob: (job: DramaJob) => void;
    mode?: "overview" | "episodes";
    onOpenEpisode: (id: string, tab?: OverviewTab) => void;
    onOpenStage: (stage: OverviewStage) => void;
    onAuditAssets: () => void;
    onOpenEpisodeAssets?: (id: string) => void;
    onAddEpisode?: () => void;
    onRenameEpisode?: (episode: DramaEpisodeRow) => void;
    onDeleteEpisode?: (episode: DramaEpisodeRow) => void;
};

// OAC supplies the summary and commands; the original Drama outline and episode
// presentations own the page. There is no second production state machine here.
export function ProjectOverview({ summary, onLocateJob, mode = "overview", onOpenEpisode, onOpenStage, onAuditAssets, onOpenEpisodeAssets, onAddEpisode, onRenameEpisode, onDeleteEpisode }: Props) {
    const { production } = summary;
    const feed = useOverviewJobs(summary);
    const [selected, setSelected] = useState<DramaJob>();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const balance = useDramaRunBudget(summary.project.id, mode === "overview" ? production.runBudgetMaxPoints : undefined, true);
    const hasEpisodes = summary.episodes.length > 0;
    const cap = production.runBudgetMaxPoints || (!platformIdentity && production.budgetMicrocredits ? formatCredits(production.budgetMicrocredits) : "");
    const held = production.heldMicrocredits || 0;
    const missing = summary.episodes.filter((item) => !item.assetReadiness?.ready).length;
    const shots = summary.episodes.reduce((sum, item) => sum + item.shotCount, 0);
    const prompts = summary.episodes.reduce((sum, item) => sum + item.stats.promptReady, 0);
    return (
        <main className="production-main production-step-3" aria-label={mode === "episodes" ? "制片台分集目录" : "项目总览"}>
            {mode === "overview" && (
                <section className="outline-document production-overview-document" aria-label="作品制作状态">
                    <div className="outline-specs">
                        <div>
                            <span>视觉风格 / 画幅</span>
                            <strong>
                                {production.settings.styleName || "未设置"} · {production.settings.aspectRatio}
                            </strong>
                        </div>
                        <div>
                            <span>剧本与分镜</span>
                            <strong>
                                {summary.episodes.length} 集 · {shots} 镜 · {prompts} 段提示词
                            </strong>
                        </div>
                        <div>
                            <span>资产准备</span>
                            <strong>{!hasEpisodes ? "尚无分集" : missing ? missing + " 集待准备" : "分集资产已就绪"}</strong>
                        </div>
                        <div>
                            <span>整剧预算</span>
                            <strong>{cap ? `${cap} 积分` : platformIdentity ? "未绑定整剧预算" : "不限预算"}</strong>
                            <small>{balance || (platformIdentity ? "当前作品无法发起生成，可继续手工编辑" : `已用 ${formatCredits(production.spentMicrocredits)}${held ? " · 冻结 " + formatCredits(held) : ""} 积分`)}</small>
                            <small>
                                {production.pauseReason === "run_budget_exhausted" && <span>当前整剧预算不足，已完成的内容保留。请核对剩余额度与本次所选范围。</span>}
                                <DramaRemainingCost projectId={summary.project.id} plan={production.remainingEstimate} />
                            </small>
                        </div>
                    </div>
                    <div className="production-overview-body">
                        <div className="production-story">
                            {(production.logline || summary.project.description) && (
                                <div className="outline-summary">
                                    <p>{production.logline || summary.project.description}</p>
                                </div>
                            )}
                            <div className="toolbar">
                                <button type="button" className="btn" onClick={() => onOpenStage("script")}>
                                    <BookOpen size={14} />
                                    查看剧本
                                </button>
                                <button type="button" className="btn" onClick={() => onOpenStage("studio")}>
                                    <Clapperboard size={14} />
                                    分集制作
                                </button>
                            </div>
                        </div>
                        <EpisodeJobs feed={feed} onJob={setSelected} />
                    </div>
                </section>
            )}
            {hasEpisodes ? (
                <EpisodeOverview
                    feed={feed}
                    onJob={setSelected}
                    compact={mode === "overview"}
                    summary={summary}
                    onEnter={onOpenEpisode}
                    onAssets={(id) => (onOpenEpisodeAssets ? onOpenEpisodeAssets(id) : onAuditAssets())}
                    onAdd={onAddEpisode}
                    onRename={onRenameEpisode}
                    onDelete={onDeleteEpisode}
                />
            ) : (
                <StudioGenesis summary={summary} onAdd={mode === "episodes" ? onAddEpisode : undefined} />
            )}
            {selected && <JobDetailModal projectId={summary.project.id} job={selected} onClose={() => setSelected(undefined)} onLocate={onLocateJob} />}
        </main>
    );
}
