import { useEffect, useRef, useState } from "react";
import { Button, InputNumber, Slider } from "antd";
import { Download, Heart, Maximize, Play, Repeat2, Sparkles } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { RecreationVideo } from "@/components/recreation-video";
import { getResourceBlob, resolveResourceAccessURL, resolveResourceVariantUrl, resourceFileUrl } from "@/services/api/resources";
import type { RecreationInput, RecreationMedia } from "@/services/api/viral-recreations";

export function mediaURL(media: Pick<RecreationMedia, "resourceId" | "url">) {
    return media.url ? resolveResourceAccessURL(media.url) : resourceFileUrl(media.resourceId);
}

export function ReferenceVideoCard({ media, onEdit }: { media: RecreationMedia; onEdit: () => void }) {
    const [open, setOpen] = useState(false);
    const preview = useRef<HTMLVideoElement>(null);
    return (
        <>
            <div className="vr-reference-stage">
                <button
                    className="vr-reference-video-card"
                    aria-label="预览参考视频"
                    onClick={() => setOpen(true)}
                    onMouseEnter={() => void preview.current?.play().catch(() => undefined)}
                    onMouseLeave={() => preview.current?.pause()}
                    onFocus={() => void preview.current?.play().catch(() => undefined)}
                    onBlur={() => preview.current?.pause()}
                >
                    <RecreationVideo ref={preview} media={media} poster={resolveResourceVariantUrl(`resource:${media.resourceId}`, "poster")} muted playsInline loop preload="metadata" />
                    <span className="vr-reference-play">
                        <Play size={18} />
                        预览
                    </span>
                </button>
            </div>
            <AppModal
                open={open}
                centered
                title="参考视频"
                width={800}
                onCancel={() => setOpen(false)}
                footer={
                    <Button
                        onClick={() => {
                            setOpen(false);
                            onEdit();
                        }}
                    >
                        调整片段
                    </Button>
                }
            >
                {open && <RecreationVideo className="vr-reference-full" media={media} controls autoPlay playsInline />}
            </AppModal>
        </>
    );
}

export async function downloadRecreationMedia(media: RecreationMedia, name: string) {
    const blob =
        media.url && !media.url.startsWith("/api/")
            ? await fetch(media.url).then((r) => {
                  if (!r.ok) throw new Error("文件下载失败");
                  return r.blob();
              })
            : await getResourceBlob(`resource:${media.resourceId}`, "download");
    if (!blob) throw new Error("作品素材不存在");
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

export function PreviewCard({
    video,
    cover,
    title,
    remixes,
    favorite,
    busy,
    applying,
    onOpen,
    onApply,
    onFavorite,
}: {
    video: RecreationMedia;
    cover?: RecreationMedia;
    title: string;
    remixes: number;
    favorite?: boolean;
    busy: boolean;
    applying: boolean;
    onOpen: () => void;
    onApply: () => void;
    onFavorite: () => void;
}) {
    const element = useRef<HTMLVideoElement>(null);
    const card = useRef<HTMLDivElement>(null);
    const [visible, setVisible] = useState(false);
    useEffect(() => {
        const observer = new IntersectionObserver(
            ([entry]) => {
                setVisible(entry.isIntersecting);
                if (!entry.isIntersecting) element.current?.pause();
            },
            { rootMargin: "80px" },
        );
        if (card.current) observer.observe(card.current);
        return () => observer.disconnect();
    }, []);
    const play = () => {
        if (visible) void element.current?.play().catch(() => undefined);
    };
    return (
        <div
            className="vr-card"
            ref={card}
            onMouseEnter={play}
            onMouseLeave={() => element.current?.pause()}
            onFocus={play}
            onBlur={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget)) element.current?.pause();
            }}
        >
            <button className="vr-card-preview" onClick={onOpen} aria-label={`查看 ${title}`}>
                <RecreationVideo ref={element} media={video} active={visible} poster={cover ? mediaURL(cover) : undefined} muted loop playsInline preload="metadata" style={{ aspectRatio: `${video.width || 3} / ${video.height || 4}` }} />
                <span className="vr-card-title">{title}</span>
            </button>
            <button className="vr-card-favorite" aria-label={favorite ? "取消收藏" : "收藏模板"} aria-pressed={Boolean(favorite)} onClick={onFavorite}>
                <Heart size={17} fill={favorite ? "currentColor" : "none"} />
            </button>
            <div className="vr-card-bottom">
                <span className="vr-card-remixes" title={`${remixes.toLocaleString()} 次复刻`}>
                    <Repeat2 size={16} />
                    {Intl.NumberFormat("zh-CN", { notation: "compact" }).format(remixes)}
                </span>
                <Button className="vr-card-apply" icon={<Sparkles size={14} />} disabled={busy} loading={applying} onClick={onApply}>
                    使用模板
                </Button>
            </div>
        </div>
    );
}

export function RecreationPlayer({ media, label, startMs = 0, endMs }: { media: RecreationMedia; label: string; startMs?: number; endMs?: number }) {
    const video = useRef<HTMLVideoElement>(null);
    const [rate, setRate] = useState(1);
    return (
        <div className="vr-player">
            <RecreationVideo
                ref={video}
                media={media}
                controls
                playsInline
                preload="metadata"
                aria-label={label}
                onLoadedMetadata={() => {
                    if (video.current) {
                        video.current.currentTime = startMs / 1000;
                        video.current.playbackRate = rate;
                    }
                }}
                onTimeUpdate={() => {
                    const v = video.current;
                    if (v && endMs && v.currentTime * 1000 >= endMs) {
                        v.pause();
                        v.currentTime = startMs / 1000;
                    }
                }}
            />
            <div className="vr-player-controls">
                <span>{label}</span>
                <select
                    aria-label="播放速度"
                    value={rate}
                    onChange={(e) => {
                        const n = Number(e.target.value);
                        setRate(n);
                        if (video.current) video.current.playbackRate = n;
                    }}
                >
                    {[0.5, 0.75, 1, 1.5, 2].map((n) => (
                        <option value={n} key={n}>
                            {n}×
                        </option>
                    ))}
                </select>
                <button aria-label="全屏播放" onClick={() => void video.current?.requestFullscreen()}>
                    <Maximize size={16} />
                </button>
            </div>
        </div>
    );
}

export function SynchronizedComparison({ reference, final, startMs = 0 }: { reference: RecreationMedia; final: RecreationMedia; startMs?: number }) {
    const left = useRef<HTMLVideoElement>(null);
    const right = useRef<HTMLVideoElement>(null);
    const sync = () => {
        if (!left.current || !right.current) return;
        const time = right.current.currentTime + startMs / 1000;
        const limit = left.current.duration;
        left.current.currentTime = Number.isFinite(limit) ? Math.min(time, Math.max(0, limit - 0.04)) : time;
        left.current.playbackRate = right.current.playbackRate;
    };
    return (
        <div className="vr-comparison">
            <figure>
                <RecreationVideo ref={left} media={reference} muted playsInline preload="metadata" onLoadedMetadata={sync} />
                <figcaption>参考</figcaption>
            </figure>
            <figure>
                <RecreationVideo
                    ref={right}
                    media={final}
                    controls
                    playsInline
                    preload="metadata"
                    onPlay={() => {
                        sync();
                        void left.current?.play().catch(() => undefined);
                    }}
                    onPause={() => {
                        left.current?.pause();
                        sync();
                    }}
                    onSeeking={sync}
                    onRateChange={sync}
                    onTimeUpdate={() => {
                        if (left.current && right.current && Math.abs(left.current.currentTime - startMs / 1000 - right.current.currentTime) > 0.15) sync();
                    }}
                />
                <figcaption>复刻</figcaption>
            </figure>
        </div>
    );
}

export function VideoSelectionEditor({ media, value, onSave, onClose }: { media: RecreationMedia; value: RecreationInput["referenceVideo"]; onSave: (next: RecreationInput["referenceVideo"]) => void; onClose: () => void }) {
    const [selection, setSelection] = useState(value);
    const [duration, setDuration] = useState(media.durationMs ?? value.trimEndMs);
    const [showCrop, setShowCrop] = useState(Boolean(value.crop));
    const [crop, setCrop] = useState(value.crop ?? { x: 0, y: 0, width: 1, height: 1 });
    const video = useRef<HTMLVideoElement>(null);
    const setRange = (range: number[]) => {
        setSelection((s) => ({ ...s, trimStartMs: range[0], trimEndMs: range[1] }));
        if (video.current) video.current.currentTime = range[0] / 1000;
    };
    return (
        <AppModal
            open
            title="调整参考片段"
            width={800}
            onCancel={onClose}
            footer={
                <>
                    <Button onClick={onClose}>取消</Button>
                    <Button type="primary" disabled={selection.trimEndMs <= selection.trimStartMs || selection.trimEndMs > duration} onClick={() => onSave({ ...selection, crop: crop.width === 1 && crop.height === 1 ? undefined : crop })}>
                        保存选段
                    </Button>
                </>
            }
        >
            <div className="vr-trim-frame" style={{ aspectRatio: `${media.width} / ${media.height}`, width: `min(100%, ${(55 * media.width) / media.height}vh)` }}>
                <RecreationVideo
                    ref={video}
                    media={media}
                    controls
                    playsInline
                    onLoadedMetadata={(e) => {
                        const loadedDuration = Math.round(e.currentTarget.duration * 1000);
                        if (!Number.isFinite(loadedDuration) || loadedDuration <= 0) return;
                        setDuration(loadedDuration);
                        setSelection((s) => ({ ...s, trimStartMs: Math.min(s.trimStartMs, Math.max(0, loadedDuration - 10)), trimEndMs: Math.min(s.trimEndMs || loadedDuration, loadedDuration) }));
                    }}
                    onTimeUpdate={(e) => {
                        if (selection.trimEndMs && e.currentTarget.currentTime * 1000 >= selection.trimEndMs) {
                            e.currentTarget.pause();
                            e.currentTarget.currentTime = selection.trimStartMs / 1000;
                        }
                    }}
                />
                {showCrop && <div className="vr-crop-area" aria-hidden style={{ left: `${crop.x * 100}%`, top: `${crop.y * 100}%`, width: `${crop.width * 100}%`, height: `${crop.height * 100}%` }} />}
            </div>
            <Slider range min={0} max={duration} step={10} value={[selection.trimStartMs, selection.trimEndMs]} onChange={(v) => setRange(v)} tooltip={{ formatter: (v) => `${((v ?? 0) / 1000).toFixed(2)} 秒` }} />
            <div className="vr-inline">
                <label>
                    开始 <InputNumber min={0} max={selection.trimEndMs / 1000} step={0.01} value={selection.trimStartMs / 1000} onChange={(v) => setRange([Math.round(Number(v) * 1000), selection.trimEndMs])} /> 秒
                </label>
                <label>
                    结束 <InputNumber min={selection.trimStartMs / 1000} max={duration / 1000} step={0.01} value={selection.trimEndMs / 1000} onChange={(v) => setRange([selection.trimStartMs, Math.round(Number(v) * 1000)])} /> 秒
                </label>
            </div>
            <details className="vr-crop-options" open={showCrop} onToggle={(event) => setShowCrop(event.currentTarget.open)}>
                <summary>手动调整画面（可选）</summary>
                <div className="vr-inline vr-spaced">
                    <span>画面范围</span>
                    <Button size="small" onClick={() => setCrop({ x: 0, y: 0, width: 1, height: 1 })}>
                        原始画面
                    </Button>
                    {["9:16", "1:1", "16:9"].map((ratio) => (
                        <Button
                            size="small"
                            key={ratio}
                            onClick={() => {
                                const [w, h] = ratio.split(":").map(Number);
                                const original = media.width / media.height;
                                const target = w / h;
                                const width = Math.min(1, target / original);
                                const height = Math.min(1, original / target);
                                setCrop({ width, height, x: (1 - width) / 2, y: (1 - height) / 2 });
                            }}
                        >
                            {ratio}
                        </Button>
                    ))}
                </div>
                {crop.width < 1 && (
                    <label>
                        左右位置
                        <Slider min={0} max={1 - crop.width} step={0.001} value={crop.x} onChange={(x) => setCrop((c) => ({ ...c, x }))} />
                    </label>
                )}
                {crop.height < 1 && (
                    <label>
                        上下位置
                        <Slider min={0} max={1 - crop.height} step={0.001} value={crop.y} onChange={(y) => setCrop((c) => ({ ...c, y }))} />
                    </label>
                )}
            </details>
            <p className="vr-muted">尺寸与比例由系统自动适配，无需手动裁剪。当前片段 {(Math.max(0, selection.trimEndMs - selection.trimStartMs) / 1000).toFixed(2)} 秒</p>
        </AppModal>
    );
}

export function DownloadMediaButton({ media, name, onError, onDownloaded }: { media: RecreationMedia; name: string; onError: (error: unknown) => void; onDownloaded?: () => void }) {
    const [busy, setBusy] = useState(false);
    return (
        <Button
            icon={<Download size={15} />}
            loading={busy}
            onClick={() => {
                setBusy(true);
                void downloadRecreationMedia(media, `${name}.mp4`)
                    .then(onDownloaded)
                    .catch(onError)
                    .finally(() => setBusy(false));
            }}
        >
            {name}
        </Button>
    );
}
