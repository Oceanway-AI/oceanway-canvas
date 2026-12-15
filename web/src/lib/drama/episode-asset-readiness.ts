import type { DramaEpisodeAssetReadiness } from "@/services/api/drama";

export function episodeConsoleReadiness(summary?: DramaEpisodeAssetReadiness, detail?: DramaEpisodeAssetReadiness) {
    if (detail?.ready === false) return detail;
    if (summary?.ready === false) return summary;
    return detail;
}

export function episodeEntryLabel(readiness?: DramaEpisodeAssetReadiness) {
    return !readiness ? "正在核对素材" : readiness.ready ? "进入制片台" : "准备本集素材";
}

/** Readiness comes from the whole episode projection, not the selected segment. */
export function episodeAssetBlockReason(readiness?: DramaEpisodeAssetReadiness) {
    if (!readiness) return "正在核对本集资产";
    return readiness.ready ? undefined : "先完成本集资产";
}
