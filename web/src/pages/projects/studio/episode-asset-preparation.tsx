import type { ReactNode } from "react";
import { ImagePlus, UsersRound, Box, MapPin, ChevronRight } from "lucide-react";
import type { DramaEpisodeAssetReadiness } from "@/services/api/drama";

const kinds = { character: { label: "角色", Icon: UsersRound }, scene: { label: "场景", Icon: MapPin }, prop: { label: "道具", Icon: Box }, image: { label: "参考图", Icon: ImagePlus } };
const statuses: Record<string, string> = {
    queued: "排队中",
    running: "生成中",
    failed: "生成失败",
    stale: "需要更新",
    resource_unavailable: "图片不可用",
    missing: "引用已缺失",
    invalid_references: "引用待修正",
    locked: "已锁定，请解锁或上传",
    description_missing: "请先补充外观描述",
};

export function EpisodeAssetPreparation({ readiness, episodeNumber, actions, onOpenAssets, onOpenCast }: { readiness: DramaEpisodeAssetReadiness; episodeNumber: number; actions: ReactNode; onOpenAssets: () => void; onOpenCast: (id: string) => void }) {
    const running = readiness.missing.filter((item) => item.status === "running").length;
    const queued = readiness.missing.filter((item) => item.status === "queued").length;
    const failed = readiness.missing.filter((item) => item.status === "failed").length;
    const pending = readiness.missing.length - running - queued - failed;
    return (
        <section className="production-asset-preparation" aria-label={`第 ${episodeNumber} 集素材准备`}>
            <header className="production-asset-preparation-head">
                <div>
                    <h2>本集素材</h2>
                    <p>素材就绪后进入制片台。已有分镜仍可在顶部“分镜表”查看和编辑。</p>
                </div>
                {actions}
            </header>
            <div className="production-asset-preparation-status" role="status">
                <strong>
                    {readiness.readyCount} / {readiness.total} 已就绪
                </strong>
                {running > 0 && <span data-state="running">生成中 {running}</span>}
                {queued > 0 && <span>排队中 {queued}</span>}
                {failed > 0 && <span data-state="failed">失败 {failed}</span>}
                {pending > 0 && <span>待完善 {pending}</span>}
            </div>
            <div className="production-asset-preparation-list thin-scrollbar" aria-label="本集待完成资产">
                {readiness.missing.map((item, index) => {
                    const { label, Icon } = kinds[item.kind as keyof typeof kinds] || kinds.image;
                    return (
                        <button
                            type="button"
                            className="production-asset-preparation-item"
                            key={`${item.castId || item.resourceId || item.kind}:${index}`}
                            onClick={() => (item.castId ? onOpenCast(item.castId) : onOpenAssets())}
                            aria-label={`管理${item.name}`}
                        >
                            <span className="production-asset-preparation-icon">
                                <Icon size={20} />
                            </span>
                            <span className="production-asset-preparation-copy">
                                <span className="production-asset-preparation-name">
                                    <strong>{item.name}</strong>
                                    <small>{label}</small>
                                </span>
                                <span className="production-asset-preparation-state" data-state={item.status}>
                                    {statuses[item.status] || "待生成参考图"}
                                </span>
                            </span>
                            <ChevronRight size={16} aria-hidden />
                        </button>
                    );
                })}
            </div>
        </section>
    );
}
