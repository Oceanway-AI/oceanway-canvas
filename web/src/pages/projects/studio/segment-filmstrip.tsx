import { useEffect, useRef, useState } from "react";
import { Film, Image as ImageIcon, ListChecks, Square, SquareCheck } from "lucide-react";
import { Button } from "antd";
import type { DramaCast, DramaSegment } from "@/services/api/drama";
import { StoryboardThumbnail } from "./storyboard-thumbnail";
import { secondsLabel, segmentState } from "./segment-parts";

export function segmentFilmstripMedia(segment: DramaSegment, castById: Map<string, DramaCast>) {
    if (segment.videoResourceId) return { resourceId: segment.videoResourceId, video: true };
    if (segment.request.firstFrameResourceId) return { resourceId: segment.request.firstFrameResourceId, video: false };
    const reference = segment.request.references.find((ref) => ref.resourceId || castById.get(ref.castId)?.imageResourceId);
    return { resourceId: reference?.resourceId || castById.get(reference?.castId || "")?.imageResourceId, video: false };
}

export function SegmentFilmstrip({
    segments,
    selectedId,
    castById,
    onSelect,
    onBatch,
}: {
    segments: readonly DramaSegment[];
    selectedId?: string;
    castById: Map<string, DramaCast>;
    onSelect: (segment: DramaSegment) => void;
    onBatch?: (ids: string[]) => void;
}) {
    const track = useRef<HTMLDivElement>(null);
    const source = segments.map((segment) => segment.id).join(":");
    const [selection, setSelection] = useState<{ source: string; active: boolean; ids: string[] }>({ source, active: false, ids: [] });
    const active = selection.source === source && selection.active;
    const selected = selection.source === source ? selection.ids.filter((id) => segments.some((segment) => segment.id === id)) : [];
    useEffect(() => {
        track.current?.querySelector<HTMLElement>('[aria-pressed="true"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    }, [selectedId]);
    return (
        <nav className="drama-segment-filmstrip" aria-label="本集片段">
            <header className="ep-timeline-heading">
                <strong>全部片段</strong>
                <span>
                    {segments.length} 段 · {secondsLabel(segments.reduce((total, segment) => total + segment.durationMs, 0))}
                </span>
                {active ? (
                    <>
                        <Button type="text" size="small" onClick={() => setSelection({ source, active: true, ids: selected.length === segments.length ? [] : segments.map((segment) => segment.id) })}>
                            全选
                        </Button>
                        <Button size="small" disabled={!selected.length} onClick={() => onBatch?.(selected)}>
                            批量操作 {selected.length}
                        </Button>
                    </>
                ) : null}
                {onBatch ? (
                    <Button type="text" size="small" icon={<ListChecks />} aria-pressed={active} onClick={() => setSelection({ source, active: !active, ids: [] })}>
                        {active ? "退出多选" : "多选"}
                    </Button>
                ) : null}
            </header>
            <div className="drama-segment-filmstrip-track ep-timeline-track thin-scrollbar" ref={track}>
                {segments.map((segment) => {
                    const media = segmentFilmstripMedia(segment, castById);
                    const state = segmentState(segment);
                    return (
                        <div className="video-shot-wrapper" key={segment.id}>
                            <button
                                className="ep-timeline-shot"
                                type="button"
                                aria-pressed={active ? selected.includes(segment.id) : segment.id === selectedId}
                                aria-label={`选择片段 ${segment.index + 1}：${segment.title}，${segment.shotIds.length} 镜头`}
                                onClick={() => (active ? setSelection({ source, active: true, ids: selected.includes(segment.id) ? selected.filter((id) => id !== segment.id) : [...selected, segment.id] }) : onSelect(segment))}
                            >
                                <span className="ep-timeline-scene">
                                    <span className="video-timeline-scene-label" title={segment.title}>
                                        {segment.title}
                                    </span>
                                </span>
                                <span className="video-console-clip">
                                    <b>{segment.index + 1}</b>
                                    {active ? (
                                        <span className="drama-filmstrip-selection" role="checkbox" aria-checked={selected.includes(segment.id)}>
                                            {selected.includes(segment.id) ? <SquareCheck /> : <Square />}
                                        </span>
                                    ) : null}
                                    {media.resourceId ? (
                                        <StoryboardThumbnail resourceId={media.resourceId} alt={`${segment.title}${media.video ? "视频封面" : "参考图"}`} visible />
                                    ) : (
                                        <span className="video-console-clip-empty">
                                            <Film className="size-5" />
                                            <span>暂无画面</span>
                                        </span>
                                    )}
                                    {media.resourceId ? (
                                        <span className="drama-filmstrip-media-kind" title={media.video ? "视频" : "参考图"}>
                                            {media.video ? <Film /> : <ImageIcon />}
                                        </span>
                                    ) : null}
                                    <small>{secondsLabel(segment.videoDurationMs || segment.durationMs)}</small>
                                </span>
                                <span className="drama-filmstrip-footer">
                                    <span className={`is-${state.tone}`} title={state.detail}>
                                        {state.label}
                                    </span>
                                    <small>{segment.shotIds.length} 镜头</small>
                                </span>
                            </button>
                        </div>
                    );
                })}
            </div>
        </nav>
    );
}
