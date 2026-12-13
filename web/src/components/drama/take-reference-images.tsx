import { CachedResourceImage } from "@/components/cached-resource-image";
import type { DramaSegment, DramaTake } from "@/services/api/drama";

export function TakeReferenceImages({ take, segment, loading, failed }: { take?: DramaTake; segment: DramaSegment; loading?: boolean; failed?: boolean }) {
    const images = take?.referenceImages;
    const current = segment.request.references.filter((ref) => ref.sent && ref.resourceId).map((ref) => ref.resourceId);
    const tail = segment.request.firstFrameResourceId;
    const regular = images?.filter((image) => !image.tail);
    const changed = images && (regular?.length !== current.length || regular.some((image, index) => image.resourceId !== current[index]) || (images.find((image) => image.tail)?.resourceId || "") !== (tail || ""));
    return (
        <section className="grid gap-2 rounded border border-border p-2 text-xs" aria-label="此版视频的实际参考图">
            <strong>此版视频使用的参考图{take ? " · V" + take.version : ""}</strong>
            {loading ? (
                "正在读取版本记录…"
            ) : failed ? (
                "版本记录读取失败"
            ) : !images ? (
                take && !take.taskId && (take.source === "upload" || take.source === "canvas") ? (
                    "此版来自上传或采用，未关联可追溯的生成输入"
                ) : (
                    "原任务未记录可追溯的参考图"
                )
            ) : !images.length ? (
                "此版未使用参考图"
            ) : (
                <div className="flex flex-wrap gap-2">
                    {images.map((image, index) => (
                        <figure key={index} className="m-0 grid gap-1">
                            <CachedResourceImage storageKey={"resource:" + image.resourceId} variant="thumbnail" alt={image.label} className="h-10 w-14 rounded object-contain" fallback={<span>预览暂不可用</span>} />
                            <figcaption>{image.label}</figcaption>
                        </figure>
                    ))}
                </div>
            )}
            {changed && <span role="status">本段参考已更新，此版保留生成时用图</span>}
        </section>
    );
}
