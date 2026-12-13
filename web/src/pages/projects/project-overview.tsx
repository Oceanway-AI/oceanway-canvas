import { BookOpen, ImagePlus, Settings2 } from "lucide-react";
import type { DramaEpisodeRow, DramaInboxItem, DramaSummary } from "@/services/api/drama";
import { formatCredits } from "./drama-shared";
import { useDramaRunBudget } from "./studio/run-budget";
import { EpisodeOverview } from "./original/episode-overview";

type OverviewTab = "script" | "board" | "final";
type OverviewStage = "overview" | "script" | "assets" | "studio" | "final";
type Props = {
    summary: DramaSummary;
    mode?: "overview" | "episodes";
    onOpenEpisode: (id: string, tab?: OverviewTab) => void;
    onOpenStage: (stage: OverviewStage) => void;
    onAuditAssets: () => void;
    onOpenEpisodeAssets?: (id: string) => void;
    onPrepareAssets?: (id?: string) => void;
    onSettings: () => void;
    onAskAgent: (text: string) => void;
    onOpenInbox: (item?: DramaInboxItem) => void;
    onRepairPrompt: (item: DramaInboxItem) => void;
    repairingPromptId?: string;
    view?: "cards" | "matrix";
    onViewChange?: (view: "cards" | "matrix") => void;
    onAddEpisode?: () => void;
    onRenameEpisode?: (episode: DramaEpisodeRow) => void;
    onDeleteEpisode?: (episode: DramaEpisodeRow) => void;
};

// OAC supplies the summary and commands; the original Drama outline and episode
// presentations own the page. There is no second production state machine here.
export function ProjectOverview({ summary, mode = "overview", onOpenEpisode, onOpenStage, onAuditAssets, onOpenEpisodeAssets, onPrepareAssets, onSettings, onOpenInbox, onAddEpisode, onRenameEpisode, onDeleteEpisode }: Props) {
    const { production } = summary;
    const balance = useDramaRunBudget(summary.project.id, mode === "overview" ? production.runBudgetMaxPoints : undefined);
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
                            <strong>{missing ? missing + " 集待生产资产" : "分集资产已就绪"}</strong>
                        </div>
                        <div>
                            <span>整剧预算</span>
                            <strong>{production.runBudgetMaxPoints || "未绑定"} 积分</strong>
                            <small>{balance || "已用 " + formatCredits(production.spentMicrocredits) + " 积分"}</small>
                        </div>
                    </div>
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
                        {summary.inboxCount > 0 && (
                            <button type="button" className="btn" onClick={() => onOpenInbox()}>
                                待处理 {summary.inboxCount} 项
                            </button>
                        )}
                        <button type="button" className="btn icon-btn" aria-label="制作设置" onClick={onSettings}>
                            <Settings2 size={16} />
                        </button>
                    </div>
                </section>
            )}
            <EpisodeOverview summary={summary} onEnter={onOpenEpisode} onAssets={(id) => (onOpenEpisodeAssets ? onOpenEpisodeAssets(id) : onAuditAssets())} onAdd={onAddEpisode} onRename={onRenameEpisode} onDelete={onDeleteEpisode} />
        </main>
    );
}
