import type { DramaEpisodeRow } from "@/services/api/drama";

type ProductionStep = { label: string; target?: "assets" | "storyboards" | "episodes"; edit?: "assets" | "prompt" | "table" | "console"; pending?: boolean; panel?: "inbox" | "jobs" };

// 仅映射展示文案。就绪、失败和执行中由服务端的集级动作决定。
export function dramaProductionStep(episode?: DramaEpisodeRow, generationAvailable = true): ProductionStep {
    switch (episode?.nextAction?.action) {
        case "prepare_assets":
            if (!generationAvailable) return { label: "管理本集资产", edit: "assets" };
            return { label: "补齐本集资产", target: "assets" };
        case "storyboards":
            if (!generationAvailable) return episode.stats.segments ? { label: "编辑本集提示词", edit: "prompt" } : { label: "编辑本集分镜", edit: "table" };
            if (episode.stats.segments) return { label: "补齐本集提示词", target: "storyboards" };
            return { label: "生成分镜与提示词", target: "storyboards" };
        case "release_media":
            if (!generationAvailable) return { label: "查看本集片段", edit: "console" };
            return { label: "生成本集视频", target: "episodes" };
        case "edit_final":
        case "complete":
            return { label: "整理与导出" };
        case "blocked":
        case "retry_failed":
        case "review":
            return { label: "查看待处理问题", panel: "inbox" };
        case "start":
            return { label: "先完成作品准备", pending: true };
        case "wait":
            return { label: "查看执行队列", panel: "jobs" };
        default:
            return { label: "制作中", pending: true };
    }
}
