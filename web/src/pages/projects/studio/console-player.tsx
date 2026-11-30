import { useEffect, useRef, useState, type CSSProperties, type RefObject } from "react";
import { Maximize, Minimize, Pause, Play, RotateCcw, Volume2, VolumeX } from "lucide-react";
import type { DramaSegment } from "@/services/api/drama";
import { useResourceMediaUrl } from "../drama-shared";
import { SegmentVideo } from "./segment-parts";

export function playbackTime(seconds: number) {
    const value = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0;
    return `${String(Math.floor(value / 60)).padStart(2, "0")}:${String(value % 60).padStart(2, "0")}`;
}

export function ConsolePlayer({ segment, aspectRatio, ...playback }: { segment: DramaSegment; aspectRatio: string; videoRef: RefObject<HTMLVideoElement | null>; continuous: boolean; onEnded: () => void; onManual: () => void }) {
    const url = useResourceMediaUrl(segment.videoResourceId, "playback");
    const poster = useResourceMediaUrl(segment.videoResourceId, "poster");
    return url ? <Player key={`${segment.id}:${url}`} src={url} poster={poster || undefined} {...playback} /> : <SegmentVideo segment={segment} aspectRatio={aspectRatio} showPoster />;
}

function Player({ src, poster, videoRef, continuous, onEnded, onManual }: { src: string; poster?: string; videoRef: RefObject<HTMLVideoElement | null>; continuous: boolean; onEnded: () => void; onManual: () => void }) {
    const shell = useRef<HTMLDivElement>(null);
    const alive = useRef(true);
    const callbacks = useRef({ onEnded, onManual });
    callbacks.current = { onEnded, onManual };
    const [state, setState] = useState({ paused: true, current: 0, duration: 0, volume: 0.6, muted: false });
    const [fullscreen, setFullscreen] = useState(false);
    const [pageFullscreen, setPageFullscreen] = useState(false);
    const [error, setError] = useState("");
    const sync = () => {
        const video = videoRef.current;
        if (!video || !alive.current) return;
        setState({ paused: video.paused, current: video.currentTime, duration: Number.isFinite(video.duration) ? video.duration : 0, volume: video.volume, muted: video.muted });
    };
    const play = async () => {
        const video = videoRef.current;
        if (!video) return;
        setError("");
        try {
            await video.play();
        } catch (reason) {
            if (!alive.current || videoRef.current !== video || (reason as DOMException).name === "AbortError") return;
            setError("暂时无法播放，请重试");
            callbacks.current.onManual();
        }
    };
    useEffect(() => {
        alive.current = true;
        if (videoRef.current) videoRef.current.volume = 0.6;
        const changed = () => setFullscreen(document.fullscreenElement === shell.current);
        document.addEventListener("fullscreenchange", changed);
        return () => {
            alive.current = false;
            document.removeEventListener("fullscreenchange", changed);
        };
    }, [videoRef]);
    useEffect(() => {
        if (continuous) void play();
    }, [continuous]);
    return (
        <div
            className={`drama-console-player ${pageFullscreen ? "is-page-fullscreen" : ""}`}
            ref={shell}
            onKeyDown={(event) => {
                if (pageFullscreen && event.key === "Escape") {
                    event.stopPropagation();
                    setPageFullscreen(false);
                }
            }}
        >
            <video
                ref={videoRef}
                src={src}
                poster={poster}
                preload="metadata"
                playsInline
                aria-label="当前片段视频"
                onLoadedMetadata={sync}
                onDurationChange={sync}
                onTimeUpdate={sync}
                onPlay={sync}
                onPause={sync}
                onVolumeChange={sync}
                onSeeked={sync}
                onEnded={() => {
                    sync();
                    callbacks.current.onEnded();
                }}
                onError={() => {
                    setError("视频加载失败");
                    callbacks.current.onManual();
                }}
            />
            {error ? (
                <div className="drama-player-error" role="status">
                    <span>{error}</span>
                    <button
                        onClick={() => {
                            setError("");
                            videoRef.current?.load();
                        }}
                    >
                        <RotateCcw className="size-3.5" />
                        重新加载
                    </button>
                </div>
            ) : null}
            <div className="drama-player-controls" role="group" aria-label="视频播放控制">
                <div className="drama-player-row">
                    <button
                        aria-label={state.paused ? "播放" : "暂停"}
                        onClick={() => {
                            callbacks.current.onManual();
                            if (videoRef.current?.paused) void play();
                            else videoRef.current?.pause();
                        }}
                    >
                        {state.paused ? <Play className="size-4" /> : <Pause className="size-4" />}
                    </button>
                    <span className="drama-player-time">
                        {playbackTime(state.current)} <i>/ {playbackTime(state.duration)}</i>
                    </span>
                    <button
                        aria-label={state.muted ? "取消静音" : "静音"}
                        onClick={() => {
                            const video = videoRef.current;
                            if (video) {
                                video.muted = !video.muted;
                                if (!video.muted && video.volume === 0) video.volume = 0.6;
                            }
                        }}
                    >
                        {state.muted || !state.volume ? <VolumeX className="size-3.5" /> : <Volume2 className="size-3.5" />}
                    </button>
                    <input
                        className="drama-player-volume"
                        type="range"
                        aria-label="音量"
                        min={0}
                        max={1}
                        step={0.05}
                        value={state.muted ? 0 : state.volume}
                        onChange={(event) => {
                            const video = videoRef.current;
                            if (video) {
                                video.muted = false;
                                video.volume = Number(event.target.value);
                            }
                        }}
                    />
                    <button
                        aria-label={fullscreen || pageFullscreen ? "退出全屏" : "全屏"}
                        onClick={async () => {
                            if (pageFullscreen) {
                                setPageFullscreen(false);
                                return;
                            }
                            try {
                                if (document.fullscreenElement === shell.current) await document.exitFullscreen();
                                else await shell.current?.requestFullscreen();
                            } catch {
                                setPageFullscreen(true);
                            }
                        }}
                    >
                        {fullscreen || pageFullscreen ? <Minimize className="size-3.5" /> : <Maximize className="size-3.5" />}
                    </button>
                </div>
                <input
                    type="range"
                    className="drama-player-progress"
                    aria-label="播放进度"
                    aria-valuetext={`${playbackTime(state.current)} / ${playbackTime(state.duration)}`}
                    min={0}
                    max={state.duration || 1}
                    step={0.1}
                    value={state.current}
                    style={{ "--playback-progress": `${state.duration ? (state.current / state.duration) * 100 : 0}%` } as CSSProperties}
                    onChange={(event) => {
                        const video = videoRef.current;
                        if (video && state.duration) {
                            video.currentTime = Number(event.target.value);
                            sync();
                        }
                    }}
                />
            </div>
        </div>
    );
}
