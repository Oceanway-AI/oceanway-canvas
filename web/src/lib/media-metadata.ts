// 媒体时长探测工具：上传前通过 <video>/<audio> 元数据读取真实时长（毫秒）。
// 结果随上传 meta 传给后端，供资源摘要和时间线片段使用；这里不负责验证完整播放能力。

const PROBE_TIMEOUT_MS = 8000;

function isProbeable(file: File): boolean {
    return /^video\//.test(file.type) || /^audio\//.test(file.type);
}

/**
 * 返回可确认的媒体时长；非音视频、浏览器不支持解码、元数据错误或超时都返回 undefined。
 * 这是上传附加信息而不是写入前置条件，调用方必须允许缺少时长，但不能编造默认时长。
 */
type MediaMetadata = { durationMs?: number; width?: number; height?: number };

export async function probeMediaMetadata(file: File): Promise<MediaMetadata> {
    if (!isProbeable(file)) return {};
    const url = URL.createObjectURL(file);
    try {
        return await probeUrl(url, /^video\//.test(file.type) ? "video" : "audio");
    } finally {
        URL.revokeObjectURL(url);
    }
}

export async function probeMediaDurationMs(file: File) {
    return (await probeMediaMetadata(file)).durationMs;
}
export async function probeMediaUrlDurationMs(url: string, kind: "video" | "audio", signal?: AbortSignal): Promise<number | undefined> {
    return (await probeUrl(url, kind, signal)).durationMs;
}
async function probeUrl(url: string, kind: "video" | "audio", signal?: AbortSignal): Promise<MediaMetadata> {
    signal?.throwIfAborted();
    const el = document.createElement(kind);
    let timeoutId: number | undefined;
    let onAbort: (() => void) | undefined;
    el.preload = "metadata";
    // 某些浏览器只有在静音时才允许视频元素主动加载元数据；这里只禁止声音，不触发自动播放。
    el.muted = true;
    try {
        const durationMs = await new Promise<number>((resolve, reject) => {
            onAbort = () => reject(signal?.reason);
            signal?.addEventListener("abort", onAbort, { once: true });
            timeoutId = window.setTimeout(() => reject(new Error("媒体元数据读取超时")), PROBE_TIMEOUT_MS);
            el.onloadedmetadata = () => {
                const durationSeconds = el.duration;
                resolve(Number.isFinite(durationSeconds) && durationSeconds > 0 ? Math.round(durationSeconds * 1000) : 0);
            };
            el.onerror = () => resolve(0);
            el.src = url;
        });
        const meta: MediaMetadata = durationMs > 0 ? { durationMs } : {};
        if (el instanceof HTMLVideoElement && el.videoWidth > 0 && el.videoHeight > 0) {
            meta.width = el.videoWidth;
            meta.height = el.videoHeight;
        }
        return meta;
    } catch {
        signal?.throwIfAborted();
        return {};
    } finally {
        if (onAbort) signal?.removeEventListener("abort", onAbort);
        if (timeoutId !== undefined) window.clearTimeout(timeoutId);
        el.onloadedmetadata = null;
        el.onerror = null;
        el.removeAttribute("src");
        el.load();
    }
}
