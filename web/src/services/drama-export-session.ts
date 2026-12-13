import localforage from "localforage";
import { canonicalize } from "json-canonicalize";
import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { assertCurrentUserSession, type captureUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import type { EpisodeCut } from "@/lib/drama/episode-cut";

type UserSession = ReturnType<typeof captureUserSession>;
export type DramaExportStatus = "ready" | "uploading" | "uploaded" | "registering" | "registered" | "conflict" | "superseded";
export type DramaExportContext = { session: UserSession; workspaceId: string; projectId: string; episodeId: string };
export type DramaExportRecord = {
    version: 2;
    id: string;
    scope: string;
    workspaceId: string;
    projectId: string;
    episodeId: string;
    revision: number;
    cutDigest: string;
    basis: "cut" | "storyboard";
    sourceResourceIds: string[];
    blobKey: string;
    fileName: string;
    bytes: number;
    mimeType: string;
    durationMs: number;
    uploadKey: string;
    registrationCommandId: string;
    uploadId?: string;
    platformUploadId?: string;
    resourceId?: string;
    status: DramaExportStatus;
    createdAt: string;
    updatedAt: string;
};
export type DramaExportOutput = { record: DramaExportRecord; blob: Blob | null; persistent: boolean; warning?: string };
type Store = Pick<LocalForage, "getItem" | "setItem" | "removeItem">;
type ExportPatch = Partial<Pick<DramaExportRecord, "status" | "uploadId" | "platformUploadId" | "resourceId">>;
const statuses: DramaExportStatus[] = ["ready", "uploading", "uploaded", "registering", "registered", "conflict", "superseded"];
const statusRank: Record<DramaExportStatus, number> = { ready: 0, uploading: 1, uploaded: 2, registering: 3, conflict: 4, registered: 5, superseded: 6 };
const metadata = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "episode_cut_exports" });
const files = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "episode_cut_files" });
const pending = new Map<string, Promise<unknown>>();

function sessionKey(context: DramaExportContext) {
    if (!context.workspaceId || !context.projectId || !context.episodeId) throw new Error("缺少成片付款空间、作品或分集标识");
    return JSON.stringify(["v2", context.session.scope, context.workspaceId, context.projectId, context.episodeId]);
}

export function assertDramaExportContext(context: DramaExportContext, record?: DramaExportRecord) {
    assertCurrentUserSession(context.session);
    if (!context.workspaceId || context.workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换，请重新打开原作品", "AbortError");
    if (record && (record.scope !== context.session.scope || record.workspaceId !== context.workspaceId || record.projectId !== context.projectId || record.episodeId !== context.episodeId)) throw new Error("本机导出不属于当前作品、付款空间与账号");
}

function validRecord(value: DramaExportRecord | null, context: DramaExportContext): value is DramaExportRecord {
    if (!value || value.version !== 2 || !value.id || value.scope !== context.session.scope || value.workspaceId !== context.workspaceId || value.projectId !== context.projectId || value.episodeId !== context.episodeId) return false;
    return (
        Number.isSafeInteger(value.revision) &&
        value.revision >= 0 &&
        Number.isSafeInteger(value.bytes) &&
        value.bytes > 0 &&
        Number.isFinite(value.durationMs) &&
        value.durationMs > 0 &&
        value.mimeType === "video/mp4" &&
        typeof value.fileName === "string" &&
        Boolean(value.fileName) &&
        /^[a-f0-9]{64}$/.test(value.cutDigest) &&
        (value.basis === "cut" || value.basis === "storyboard") &&
        value.blobKey === `${sessionKey(context)}:export:${value.id}` &&
        typeof value.uploadKey === "string" &&
        Boolean(value.uploadKey) &&
        typeof value.registrationCommandId === "string" &&
        Boolean(value.registrationCommandId) &&
        Array.isArray(value.sourceResourceIds) &&
        value.sourceResourceIds.every((id) => typeof id === "string" && Boolean(id)) &&
        statuses.includes(value.status) &&
        [value.uploadId, value.platformUploadId, value.resourceId].every((id) => id === undefined || (typeof id === "string" && Boolean(id))) &&
        Boolean(value.uploadId) === Boolean(value.platformUploadId)
    );
}

function snapshotDigest(cut: EpisodeCut, aspectRatio: string) {
    return bytesToHex(sha256(new TextEncoder().encode(canonicalize({ cut, aspectRatio }))));
}

function sourceResources(cut: EpisodeCut) {
    const assets = [...cut.clips.map((clip) => clip.asset), cut.music?.asset, cut.overlay?.asset, ...(cut.audioLayers ?? []).map((layer) => layer.asset)];
    return [...new Set(assets.filter((asset) => asset?.origin === "episode").map((asset) => asset!.id))].sort();
}

function serialized<T>(key: string, work: () => Promise<T>): Promise<T> {
    const result = (pending.get(key) ?? Promise.resolve()).catch(() => undefined).then(() => (typeof navigator !== "undefined" && navigator.locks ? navigator.locks.request(`drama-export:${key}`, work) : work()));
    pending.set(key, result);
    void result
        .finally(() => {
            if (pending.get(key) === result) pending.delete(key);
        })
        .catch(() => undefined);
    return result;
}

export function createDramaExportStorage(stores: { metadata: Store; files: Store } = { metadata, files }) {
    async function persist(context: DramaExportContext, record: DramaExportRecord) {
        assertDramaExportContext(context, record);
        await stores.metadata.setItem(sessionKey(context), record);
        assertDramaExportContext(context, record);
    }
    return {
        async create(context: DramaExportContext, input: { blob: Blob; fileName: string; revision: number; durationMs: number; cut: EpisodeCut; aspectRatio: string; basis?: "cut" | "storyboard" }): Promise<DramaExportOutput> {
            assertDramaExportContext(context);
            if (!input.blob.size || input.blob.type !== "video/mp4" || !Number.isSafeInteger(input.revision) || input.revision < 0 || !(input.durationMs > 0)) throw new Error("本机导出文件或版本无效");
            const id = crypto.randomUUID();
            const timestamp = new Date().toISOString();
            const record: DramaExportRecord = {
                version: 2,
                id,
                scope: context.session.scope,
                workspaceId: context.workspaceId,
                projectId: context.projectId,
                episodeId: context.episodeId,
                revision: input.revision,
                cutDigest: snapshotDigest(input.cut, input.aspectRatio),
                basis: input.basis ?? "cut",
                sourceResourceIds: sourceResources(input.cut),
                blobKey: `${sessionKey(context)}:export:${id}`,
                fileName: input.fileName,
                bytes: input.blob.size,
                mimeType: input.blob.type,
                durationMs: input.durationMs,
                uploadKey: crypto.randomUUID(),
                registrationCommandId: crypto.randomUUID(),
                status: "ready",
                createdAt: timestamp,
                updatedAt: timestamp,
            };
            return serialized(sessionKey(context), async () => {
                try {
                    assertDramaExportContext(context);
                    // Store the output before advertising a recoverable receipt.
                    await stores.files.setItem(record.blobKey, input.blob);
                    assertDramaExportContext(context);
                    await persist(context, record);
                    return { record, blob: input.blob, persistent: true };
                } catch (reason) {
                    assertDramaExportContext(context);
                    await stores.files.removeItem(record.blobKey).catch(() => undefined);
                    return { record, blob: input.blob, persistent: false, warning: `导出仅在当前页可继续上传；本机恢复文件未保存：${reason instanceof Error ? reason.message : String(reason)}` };
                }
            });
        },
        async load(context: DramaExportContext): Promise<DramaExportOutput | null> {
            const key = sessionKey(context);
            await pending.get(key)?.catch(() => undefined);
            assertDramaExportContext(context);
            const record = await stores.metadata.getItem<DramaExportRecord>(key);
            assertDramaExportContext(context);
            if (!record) return null;
            if (!validRecord(record, context)) throw new Error("本机导出记录不完整，不能恢复上传");
            const blob = await stores.files.getItem<Blob>(record.blobKey);
            assertDramaExportContext(context);
            const hasFile = blob instanceof Blob && blob.size === record.bytes && blob.type === record.mimeType;
            return { record, blob: hasFile ? blob : null, persistent: true, ...(!hasFile ? { warning: "本机导出文件已缺失；已上传的原结果仍可查询，否则请重新导出。" } : {}) };
        },
        async update(context: DramaExportContext, output: DramaExportOutput, patch: ExportPatch): Promise<DramaExportOutput> {
            assertDramaExportContext(context, output.record);
            return serialized(sessionKey(context), async () => {
                assertDramaExportContext(context, output.record);
                let before = output.record;
                if (output.persistent) {
                    const stored = await stores.metadata.getItem<DramaExportRecord>(sessionKey(context));
                    assertDramaExportContext(context);
                    if (!validRecord(stored, context) || stored.id !== output.record.id) throw new Error("本机已有新的导出，请重新打开成片页");
                    before = stored;
                }
                // Only transport receipts and state can change; the source revision and upload command stay frozen.
                const record: DramaExportRecord = {
                    ...before,
                    status: patch.status && statusRank[patch.status] > statusRank[before.status] ? patch.status : before.status,
                    uploadId: patch.uploadId ?? before.uploadId,
                    platformUploadId: patch.platformUploadId ?? before.platformUploadId,
                    resourceId: patch.resourceId ?? before.resourceId,
                    updatedAt: new Date().toISOString(),
                };
                if (!validRecord(record, context)) throw new Error("导出记录不完整，请重新打开成片页");
                if (before.resourceId && record.resourceId !== before.resourceId) throw new Error("已上传的成片与当前记录不一致，请重新打开成片页");
                if (before.uploadId && (record.uploadId !== before.uploadId || record.platformUploadId !== before.platformUploadId)) throw new Error("上传进度与当前记录不一致，请重新打开成片页");
                if (!output.persistent) return { ...output, record };
                await persist(context, record);
                return { ...output, record };
            });
        },
    };
}

export const dramaExportStorage = createDramaExportStorage();

export function dramaExportAlreadyRegistered(record: DramaExportRecord, episode: { finalResourceId?: string; finalStale?: boolean; stage: string }) {
    return Boolean(record.resourceId && record.resourceId === episode.finalResourceId && episode.stage === "done" && !episode.finalStale);
}

export function assertDramaExportCanRegister(record: DramaExportRecord, episode: { revision: number; finalResourceId?: string; finalStale?: boolean; stage: string }) {
    if (dramaExportAlreadyRegistered(record, episode)) return;
    if (record.status === "superseded" || record.status === "conflict" || record.revision !== episode.revision) throw new Error("本集或剪辑已修改，原导出仍可下载；请按新内容重新导出后保存。");
    if (episode.stage !== "render" && episode.stage !== "done") throw new Error("本集尚未就绪，不能登记成片");
}

export function assertDramaExportMatchesDraft(record: DramaExportRecord, draft: EpisodeCut | null, aspectRatio: string) {
    if (record.basis === "cut" && draft && snapshotDigest(draft, aspectRatio) !== record.cutDigest) throw new Error("本机剪辑稿已修改，原导出仍可下载；请重新导出后保存。");
}
