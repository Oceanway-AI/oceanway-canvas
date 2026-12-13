import { assertCurrentUserSession, captureUserSession, scopedLocalStorage } from "@/lib/user-scope";
import { ApiError, http } from "@/services/api/request";
import { downloadCutFile } from "@/services/drama-cut-media";
import type { JianyingDraftOptions } from "@/services/api/drama-export";

// Archive requests use the same actor/version headers as other Studio writes.

const JIANYING_ROOT_KEY = "yingce.drama.jianyingDraftRoot";
// This is a browser-memory fallback guard, not a server or subscription limit.
export const DRAMA_ARCHIVE_MEMORY_LIMIT = 256 * 1024 * 1024;
export const DRAMA_ARCHIVE_IDLE_TIMEOUT = 300_000;
const ARCHIVE_ERROR_LIMIT = 64 * 1024;
const ZIP_TAIL_LIMIT = 65_577;
type ArchiveSink = { write: (chunk: Uint8Array) => Promise<void>; close: () => Promise<void>; abort: () => Promise<void> };
type SaveFilePicker = (options: { suggestedName: string; types: Array<{ description: string; accept: Record<string, string[]> }> }) => Promise<{ createWritable: () => Promise<ArchiveSink> }>;
export type DramaArchiveResult = { status: "saved"; bytes: number; mode: "file" } | { status: "download_requested"; bytes: number; mode: "memory" } | { status: "cancelled" } | { status: "failed"; message: string };

export function dramaArchiveFileName(disposition: string, fallback = "短剧资产.zip") {
    const encoded = /filename\*=UTF-8''([^;]+)/i.exec(disposition)?.[1];
    const plain = /filename="([^"]+)"/i.exec(disposition)?.[1] ?? /filename=([^;]+)/i.exec(disposition)?.[1];
    let value = plain || fallback;
    if (encoded) {
        try {
            value = decodeURIComponent(encoded);
        } catch {
            value = plain || fallback;
        }
    }
    value =
        value
            .split(/[\\/]/)
            .at(-1)
            ?.replace(/[\p{Cc}:*?"<>|]/gu, "")
            .trim() || fallback;
    if (!value.toLowerCase().endsWith(".zip")) value += ".zip";
    return value;
}

function abortable<T>(operation: Promise<T>, signal: AbortSignal): Promise<T> {
    signal.throwIfAborted();
    return new Promise((resolve, reject) => {
        const abort = () => reject(signal.reason ?? new DOMException("导出已取消", "AbortError"));
        signal.addEventListener("abort", abort, { once: true });
        operation.then(resolve, reject).finally(() => signal.removeEventListener("abort", abort));
    });
}

function zipTail(previous: Uint8Array, chunk: Uint8Array) {
    if (chunk.byteLength >= ZIP_TAIL_LIMIT) return chunk.slice(-ZIP_TAIL_LIMIT);
    const keep = Math.min(previous.byteLength, ZIP_TAIL_LIMIT - chunk.byteLength);
    const result = new Uint8Array(keep + chunk.byteLength);
    result.set(previous.subarray(previous.byteLength - keep));
    result.set(chunk, keep);
    return result;
}

function hasCompleteZipDirectory(tail: Uint8Array, bytes: number) {
    const view = new DataView(tail.buffer, tail.byteOffset, tail.byteLength);
    for (let offset = tail.byteLength - 22; offset >= 0; offset--) {
        if (view.getUint32(offset, true) !== 0x06054b50 || offset + 22 + view.getUint16(offset + 20, true) !== tail.byteLength) continue;
        const directoryBytes = view.getUint32(offset + 12, true);
        const directoryOffset = view.getUint32(offset + 16, true);
        if (directoryBytes === 0xffffffff || directoryOffset === 0xffffffff) return offset >= 20 && view.getUint32(offset - 20, true) === 0x07064b50;
        return directoryOffset + directoryBytes <= bytes - (tail.byteLength - offset);
    }
    return false;
}

async function archiveFailure(reader: ReadableStreamDefaultReader<Uint8Array>, status: number, signal: AbortSignal) {
    const chunks: Uint8Array[] = [];
    let bytes = 0;
    while (bytes <= ARCHIVE_ERROR_LIMIT) {
        const part = await abortable(reader.read(), signal);
        if (part.done) break;
        bytes += part.value.byteLength;
        if (bytes > ARCHIVE_ERROR_LIMIT) break;
        chunks.push(part.value);
    }
    void reader.cancel().catch(() => undefined);
    if (bytes <= ARCHIVE_ERROR_LIMIT) {
        try {
            const text = await new Blob(chunks as BlobPart[]).text();
            const failure = JSON.parse(text);
            if (typeof failure?.msg === "string") return new ApiError(failure.msg, { status, code: failure.code, reason: failure.reason, details: failure.details });
        } catch {
            /* Non-JSON proxy responses are not downloadable archives. */
        }
    }
    return new ApiError("导出未返回完整 ZIP 文件，请检查原请求后重试", { status });
}

function submitArchiveForm(path: string, fields: Array<[string, string]>, onError: (message: string) => void) {
    const session = captureUserSession();
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, session.signal]);
    let observing = true;
    const fallbackName = path.endsWith("/jianying-draft") ? "剪映草稿.zip" : "短剧资产.zip";
    const picker = typeof window !== "undefined" ? (window as unknown as { showSaveFilePicker?: SaveFilePicker }).showSaveFilePicker : undefined;
    // Invoke the picker before the first await so the original click activation is retained.
    let destination: ReturnType<SaveFilePicker> | undefined;
    try {
        if (picker) destination = picker.call(window, { suggestedName: fallbackName, types: [{ description: "ZIP 压缩包", accept: { "application/zip": [".zip"] } }] });
    } catch (error) {
        destination = Promise.reject(error);
    }
    const completion: Promise<DramaArchiveResult> = (async () => {
        let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
        let sink: ArchiveSink | undefined;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const touch = () => {
            clearTimeout(timer);
            timer = setTimeout(() => controller.abort(new DOMException("导出长时间没有收到数据，请检查网络后重新导出", "TimeoutError")), DRAMA_ARCHIVE_IDLE_TIMEOUT);
        };
        const check = () => {
            signal.throwIfAborted();
            assertCurrentUserSession(session);
        };
        const abort = () => {
            void reader?.cancel().catch(() => undefined);
        };
        signal.addEventListener("abort", abort, { once: true });
        try {
            const handle = destination ? await abortable(destination, signal) : undefined;
            check();
            if (handle) sink = await abortable(handle.createWritable(), signal);
            check();
            touch();
            const response = await abortable(
                http.raw<ReadableStream<Uint8Array>>({
                    method: "POST",
                    url: path,
                    data: new URLSearchParams(fields),
                    responseType: "stream",
                    adapter: "fetch",
                    signal,
                    timeout: 0,
                    fetchOptions: { redirect: "error" },
                    validateStatus: () => true,
                }),
                signal,
            );
            check();
            if (!response.data || typeof response.data.getReader !== "function") throw new Error("浏览器未提供流式下载，请换用支持的浏览器");
            reader = response.data.getReader();
            if (
                response.status !== 200 ||
                String(response.headers["content-type"] || "")
                    .split(";", 1)[0]
                    .trim()
                    .toLowerCase() !== "application/zip"
            )
                throw await archiveFailure(reader, response.status, signal);
            const rawLength = response.headers["content-length"];
            const expected = rawLength === undefined || rawLength === null ? undefined : Number(rawLength);
            if (expected !== undefined && (!Number.isSafeInteger(expected) || expected < 1)) throw new Error("导出文件长度无效");
            if (!sink && expected !== undefined && expected > DRAMA_ARCHIVE_MEMORY_LIMIT) throw new Error("当前浏览器的内存下载保护上限为 256 MiB；请缩小导出范围，或使用支持直接保存文件的浏览器。");
            const chunks: Uint8Array[] = [];
            let bytes = 0;
            let tail = new Uint8Array(0);
            for (;;) {
                check();
                const part = await abortable(reader.read(), signal);
                check();
                if (part.done) break;
                bytes += part.value.byteLength;
                tail = zipTail(tail, part.value);
                if (!Number.isSafeInteger(bytes) || (expected !== undefined && bytes > expected)) throw new Error("接收的文件大小与导出信息不一致，请重新导出");
                if (!sink && bytes > DRAMA_ARCHIVE_MEMORY_LIMIT) throw new Error("当前浏览器的内存下载保护上限为 256 MiB；请缩小导出范围，或使用支持直接保存文件的浏览器。");
                if (sink) await abortable(sink.write(part.value), signal);
                else chunks.push(part.value);
                touch();
            }
            check();
            if (!bytes || (expected !== undefined && bytes !== expected) || !hasCompleteZipDirectory(tail, bytes)) throw new Error("导出文件接收不完整，请重新导出");
            if (sink) await abortable(sink.close(), signal);
            else downloadCutFile(new Blob(chunks as BlobPart[], { type: "application/zip" }), dramaArchiveFileName(String(response.headers["content-disposition"] || ""), fallbackName));
            return sink ? { status: "saved", bytes, mode: "file" } : { status: "download_requested", bytes, mode: "memory" };
        } catch (error) {
            const cancelled = (signal.aborted && signal.reason?.name !== "TimeoutError") || (error instanceof DOMException && error.name === "AbortError");
            const timedOut = signal.reason?.name === "TimeoutError";
            const message = timedOut ? String(signal.reason.message) : error instanceof Error ? error.message : "导出失败，请重试";
            if (!signal.aborted) controller.abort(error);
            void sink?.abort().catch(() => undefined);
            if (cancelled) return { status: "cancelled" };
            if (observing) {
                try {
                    onError(message);
                } catch {
                    /* Notification callbacks must not turn a handled download failure into an unhandled rejection. */
                }
            }
            return { status: "failed", message };
        } finally {
            clearTimeout(timer);
            signal.removeEventListener("abort", abort);
            void reader?.cancel().catch(() => undefined);
        }
    })();
    return {
        stopObserving: () => {
            observing = false;
        },
        cancel: () => controller.abort(new DOMException("导出已取消", "AbortError")),
        completion,
    };
}

export function exportDramaJianyingDraft(projectId: string, episodeId: string, options: JianyingDraftOptions & { revision: string; allowIncomplete: boolean; allowStale: boolean }, onError: (message: string) => void) {
    return submitArchiveForm(
        `/dramas/${encodeURIComponent(projectId)}/episodes/${encodeURIComponent(episodeId)}/jianying-draft`,
        [
            ["draftRoot", options.draftRoot.trim()],
            ["captions", options.captions ? "1" : "0"],
            ["revision", options.revision],
            ["allowIncomplete", options.allowIncomplete ? "1" : "0"],
            ["allowStale", options.allowStale ? "1" : "0"],
        ],
        onError,
    );
}

export function exportDramaAssetPackage(projectId: string, options: { episodeIds: string[]; media: boolean; prompts: boolean }, onError: (message: string) => void) {
    return submitArchiveForm(`/dramas/${encodeURIComponent(projectId)}/asset-package`, [...options.episodeIds.map((id): [string, string] => ["episodeId", id]), ["media", options.media ? "1" : "0"], ["prompts", options.prompts ? "1" : "0"]], onError);
}

/** 剪映草稿目录是本机路径，只作为当前账号的界面偏好保存在本地。 */
export function savedJianyingDraftRoot() {
    try {
        return scopedLocalStorage.getItem(JIANYING_ROOT_KEY) || "";
    } catch {
        return "";
    }
}

export function saveJianyingDraftRoot(value: string) {
    try {
        scopedLocalStorage.setItem(JIANYING_ROOT_KEY, value.trim());
    } catch {
        /* 偏好写入失败不影响本次导出。 */
    }
}

/** 剪映专业版默认草稿目录模板；用户名无法从浏览器读取，需要用户替换。 */
export function defaultJianyingDraftRoot(platform: "windows" | "macos" = /windows/i.test(navigator.userAgent) ? "windows" : "macos") {
    return platform === "windows" ? "C:\\Users\\你的用户名\\AppData\\Local\\JianyingPro\\User Data\\Projects\\com.lveditor.draft" : "/Users/你的用户名/Movies/JianyingPro/User Data/Projects/com.lveditor.draft";
}

/** 即时提示与后端规则同步；服务端仍会重做权威校验。 */
export function jianyingDraftRootProblem(value: string) {
    const root = value.trim();
    if (!root) return "请填写剪映草稿目录";
    if (root.includes("你的用户名")) return "请把路径里的「你的用户名」换成电脑上的实际用户名";
    if ([...root].length > 400 || /[\p{Cc}"]/u.test(root)) return "剪映草稿目录包含无效字符";
    const windows = /^[A-Za-z]:[\\/]/.test(root);
    const unc = root.startsWith("\\\\") || root.startsWith("//");
    if (!windows && !unc && !root.startsWith("/")) return "需要绝对路径，例如 /Users/name/Movies/… 或 C:\\Users\\name\\…";
    const canonical = windows || unc ? root.replaceAll("\\", "/") : root;
    if (windows || unc) {
        const body = windows ? canonical.slice(3) : canonical.slice(2);
        if (/[:*?<>|]/.test(body)) return "Windows 草稿目录包含无效字符";
        const parts = body.replace(/\/+$/, "").split("/");
        if (unc && parts.length < 3) return "请填写共享目录下的草稿文件夹，不能使用共享根目录";
        if (parts.some((part) => !part || /[. ]$/.test(part) || /^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)/i.test(part))) return "Windows 草稿目录包含无效的文件夹名称";
    }
    if (canonical.split("/").some((part) => part === "." || part === "..")) return "剪映草稿目录不能包含 . 或 .. 路径段";
    const trimmed = canonical.replace(/\/+$/, "");
    if (!trimmed || (windows && trimmed.length <= 2)) return "剪映草稿目录不能是磁盘根目录";
    return "";
}
