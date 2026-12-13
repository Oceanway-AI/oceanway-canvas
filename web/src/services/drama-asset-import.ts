import { listZipEntries, readZipEntry, type ZipEntry } from "@/lib/zip-entries";
import { getDrama, getDramaEpisode, listDramaCast, type DramaCast, type DramaCastKind, type DramaShotPatch } from "@/services/api/drama";
import { uploadResourceFile } from "@/services/api/resources";
import localforage from "localforage";
import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import { createClientUUID } from "@/lib/client-id";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";
import { acknowledgeDramaEdit, submitDramaEdit } from "@/services/drama-edit-command";
import { getPlatformUploadReceipt } from "@/services/api/platform-materials";

// 资产包导入：浏览器按 ZIP 中央目录只读取清单与要用的图片，按设定类型与名称、集号与段号
// 套用到当前作品。全部写入都走现有的短剧接口，归属与校验由后端负责；视频与声音样本不导入。

export const DRAMA_ASSET_PACKAGE_FORMAT = "yingce.drama-asset-package";
const MANIFEST_FILE = "资产清单.json";
const MAX_MANIFEST_BYTES = 20 << 20;

export type DramaAssetManifestCast = {
    kind: DramaCastKind;
    category?: string;
    name: string;
    aliases?: string[];
    role?: string;
    description?: string;
    appearance?: string;
    voiceInstructions?: string;
    lookName?: string;
    image?: string;
    voiceSample?: string;
    imagePrompt?: string;
};

export type DramaAssetManifest = {
    format: string;
    version: number;
    exportedAt: string;
    drama: { name: string; aspectRatio: string };
    includes: { media: boolean; prompts: boolean };
    cast: DramaAssetManifestCast[];
    episodes: Array<{
        number: number;
        title: string;
        synopsis?: string;
        final?: string;
        segments: Array<{ index: number; title: string; seconds?: number; video?: string; videoPrompt?: string; customPrompt?: boolean }>;
        shots: Array<{ position: number; segmentIndex: number; imagePrompt?: string; videoPrompt?: string }>;
    }>;
};

export type DramaAssetPackage = {
    file: Blob;
    manifest: DramaAssetManifest;
    /** 清单里的路径（以导出时的根目录开头）→ 压缩包里的实际条目；兼容用户解压后重新压缩改变了根目录。 */
    entry: (path: string | undefined) => ZipEntry | undefined;
};

export type DramaAssetImportOptions = { castImages: boolean; castText: boolean; segmentPrompts: boolean; shotPrompts: boolean };

export type DramaAssetImportOperation = { expectedRevision?: number; expectedEpisodeRevision?: number; expectedSegmentRevision?: number; expectedSegmentId?: string; episodeId?: string } & (
    | { kind: "cast-image"; label: string; castId: string; entry: ZipEntry; fileName: string; mime: string }
    | { kind: "cast-text"; label: string; castId: string; look: boolean; appearance?: string; description?: string; category?: string }
    | { kind: "shot-prompt"; label: string; shotId: string; patch: DramaShotPatch }
    | { kind: "segment-prompt"; label: string; episodeId: string; index: number; prompt: string }
);

export type DramaAssetImportPlan = { operations: DramaAssetImportOperation[]; skipped: string[]; id: string; key: string; projectId: string; packageHash: string; scope: string; workspaceId: string; resumed?: boolean; deferredPrompts?: boolean };
type ImportStep = { commandId: string; status: "pending" | "applied" | "rejected" | "deferred"; error?: string; resourceId?: string; uploadId?: string; platformUploadId?: string };
type ImportRecord = { version: 1; plan: DramaAssetImportPlan; steps: ImportStep[] };
const imports = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_asset_imports" });
const importLocks = new Set<string>();
const digestCache = new WeakMap<Blob, Promise<string>>();
function packageDigest(file: Blob) {
    let pending = digestCache.get(file);
    if (!pending) {
        pending = (async () => {
            const hash = sha256.create();
            for (let offset = 0; offset < file.size; offset += 4 << 20) hash.update(new Uint8Array(await file.slice(offset, offset + (4 << 20)).arrayBuffer()));
            return bytesToHex(hash.digest());
        })();
        digestCache.set(file, pending);
    }
    return pending;
}
function importScope() {
    const session = captureUserSession();
    const workspaceId = useUserStore.getState().workspaceContext?.workspaceId || "";
    return {
        session,
        workspaceId,
        assert() {
            assertCurrentUserSession(session);
            if (workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
        },
    };
}

export async function openDramaAssetPackage(file: Blob): Promise<DramaAssetPackage> {
    const entries = await listZipEntries(file);
    const manifestEntry = entries.filter((item) => item.name === MANIFEST_FILE || item.name.endsWith(`/${MANIFEST_FILE}`)).sort((left, right) => left.name.length - right.name.length)[0];
    if (!manifestEntry) throw new Error(`压缩包里没有「${MANIFEST_FILE}」，请选择影策导出的短剧资产包`);
    if (manifestEntry.size > MAX_MANIFEST_BYTES) throw new Error("资产清单过大，无法读取");
    let manifest: DramaAssetManifest;
    try {
        manifest = JSON.parse(await (await readZipEntry(file, manifestEntry)).text()) as DramaAssetManifest;
    } catch {
        throw new Error("资产清单不是有效的 JSON，压缩包可能已损坏");
    }
    if (manifest?.format !== DRAMA_ASSET_PACKAGE_FORMAT || typeof manifest.version !== "number") throw new Error("不是影策短剧资产包");
    if (manifest.version > 1) throw new Error("资产包来自更新版本的影策，请升级后再导入");
    if (!Array.isArray(manifest.cast) || !Array.isArray(manifest.episodes)) throw new Error("资产清单缺少设定或剧集列表");
    const byName = new Map(entries.map((item) => [item.name, item]));
    const prefix = manifestEntry.name.slice(0, manifestEntry.name.length - MANIFEST_FILE.length);
    return {
        file,
        manifest,
        entry: (path) => {
            if (!path) return undefined;
            // 清单路径形如「导出根目录/设定/…」，去掉第一段后接到清单实际所在目录。
            const relative = path.split("/").slice(1).join("/");
            return byName.get(prefix + relative) || byName.get(path);
        },
    };
}

const IMAGE_MIME: Record<string, string> = { png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", webp: "image/webp" };

function castKey(kind: string, name: string, look = "") {
    return `${kind}\u0000${name.trim()}\u0000${look.trim()}`;
}

function castLabel(item: Pick<DramaAssetManifestCast, "kind" | "name" | "lookName">) {
    const kind = { character: "角色", scene: "场景", prop: "道具" }[item.kind] || "设定";
    return `${kind}「${item.name}${item.lookName ? ` · ${item.lookName}` : ""}」`;
}

/** 对照当前作品生成导入计划；只读取接口，不写入任何内容。 */
export async function planDramaAssetImport(projectId: string, pkg: DramaAssetPackage, options: DramaAssetImportOptions): Promise<DramaAssetImportPlan> {
    const context = importScope();
    const packageHash = await packageDigest(pkg.file);
    const key = JSON.stringify([context.session.scope, context.workspaceId, projectId, packageHash, [options.castImages, options.castText, options.segmentPrompts, options.shotPrompts]]);
    context.assert();
    const prior = await imports.getItem<ImportRecord>(key);
    context.assert();
    if (prior?.version === 1 && prior.steps.some((step) => step.status === "pending")) return { ...prior.plan, resumed: true };
    const operations: DramaAssetImportOperation[] = [];
    const skipped: string[] = [];
    if (options.castImages || options.castText) {
        const { cast } = await listDramaCast(projectId);
        const names = new Map(cast.map((item) => [item.id, item.name]));
        const current = new Map<string, DramaCast>();
        for (const item of cast) current.set(item.parentId ? castKey(item.kind, names.get(item.parentId) || item.name, item.lookName || item.name) : castKey(item.kind, item.name), item);
        for (const item of pkg.manifest.cast) {
            const label = castLabel(item);
            const target = current.get(castKey(item.kind, item.name, item.lookName));
            if (!target) {
                skipped.push(`${label}：当前作品没有同名设定`);
                continue;
            }
            if (options.castImages && item.image) {
                const priorImage = prior?.plan.operations.findIndex((op) => op.kind === "cast-image" && op.castId === target.id);
                const alreadyImported = priorImage !== undefined && priorImage >= 0 && prior?.steps[priorImage].resourceId && prior.steps[priorImage].resourceId === target.imageResourceId;
                const entry = pkg.entry(item.image);
                const extension = item.image.split(".").pop()?.toLowerCase() || "";
                if (!entry) skipped.push(`${label}：压缩包里缺少参考图文件`);
                else if (!IMAGE_MIME[extension]) skipped.push(`${label}：参考图格式不支持`);
                else if (!alreadyImported)
                    operations.push({ kind: "cast-image", label: `${label} 参考图`, castId: target.id, expectedRevision: target.revision, entry, fileName: item.image.split("/").pop() || `cast.${extension}`, mime: IMAGE_MIME[extension] });
            }
            if (options.castText) {
                const appearance = item.appearance?.trim() && item.appearance.trim() !== target.appearance.trim() ? item.appearance.trim() : undefined;
                const description = !target.parentId && item.description?.trim() && item.description.trim() !== target.description.trim() ? item.description.trim() : undefined;
                const category = !target.parentId && item.category?.trim() !== target.category ? item.category?.trim() : undefined;
                if (appearance || description || category) operations.push({ kind: "cast-text", label: `${label} 设定资料`, castId: target.id, expectedRevision: target.revision, look: Boolean(target.parentId), appearance, description, category });
            }
        }
    }
    if (options.segmentPrompts || options.shotPrompts) {
        if (!pkg.manifest.includes?.prompts) skipped.push("资产包导出时未包含提示词，跳过提示词导入");
        else {
            const summary = await getDrama(projectId);
            const episodes = new Map(summary.episodes.map((item) => [item.number, item]));
            for (const source of pkg.manifest.episodes) {
                const row = episodes.get(source.number);
                if (!row) {
                    skipped.push(`第 ${source.number} 集：当前作品没有这一集`);
                    continue;
                }
                const detail = await getDramaEpisode(projectId, row.id);
                if (options.shotPrompts) {
                    if (detail.shots.length !== source.shots.length) skipped.push(`第 ${source.number} 集镜头提示词：分镜数量不一致（资产包 ${source.shots.length} 镜，当前 ${detail.shots.length} 镜）`);
                    else
                        source.shots.forEach((shot, index) => {
                            const target = detail.shots[index];
                            const patch: DramaShotPatch = {};
                            if (shot.imagePrompt?.trim() && shot.imagePrompt.trim() !== target.imagePrompt.trim()) patch.imagePrompt = shot.imagePrompt.trim();
                            if (shot.videoPrompt?.trim() && shot.videoPrompt.trim() !== target.videoPrompt.trim()) patch.videoPrompt = shot.videoPrompt.trim();
                            const segment = detail.segments.find((item) => item.index === target.segmentIndex);
                            if (Object.keys(patch).length && segment)
                                operations.push({
                                    kind: "shot-prompt",
                                    label: `第 ${source.number} 集第 ${index + 1} 镜提示词`,
                                    shotId: target.id,
                                    patch,
                                    episodeId: row.id,
                                    expectedEpisodeRevision: detail.episode.revision,
                                    expectedSegmentId: segment.id,
                                    expectedSegmentRevision: segment.revision,
                                });
                        });
                }
                if (options.segmentPrompts) {
                    const segments = new Map(detail.segments.map((item) => [item.index, item]));
                    for (const segment of source.segments) {
                        const prompt = segment.videoPrompt?.trim();
                        if (!prompt) continue;
                        const target = segments.get(segment.index);
                        if (!target) skipped.push(`第 ${source.number} 集第 ${segment.index + 1} 段：当前这一集没有该剧情段`);
                        else if (prompt !== target.videoPrompt.trim())
                            operations.push({ kind: "segment-prompt", label: `第 ${source.number} 集第 ${segment.index + 1} 段视频提示词`, episodeId: row.id, index: segment.index, prompt, expectedRevision: target.revision, expectedSegmentId: target.id });
                    }
                }
            }
        }
    }
    // 先写镜头再写段提示词：镜头修改会让模型撰写的段提示词过期，而导入的段提示词作为手动改写保留。
    const order: Record<DramaAssetImportOperation["kind"], number> = { "cast-image": 0, "cast-text": 1, "shot-prompt": 2, "segment-prompt": 3 };
    operations.sort((left, right) => order[left.kind] - order[right.kind]);
    context.assert();
    const deferredPrompts = operations.some((op) => op.kind === "cast-text" || op.kind === "cast-image") && operations.some((op) => op.kind === "shot-prompt" || op.kind === "segment-prompt");
    return { operations, skipped, id: createClientUUID(), key, projectId, packageHash, scope: context.session.scope, workspaceId: context.workspaceId, deferredPrompts };
}

export type DramaAssetImportResult = { succeeded: number; failed: Array<{ label: string; message: string }>; reviewNeeded: string[]; remaining: number };
class ImportCheckpointError extends Error {}

/** 逐项写入；单项失败记录原因后继续，最终把成功数与失败项交给界面展示。 */
export async function applyDramaAssetImport(projectId: string, pkg: DramaAssetPackage, plan: DramaAssetImportPlan, onProgress?: (done: number, total: number) => void): Promise<DramaAssetImportResult> {
    const context = importScope();
    context.assert();
    if (plan.projectId !== projectId || plan.scope !== context.session.scope || plan.workspaceId !== context.workspaceId || plan.packageHash !== (await packageDigest(pkg.file))) throw new Error("资产包、作品或当前身份已变化，请重新对照");
    if (importLocks.has(plan.key)) throw new Error("原资产包正在导入，请等待当前操作");
    importLocks.add(plan.key);
    try {
        const work = () => applyFrozenImport(projectId, pkg, plan, context, onProgress);
        return await (typeof navigator !== "undefined" && navigator.locks ? navigator.locks.request(`drama-import:${plan.key}`, work) : work());
    } finally {
        importLocks.delete(plan.key);
    }
}

async function applyFrozenImport(projectId: string, pkg: DramaAssetPackage, plan: DramaAssetImportPlan, context: ReturnType<typeof importScope>, onProgress?: (done: number, total: number) => void): Promise<DramaAssetImportResult> {
    const prior = await imports.getItem<ImportRecord>(plan.key);
    context.assert();
    if (prior && prior.plan.id !== plan.id && prior.steps.some((step) => step.status === "pending")) throw new Error("此资产包还有待核对的原操作，请重新打开恢复原导入");
    const record: ImportRecord =
        prior?.plan.id === plan.id
            ? prior
            : {
                  version: 1,
                  plan: JSON.parse(JSON.stringify(plan)),
                  steps: plan.operations.map((operation) => {
                      const oldIndex = operation.kind === "cast-image" ? prior?.plan.operations.findIndex((old) => old.kind === "cast-image" && old.castId === operation.castId && old.entry.name === operation.entry.name) : -1;
                      const upload = oldIndex !== undefined && oldIndex >= 0 ? prior?.steps[oldIndex] : undefined;
                      return { commandId: createClientUUID(), status: "pending", resourceId: upload?.resourceId, uploadId: upload?.uploadId, platformUploadId: upload?.platformUploadId };
                  }),
              };
    const persist = async () => {
        context.assert();
        try {
            await imports.setItem(plan.key, record);
        } catch (cause) {
            throw new ImportCheckpointError(`本机恢复记录保存失败，导入已停止，请恢复原操作。${cause instanceof Error ? cause.message : ""}`);
        }
        context.assert();
    };
    await persist();
    const result: DramaAssetImportResult = { succeeded: 0, failed: [], reviewNeeded: [], remaining: 0 };
    let done = 0;
    for (const [index, operation] of record.plan.operations.entries()) {
        const step = record.steps[index];
        const operationName = operation.kind === "cast-image" ? "cast.image.set" : operation.kind === "cast-text" ? (operation.look ? "cast.look.edit" : "cast.edit") : operation.kind === "shot-prompt" ? "shot.edit" : "segment.edit";
        try {
            context.assert();
            if (step.status === "applied") {
                result.succeeded++;
                continue;
            }
            if (step.status === "rejected") {
                result.failed.push({ label: operation.label, message: step.error || "原操作已拒绝，请重新对照" });
                continue;
            }
            if (step.status === "deferred") continue;
            if (plan.deferredPrompts && (operation.kind === "shot-prompt" || operation.kind === "segment-prompt")) {
                step.status = "deferred";
                await persist();
                continue;
            }
            if (!useUserStore.getState().features.dramaEditor?.commandOperations.includes(operationName)) throw new Error("当前环境尚未就绪此导入动作的命令合同");
            let saved;
            if (operation.kind === "cast-image") {
                if (!step.resourceId && step.uploadId && step.platformUploadId) {
                    const receipt = await getPlatformUploadReceipt(step.uploadId, step.platformUploadId, context.session.signal);
                    context.assert();
                    if (receipt.resource?.status === "ready" && receipt.resource.provider === "platform") {
                        step.resourceId = receipt.resource.id;
                        await persist();
                    }
                }
                if (!step.resourceId) {
                    const blob = await readZipEntry(pkg.file, operation.entry, operation.mime);
                    context.assert();
                    const resource = await uploadResourceFile(blob, "image", {
                        fileName: operation.fileName,
                        idempotencyKey: `drama-import:${step.commandId}`,
                        expectedUserId: context.session.userId,
                        signal: context.session.signal,
                        onCheckpoint: async (receipt) => {
                            step.uploadId = receipt.id;
                            step.platformUploadId = receipt.uploadId;
                            await persist();
                        },
                    });
                    step.resourceId = resource.id;
                    await persist();
                }
                saved = await submitDramaEdit(projectId, { operation: "cast.image.set", id: operation.castId, input: { resourceId: step.resourceId, restyleSegments: false, expectedRevision: operation.expectedRevision } }, step.commandId);
            } else if (operation.kind === "cast-text") {
                saved = operation.look
                    ? await submitDramaEdit(projectId, { operation: "cast.look.edit", id: operation.castId, input: { appearance: operation.appearance, expectedRevision: operation.expectedRevision } }, step.commandId)
                    : await submitDramaEdit(
                          projectId,
                          { operation: "cast.edit", id: operation.castId, input: { appearance: operation.appearance, description: operation.description, category: operation.category, expectedRevision: operation.expectedRevision } },
                          step.commandId,
                      );
            } else if (operation.kind === "shot-prompt") {
                saved = await submitDramaEdit(
                    projectId,
                    {
                        operation: "shot.edit",
                        id: operation.shotId,
                        input: { ...operation.patch, expectedEpisodeRevision: operation.expectedEpisodeRevision, expectedSegmentRevision: operation.expectedSegmentRevision, expectedSegmentId: operation.expectedSegmentId },
                    },
                    step.commandId,
                );
            } else {
                saved = await submitDramaEdit(
                    projectId,
                    { operation: "segment.edit", episodeId: operation.episodeId, index: operation.index, input: { videoPromptOverride: operation.prompt, expectedSegmentId: operation.expectedSegmentId, expectedRevision: operation.expectedRevision } },
                    step.commandId,
                );
            }
            context.assert();
            step.status = "applied";
            // Advance only versions returned by this committed action. Unrelated
            // downstream changes still require a fresh preview, never a blind rebase.
            if (!saved.supersededSinceApply && !saved.currentUnavailable) {
                for (const next of record.plan.operations.slice(index + 1)) {
                    if ("castId" in next && next.castId === saved.receipt.objectId) next.expectedRevision = saved.receipt.revision;
                    if (next.episodeId && next.episodeId === saved.receipt.episodeId) next.expectedEpisodeRevision = saved.receipt.episodeRevision;
                    if (next.expectedSegmentId && next.expectedSegmentId === saved.receipt.segmentId) {
                        if (next.kind === "segment-prompt") next.expectedRevision = saved.receipt.segmentRevision;
                        else next.expectedSegmentRevision = saved.receipt.segmentRevision;
                    }
                }
            }
            await persist();
            await acknowledgeDramaEdit(projectId, step.commandId).catch(() => {});
            result.succeeded++;
            if (saved.supersededSinceApply || saved.currentUnavailable) {
                result.reviewNeeded.push(`${operation.label}已保存，但当前内容${saved.currentUnavailable ? "暂时无法读取" : "已有后续变化"}，请核对后继续。`);
                break;
            }
        } catch (error) {
            context.assert();
            if (error instanceof ImportCheckpointError) throw error;
            if (error instanceof ApiError && error.details?.admitted === false && error.details.commandState === "rejected" && error.details.commandId === step.commandId && error.details.operation === operationName) {
                step.status = "rejected";
                step.error = error.message;
                await persist();
                await acknowledgeDramaEdit(projectId, step.commandId).catch(() => {});
            }
            result.failed.push({ label: operation.label, message: error instanceof Error ? error.message : "写入失败" });
            if (step.status === "pending") break;
        } finally {
            done++;
            onProgress?.(done, plan.operations.length);
        }
    }
    result.remaining = record.steps.filter((step) => step.status === "pending" || step.status === "deferred").length;
    return result;
}
