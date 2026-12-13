import localforage from "localforage";
import { assertSuiteCommandSource, suiteCommandSource } from "@/services/suite-source-context";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { createClientUUID } from "@/lib/client-id";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";
import {
    getDramaCommand,
    previewDramaSaveImpact,
    updateDramaSegmentCommand,
    updateDramaSegmentReferences,
    updateDramaShotCommand,
    updateDramaChapterCommand,
    updateDramaEpisodeCommand,
    updateDramaCastCommand,
    updateDramaSettingsCommand,
    addDramaCastLookCommand,
    updateDramaCastLookCommand,
    setDramaCastVoiceCommand,
    clearDramaCastVoiceCommand,
    setDramaCastImageCommand,
    type DramaEditCommandResult,
    type DramaSaveImpactInput,
} from "@/services/api/drama";

type EditIntent =
    | { operation: "segment.edit"; episodeId: string; index: number; input: Omit<Parameters<typeof updateDramaSegmentCommand>[3], "commandId" | "previewId"> }
    | { operation: "shot.edit"; id: string; input: Omit<Parameters<typeof updateDramaShotCommand>[2], "commandId" | "previewId"> }
    | { operation: "chapter.edit"; id: string; input: Omit<Parameters<typeof updateDramaChapterCommand>[2], "commandId" | "previewId"> }
    | { operation: "episode.edit"; id: string; input: Omit<Parameters<typeof updateDramaEpisodeCommand>[2], "commandId"> }
    | { operation: "cast.edit"; id: string; input: Omit<Parameters<typeof updateDramaCastCommand>[2], "commandId" | "previewId"> }
    | { operation: "settings.edit"; id: string; input: Omit<Parameters<typeof updateDramaSettingsCommand>[1], "commandId" | "previewId"> }
    | { operation: "cast.look.create"; id: string; input: Omit<Parameters<typeof addDramaCastLookCommand>[2], "commandId"> }
    | { operation: "cast.look.edit"; id: string; input: Omit<Parameters<typeof updateDramaCastLookCommand>[2], "commandId"> }
    | { operation: "cast.voice.set"; id: string; input: Omit<Parameters<typeof setDramaCastVoiceCommand>[2], "commandId"> }
    | { operation: "cast.voice.clear"; id: string; input: Omit<Parameters<typeof clearDramaCastVoiceCommand>[2], "commandId"> }
    | { operation: "cast.image.set"; id: string; input: Omit<Parameters<typeof setDramaCastImageCommand>[2], "commandId"> };
export type PendingDramaEdit = { version: 1; userScope: string; workspaceId: string; projectId: string; commandId: string; sourceContext?: string; previewId?: string; intent: EditIntent; key: string };
type ArchivedDramaEdit = { version: 1; record: PendingDramaEdit; terminal?: "applied" | "rejected"; previewRejected?: { message: string; reason?: string } };
const records = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_edit_commands" });
const archives = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_external_edit_commands" });
const active = new Set<string>();
const listeners = new Set<() => void>();
export const subscribeDramaEditCommands = (listener: () => void) => {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
};
const changed = () => {
    for (const listener of listeners) listener();
};
function scope() {
    return { session: captureUserSession(), workspaceId: useUserStore.getState().workspaceContext?.workspaceId || "" };
}
function assertScope(value: ReturnType<typeof scope>) {
    assertCurrentUserSession(value.session);
    if (value.workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
}
const archiveKey = (context: ReturnType<typeof scope>, projectId: string, commandId: string) => JSON.stringify([context.session.scope, context.workspaceId, projectId, commandId]);
function saveImpact(intent: EditIntent): DramaSaveImpactInput | null {
    const dispatchPolicy = "selected_only";
    switch (intent.operation) {
        case "segment.edit":
            return { operation: intent.operation, target: { episodeId: intent.episodeId, segments: [intent.index] }, input: { edit: { segment: intent.input } }, dispatchPolicy };
        case "shot.edit":
            return { operation: intent.operation, target: { shotId: intent.id }, input: { edit: { shot: intent.input } }, dispatchPolicy };
        case "chapter.edit":
            return { operation: intent.operation, target: { chapterId: intent.id }, input: { edit: { chapter: intent.input } }, dispatchPolicy };
        case "cast.edit":
            return { operation: intent.operation, target: { castId: intent.id }, input: { edit: { cast: intent.input } }, dispatchPolicy };
        case "settings.edit":
            return { operation: intent.operation, target: {}, input: { edit: { settings: intent.input } }, dispatchPolicy };
        default:
            return null;
    }
}
function previewRejection(record: PendingDramaEdit, message: string, reason?: string) {
    return new ApiError(message, {
        status: 409,
        reason: reason || "drama_save_preview_rejected",
        details: { admitted: false, commandState: "rejected", commandId: record.commandId, operation: record.intent.operation, rejectionStage: "preview", canReplan: true },
    });
}
function send(record: PendingDramaEdit) {
    const { intent, projectId, commandId, previewId } = record;
    switch (intent.operation) {
        case "segment.edit":
            return updateDramaSegmentCommand(projectId, intent.episodeId, intent.index, { ...intent.input, commandId, previewId });
        case "shot.edit":
            return updateDramaShotCommand(projectId, intent.id, { ...intent.input, commandId, previewId });
        case "chapter.edit":
            return updateDramaChapterCommand(projectId, intent.id, { ...intent.input, commandId, previewId });
        case "episode.edit":
            return updateDramaEpisodeCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.edit":
            return updateDramaCastCommand(projectId, intent.id, { ...intent.input, commandId, previewId });
        case "settings.edit":
            return updateDramaSettingsCommand(projectId, { ...intent.input, commandId, previewId });
        case "cast.look.create":
            return addDramaCastLookCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.look.edit":
            return updateDramaCastLookCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.voice.set":
            return setDramaCastVoiceCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.voice.clear":
            return clearDramaCastVoiceCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.image.set":
            return setDramaCastImageCommand(projectId, intent.id, { ...intent.input, commandId });
    }
}
async function applyRecord(record: PendingDramaEdit, context: ReturnType<typeof scope>) {
    try {
        assertSuiteCommandSource(record.projectId, record.sourceContext);
        const result = await send(record);
        assertScope(context);
        if (!["accepted", "applied", "rejected"].includes(result.command.state)) throw new Error("保存仍在处理中，请稍后查询结果");
        await records.removeItem(record.key);
        changed();
        if (result.command.state === "rejected") throw new Error("上次修改未被保存，输入仍保留，请检查后重新保存");
        return result;
    } catch (reason) {
        if (reason instanceof ApiError && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === record.commandId && reason.details.operation === record.intent.operation) {
            await records.removeItem(record.key);
            changed();
        }
        throw reason;
    }
}
export async function saveDramaReferenceSelection(projectId: string, episodeId: string, index: number, input: Parameters<typeof updateDramaSegmentReferences>[3]) {
    if (!useUserStore.getState().platformIdentity) return updateDramaSegmentReferences(projectId, episodeId, index, input);
    return requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "segment.edit", episodeId, index, input }));
}

export async function submitDramaEdit(projectId: string, intent: EditIntent, originalCommandId?: string) {
    const context = scope();
    const sourceContext = suiteCommandSource(projectId);
    assertScope(context);
    if (!useUserStore.getState().features.dramaEditor?.commandOperations.includes(intent.operation)) throw new Error("暂时无法保存此修改，请稍后重试");
    const target = intent.operation === "segment.edit" ? intent.input.expectedSegmentId || `${intent.episodeId}:${intent.index}` : intent.id;
    const key = JSON.stringify([context.session.scope, context.workspaceId, projectId, intent.operation, target]);
    if (active.has(key)) throw new Error("正在保存，请稍候");
    active.add(key);
    try {
        const prior = await records.getItem<PendingDramaEdit>(key);
        assertScope(context);
        if (prior && JSON.stringify(prior.intent) !== JSON.stringify(intent)) throw new Error("上次保存的结果尚未确认，请先查询保存结果");
        if (prior && originalCommandId && prior.commandId !== originalCommandId) throw new Error("这项内容还有未确认的保存，请先查询保存结果");
        const externalKey = originalCommandId ? archiveKey(context, projectId, originalCommandId) : undefined;
        const archived = externalKey ? await archives.getItem<ArchivedDramaEdit>(externalKey) : null;
        assertScope(context);
        if (archived && (JSON.stringify(archived.record.intent) !== JSON.stringify(intent) || archived.record.key !== key)) throw new Error("上次导入的内容不能更改，请先完成该次导入");
        if (archived?.previewRejected) throw previewRejection(archived.record, archived.previewRejected.message, archived.previewRejected.reason);
        const record =
            prior ||
            archived?.record ||
            (JSON.parse(JSON.stringify({ version: 1, userScope: context.session.scope, workspaceId: context.workspaceId, projectId, sourceContext, commandId: originalCommandId || createClientUUID(), intent, key })) as PendingDramaEdit);
        assertSuiteCommandSource(projectId, record.sourceContext);
        const impact = saveImpact(record.intent);
        if (!prior && !archived && impact && useUserStore.getState().features.dramaEditor?.previewOperations?.includes(intent.operation)) {
            let denied: { message: string; reason?: string } | undefined;
            try {
                const preview = await previewDramaSaveImpact(projectId, impact, context.session.signal);
                assertScope(context);
                if (!preview.allowed)
                    denied = {
                        message:
                            preview.dependencies
                                .map((item) => item.message)
                                .filter(Boolean)
                                .join("；") || "暂时无法保存此修改，请检查相关内容后重试",
                        reason: "drama_save_preview_rejected",
                    };
                else if (!preview.previewId) throw new Error("保存前检查未完成，修改尚未提交，请重试");
                else record.previewId = preview.previewId;
            } catch (reason) {
                if (reason instanceof ApiError && reason.status && reason.status >= 400 && reason.status < 500 && !reason.retryable) denied = { message: reason.message, reason: reason.reason };
                else throw reason;
            }
            if (denied) {
                assertScope(context);
                if (externalKey) await archives.setItem(externalKey, { version: 1, record, terminal: "rejected", previewRejected: denied } satisfies ArchivedDramaEdit);
                throw previewRejection(record, denied.message, denied.reason);
            }
        }
        if (externalKey && !archived) await archives.setItem(externalKey, { version: 1, record } satisfies ArchivedDramaEdit);
        await records.setItem(key, record);
        changed();
        assertScope(context);
        try {
            const result = await applyRecord(record, context);
            if (externalKey) await archives.setItem(externalKey, { version: 1, record, terminal: "applied" } satisfies ArchivedDramaEdit).catch(() => {});
            return result;
        } catch (reason) {
            if (externalKey && reason instanceof ApiError && reason.details?.commandState === "rejected" && reason.details.commandId === record.commandId && reason.details.operation === record.intent.operation)
                await archives.setItem(externalKey, { version: 1, record, terminal: "rejected" } satisfies ArchivedDramaEdit).catch(() => {});
            throw reason;
        }
    } finally {
        active.delete(key);
    }
}
export async function acknowledgeDramaEdit(projectId: string, commandId: string): Promise<void> {
    const context = scope();
    assertScope(context);
    const key = archiveKey(context, projectId, commandId);
    const archived = await archives.getItem<ArchivedDramaEdit>(key);
    assertScope(context);
    if (!archived) return;
    if (!archived.terminal) throw new Error("保存结果尚未确认，暂时不能清除记录");
    const pending = await records.getItem<PendingDramaEdit>(archived.record.key);
    assertScope(context);
    if (pending?.commandId === commandId) throw new Error("保存结果尚未确认，暂时不能清除记录");
    await archives.removeItem(key);
    assertScope(context);
}
export async function listPendingDramaEdits(projectId: string) {
    const context = scope();
    assertScope(context);
    const values: PendingDramaEdit[] = [];
    await records.iterate<PendingDramaEdit, void>((value) => {
        if (value?.version === 1 && value.userScope === context.session.scope && value.workspaceId === context.workspaceId && value.projectId === projectId) values.push(value);
    });
    assertScope(context);
    return values;
}
export async function recoverDramaEdit(record: PendingDramaEdit, replay: boolean): Promise<DramaEditCommandResult | null> {
    const context = scope();
    assertScope(context);
    assertSuiteCommandSource(record.projectId, record.sourceContext);
    if (record.userScope !== context.session.scope || record.workspaceId !== context.workspaceId) throw new Error("请切回保存时使用的账号和空间后继续");
    if (active.has(record.key)) throw new Error("正在保存，请稍候");
    if (!replay) {
        const receipt = await getDramaCommand(record.commandId, record.projectId);
        assertScope(context);
        if (receipt.state === "rejected") {
            await records.removeItem(record.key);
            changed();
            throw new Error("上次修改未被保存，输入仍保留，请检查后重新保存");
        }
        if (!["accepted", "applied"].includes(receipt.state)) return null;
    }
    active.add(record.key);
    try {
        return await applyRecord(record, context);
    } finally {
        active.delete(record.key);
    }
}
export function requireCurrentEditResult(result: DramaEditCommandResult) {
    if (result.currentUnavailable) throw new ApiError("本次修改已保存，但当前内容暂时无法读取；输入已保留，请重新读取后核对", { status: 409, reason: "drama_saved_current_unavailable", details: { saved: true, receipt: result.receipt } });
    if (result.supersededSinceApply) throw new ApiError("本次修改已保存，但内容随后再次变化；当前输入保留供比较，请勿直接覆盖", { status: 409, reason: "drama_saved_then_changed", details: { saved: true, receipt: result.receipt } });
    return result;
}
