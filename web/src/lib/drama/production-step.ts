import type { DramaEpisodeRow, DramaSegment, DramaSummary, DramaActionPreviewInput } from "@/services/api/drama";

type ProductionStep = { label: string; target?: "assets" | "storyboards" | "episodes"; edit?: "assets" | "prompt" | "table" | "console"; pending?: boolean; panel?: "inbox" | "jobs" };

// 仅映射展示文案。就绪、失败和执行中由服务端的集级动作决定。
export function dramaProductionStep(episode?: DramaEpisodeRow, generationAvailable = true): ProductionStep {
    switch (episode?.nextAction?.action) {
        case "prepare_assets":
            if (!generationAvailable) return { label: "管理本集资产", edit: "assets" };
            if (episode.nextAction.reasonCode === "preparation") return { label: "继续整理本集清单", target: "assets" };
            return { label: episode.nextAction.prepareCount ? `补齐本集资产（${episode.nextAction.prepareCount}）` : "补齐本集资产", target: "assets" };
        case "storyboards":
            if (!generationAvailable) return episode.stats.segments ? { label: "编辑本集提示词", edit: "prompt" } : { label: "编辑本集分镜", edit: "table" };
            if (episode.stats.segments) return { label: "补齐本集提示词", target: "storyboards" };
            return { label: "生成分镜与提示词", target: "storyboards" };
        case "release_media":
            if (!generationAvailable) return { label: "查看本集片段", edit: "console" };
            return { label: "生成本集视频", target: "episodes" };
        case "edit_final":
        case "complete":
            return { label: episode.finalResourceId && !episode.finalStale ? "查看成片" : "剪辑与导出" };
        case "blocked":
            if (episode.nextAction.reasonCode === "asset_edit_required") return { label: "查看必备素材", edit: "assets" };
            return { label: "查看待处理问题", panel: "inbox" };
        case "retry_failed":
        case "review":
            if (episode.nextAction.nextSegmentId) return { label: episode.nextAction.nextSegmentIndex != null ? `查看第 ${episode.nextAction.nextSegmentIndex + 1} 段` : "查看问题片段", edit: "console" };
            return { label: "查看待处理问题", panel: "inbox" };
        case "start":
            return { label: "先完成作品准备", pending: true };
        case "wait":
            return { label: "查看执行队列", panel: "jobs" };
        default:
            return { label: "制作中", pending: true };
    }
}

// 操作以点击时的集范围为准。回读只更新版本，不自动选择刚追加的集。
export function productionSelection(current: DramaSummary, ids: string[]) {
    const include = new Set(ids);
    const chosen = current.episodes.filter((row) => include.has(row.id));
    if (!ids.length) throw new Error("请先完成分集准备");
    if (chosen.length !== ids.length || include.size !== ids.length) throw new Error("所选分集已变化，请重新选择");
    return { episodeIds: chosen.map((row) => row.id), expectedEpisodes: chosen.map(({ id, revision }) => ({ id, revision })) };
}

export function dramaReleaseInput(current: DramaSummary, ids: string[], target: "assets" | "storyboards" | "episodes"): DramaActionPreviewInput {
    return { operation: "media.release", target: {}, expectedProductionRevision: current.production.revision, dispatchPolicy: "selected_only", input: { onlySelected: false, release: { target, ...productionSelection(current, ids) } } };
}

export function requiredAssetAction(episodes: DramaEpisodeRow[]) {
    const pending = episodes.filter((row) => row.nextAction?.action === "prepare_assets");
    const ids = new Set(pending.flatMap((row) => row.assetReadiness?.missing.filter((item) => item.castId && ["", "draft", "failed", "stale", "missing_image"].includes(item.status)).map((item) => item.castId) ?? []));
    const preparation = pending.some((row) => row.nextAction.reasonCode === "preparation");
    return { enabled: pending.length > 0, label: preparation ? "补齐全剧清单与素材" : ids.size ? `补齐全剧必备素材（${ids.size}）` : "补齐全剧必备素材" };
}

/** 沿实际的开场参考依赖回到最先未完成的段。换场、并行或缺失段都中止追溯。 */
export function videoDependencySource(segments: DramaSegment[], segment: DramaSegment) {
    if (!segment.request.firstFramePending || segment.index <= 0) return undefined;
    const byIndex = new Map(segments.map((item) => [item.index, item]));
    let source = segment;
    while (source.request.firstFramePending && source.index > 0) {
        const previous = byIndex.get(source.index - 1);
        if (!previous) break;
        source = previous;
        if (source.videoStatus === "failed") break;
    }
    return source === segment ? undefined : source;
}
