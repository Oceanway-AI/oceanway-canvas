import localforage from "localforage";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { getResourceAccess, resolveResourceAccessURL } from "@/services/api/resources";
import { getCachedResourceBlob } from "@/services/resource-blob-cache";
import { probeMediaDurationMs } from "@/lib/media-metadata";
import { captureVideoFrames } from "@/lib/canvas/canvas-video-frame";
import { computeWaveformPeaks } from "@/lib/canvas/canvas-audio-waveform";
import type { CutAsset, EpisodeCut } from "@/lib/drama/episode-cut";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";

const drafts = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "episode_cuts" });
const media = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "episode_cut_files" });

const pendingWrites = new Map<string, Promise<EpisodeCut>>();
export const episodeCutStorageKey = (scope: string, workspace: string, projectId: string, episodeId: string) => JSON.stringify([2, scope, workspace, projectId, episodeId]);
export const legacyEpisodeCutStorageKey = (scope: string, projectId: string, episodeId: string) => JSON.stringify([scope, projectId, episodeId]);
function cutStorageGuard(key: string) {
    const session = captureUserSession();
    let parts: unknown;
    try {
        parts = JSON.parse(key);
    } catch {
        return () => {};
    }
    if (!Array.isArray(parts) || parts[0] !== 2) return () => {};
    const scope = parts[1],
        workspace = parts[2];
    return () => {
        assertCurrentUserSession(session);
        if (scope !== session.scope || workspace !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("剪辑稿付款空间已切换，请重新打开", "AbortError");
    };
}
export async function readCutDraft(key: string) {
    const assertCurrent = cutStorageGuard(key);
    assertCurrent();
    await pendingWrites.get(key);
    const result = await drafts.getItem<EpisodeCut>(key);
    assertCurrent();
    return result;
}
async function queueCutWrite(key: string, operation: () => Promise<EpisodeCut>) {
    const run = () => (typeof navigator !== "undefined" && navigator.locks ? navigator.locks.request(`drama-cut:${key}`, operation) : operation());
    const write = (pendingWrites.get(key) ?? Promise.resolve()).then(run, run);
    pendingWrites.set(key, write);
    try {
        return await write;
    } finally {
        if (pendingWrites.get(key) === write) pendingWrites.delete(key);
    }
}
export async function writeCutDraft(key: string, cut: EpisodeCut, assertGeneration?: () => void) {
    const assertCurrent = cutStorageGuard(key);
    assertCurrent();
    assertGeneration?.();
    return queueCutWrite(key, async () => {
        assertCurrent();
        assertGeneration?.();
        const saved = await drafts.setItem(key, cut);
        assertCurrent();
        assertGeneration?.();
        return saved;
    });
}
export async function restoreLegacyCutDraft(legacyKey: string, targetKey: string, expected: EpisodeCut, assertGeneration: () => void) {
    const assertCurrent = cutStorageGuard(targetKey);
    const legacy = JSON.parse(legacyKey) as unknown[],
        target = JSON.parse(targetKey) as unknown[];
    if (legacy.length !== 3 || target.length !== 5 || target[0] !== 2 || legacy[0] !== target[1] || legacy[1] !== target[3] || legacy[2] !== target[4]) throw new Error("旧稿与目标作品不匹配");
    const fingerprint = JSON.stringify(expected);
    return queueCutWrite(targetKey, async () => {
        assertCurrent();
        assertGeneration();
        await pendingWrites.get(legacyKey);
        const original = await drafts.getItem<EpisodeCut>(legacyKey);
        if (!original || JSON.stringify(original) !== fingerprint) throw new Error("旧本机稿已变化，请重新打开后核对");
        if (await drafts.getItem(targetKey)) throw new Error("当前空间已有剪辑稿，未覆盖；请重新打开");
        const assets = [...original.clips.map((clip) => clip.asset), ...(original.music ? [original.music.asset] : []), ...(original.audioLayers || []).map((layer) => layer.asset), ...(original.overlay ? [original.overlay.asset] : [])];
        const files = new Map(assets.filter((asset) => asset.origin === "file").map((asset) => [asset.id, asset]));
        for (const [id, asset] of files) {
            assertCurrent();
            assertGeneration();
            const file = await media.getItem<Blob>(`${legacyKey}:${id}`);
            if (!file || !(file instanceof Blob) || !file.size) throw new Error(`旧稿缺少本机素材「${asset.name}」，原稿仍保留`);
            assertCurrent();
            assertGeneration();
            await media.setItem(`${targetKey}:${id}`, file);
        }
        assertCurrent();
        assertGeneration();
        if (JSON.stringify(await drafts.getItem<EpisodeCut>(legacyKey)) !== fingerprint) throw new Error("复制期间旧稿已变化，原稿仍保留，请重新核对");
        const saved = await drafts.setItem(targetKey, original);
        assertCurrent();
        assertGeneration();
        return saved;
    });
}

export async function importCutFile(file: File, key: string, assertGeneration?: () => void): Promise<CutAsset> {
    const assertCurrent = cutStorageGuard(key);
    assertCurrent();
    assertGeneration?.();
    const durationMs = await probeMediaDurationMs(file);
    if (!durationMs) throw new Error(`无法读取「${file.name}」的时长`);
    const id = crypto.randomUUID();
    assertCurrent();
    assertGeneration?.();
    await media.setItem(`${key}:${id}`, file);
    assertCurrent();
    assertGeneration?.();
    return { id, origin: "file", name: file.name, durationMs };
}

export async function cutAssetBlob(asset: Pick<CutAsset, "origin" | "id" | "name">, key: string) {
    const assertCurrent = cutStorageGuard(key);
    assertCurrent();
    const blob = asset.origin === "file" ? await media.getItem<Blob>(`${key}:${asset.id}`) : await getCachedResourceBlob(`resource:${asset.id}`);
    if (!blob) throw new Error(`无法读取素材「${asset.name}」`);
    assertCurrent();
    return blob;
}

const thumbnailJobs = new Map<string, Promise<{ timeMs: number; blob: Blob }[]>>();
const waveformJobs = new Map<string, Promise<number[]>>();
export function cutWaveform(asset: CutAsset, key: string) {
    const cacheKey = `${key}:${asset.origin}:${asset.id}:waveform`;
    const pending = waveformJobs.get(cacheKey);
    if (pending) return pending;
    const job = (async () => {
        const cached = await media.getItem<number[]>(cacheKey);
        if (cached) return cached;
        const blob = await cutAssetBlob(asset, key);
        const decoder = new OfflineAudioContext(1, 1, 12000);
        const audio = await decoder.decodeAudioData(await blob.arrayBuffer());
        const peaks = computeWaveformPeaks(audio, 256);
        await media.setItem(cacheKey, peaks);
        return peaks;
    })().finally(() => waveformJobs.delete(cacheKey));
    waveformJobs.set(cacheKey, job);
    return job;
}
export function cutLocalThumbnails(asset: CutAsset, key: string) {
    const cacheKey = `${key}:${asset.id}:thumbnails`;
    const pending = thumbnailJobs.get(cacheKey);
    if (pending) return pending;
    const job = (async () => {
        const cached = await media.getItem<{ timeMs: number; blob: Blob }[]>(cacheKey);
        if (cached) return cached;
        const source = await cutAssetBlob(asset, key);
        const { frames } = await captureVideoFrames(
            source,
            [0, 0.25, 0.5, 0.75].map((part) => part * asset.durationMs),
            144,
        );
        const result = frames.map(({ timeMs, blob }) => ({ timeMs, blob }));
        await media.setItem(cacheKey, result);
        return result;
    })().finally(() => thumbnailJobs.delete(cacheKey));
    thumbnailJobs.set(cacheKey, job);
    return job;
}

export async function cutAssetUrl(asset: Pick<CutAsset, "origin" | "id" | "name">, key: string) {
    const assertCurrent = cutStorageGuard(key);
    assertCurrent();
    if (asset.origin === "episode") {
        const access = await getResourceAccess(`resource:${asset.id}`, "display", "original");
        assertCurrent();
        return { url: resolveResourceAccessURL(access.url), release: () => {} };
    }
    const blob = await media.getItem<Blob>(`${key}:${asset.id}`);
    if (!blob) throw new Error(`本机缺少素材「${asset.name}」`);
    assertCurrent();
    const url = URL.createObjectURL(blob);
    return { url, release: () => URL.revokeObjectURL(url) };
}

export function downloadCutFile(blob: Blob, name: string) {
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = name;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 5_000);
}
