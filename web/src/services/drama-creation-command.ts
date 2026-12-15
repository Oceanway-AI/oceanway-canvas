import localforage from "localforage";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { dramaEditDraftKey } from "@/lib/drama/edit-draft-store";
import { useUserStore } from "@/stores/use-user-store";
import { createDrama, saveDramaDraft, prepareDramaCreationInput, getDramaCommand, getDrama, type CreateDramaInput, type DramaCommandReceipt } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";

const records = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_creation_commands" });
type Session = ReturnType<typeof captureUserSession>;
export type DramaCreationCommand = { version: 1; draftId: string; workspaceId: string; input: CreateDramaInput };
export function dramaCreationCommandKey(session: Session, workspaceId: string, draftId: string) {
    return dramaEditDraftKey(session.scope, workspaceId, "creation", draftId || "new");
}
function assertScope(session: Session, workspaceId: string) {
    assertCurrentUserSession(session);
    if ((useUserStore.getState().workspaceContext?.workspaceId || "") !== workspaceId) throw new DOMException("付款空间已切换，请返回原空间恢复", "AbortError");
}
export async function readDramaCreationCommand(key: string, session: Session, workspaceId: string) {
    assertScope(session, workspaceId);
    const value = await records.getItem<DramaCreationCommand>(key);
    assertScope(session, workspaceId);
    return value?.version === 1 && value.input?.commandId && value.workspaceId === workspaceId ? value : null;
}
export function makeDramaCreationCommand(draftId: string, workspaceId: string, input: CreateDramaInput): DramaCreationCommand {
    return { version: 1, draftId, workspaceId, input: JSON.parse(JSON.stringify(prepareDramaCreationInput(input))) as CreateDramaInput };
}
function operation(record: DramaCreationCommand) {
    return record.input.start ? "production.start" : record.draftId ? "draft.save" : "draft.create";
}
function assertOriginalReceipt(receipt: DramaCommandReceipt, record: DramaCreationCommand) {
    if (receipt.commandId !== record.input.commandId || receipt.operation !== operation(record) || receipt.workspaceId !== record.workspaceId || (record.draftId && receipt.projectId !== record.draftId)) throw new Error("提交结果暂时无法确认");
}
export function isRejectedDramaCreationCommand(reason: unknown, record: DramaCreationCommand) {
    return reason instanceof ApiError && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === record.input.commandId && reason.details.operation === operation(record);
}
async function clearCommand(key: string, session: Session, record: DramaCreationCommand) {
    assertScope(session, record.workspaceId);
    const saved = await records.getItem<DramaCreationCommand>(key);
    assertScope(session, record.workspaceId);
    if (saved?.input.commandId === record.input.commandId) await records.removeItem(key);
}
export async function submitDramaCreationCommand(key: string, session: Session, record: DramaCreationCommand) {
    assertScope(session, record.workspaceId);
    let stored = false,
        attempted = false;
    try {
        await records.setItem(key, record);
        stored = true;
        assertScope(session, record.workspaceId);
        attempted = true;
        const result = record.draftId ? await saveDramaDraft(record.draftId, record.input, true) : await createDrama(record.input, true);
        assertScope(session, record.workspaceId);
        await clearCommand(key, session, record);
        return result;
    } catch (reason) {
        if (stored && !attempted) {
            try {
                const saved = await records.getItem<DramaCreationCommand>(key);
                if (saved?.input.commandId === record.input.commandId) await records.removeItem(key);
            } catch {
                // Preserve the original record when local cleanup cannot be confirmed.
            }
        }
        if (isRejectedDramaCreationCommand(reason, record)) await clearCommand(key, session, record);
        throw reason;
    }
}
export async function recoverDramaCreationCommand(key: string, session: Session, record: DramaCreationCommand, signal?: AbortSignal) {
    assertScope(session, record.workspaceId);
    const receipt = await getDramaCommand(record.input.commandId!, record.draftId || undefined, signal);
    signal?.throwIfAborted();
    assertScope(session, record.workspaceId);
    assertOriginalReceipt(receipt, record);
    if ((receipt.state === "accepted" || receipt.state === "applied") && receipt.projectId) {
        const summary = await getDrama(receipt.projectId, signal);
        signal?.throwIfAborted();
        assertScope(session, record.workspaceId);
        if (summary.project.id !== receipt.projectId) throw new Error("提交结果与作品不匹配");
        await clearCommand(key, session, record);
        return { receipt, summary };
    }
    if (receipt.state === "rejected") await clearCommand(key, session, record);
    return { receipt };
}
export async function observeDramaCreationCommand(key: string, session: Session, record: DramaCreationCommand, options: { signal?: AbortSignal; retryDelays?: readonly number[]; timeoutMs?: number } = {}) {
    const { signal, retryDelays = [0, 1000, 3000], timeoutMs = 8000 } = options;
    for (const delay of retryDelays) {
        signal?.throwIfAborted();
        if (delay)
            await new Promise<void>((resolve, reject) => {
                const abort = () => {
                    clearTimeout(timer);
                    reject(signal?.reason);
                };
                const timer = setTimeout(() => {
                    signal?.removeEventListener("abort", abort);
                    resolve();
                }, delay);
                signal?.addEventListener("abort", abort, { once: true });
            });
        const controller = new AbortController();
        const abort = () => controller.abort(signal?.reason);
        signal?.addEventListener("abort", abort, { once: true });
        const timer = setTimeout(() => controller.abort(new DOMException("读取超时", "TimeoutError")), timeoutMs);
        let rejectAborted: (() => void) | undefined;
        try {
            const result = await Promise.race([
                recoverDramaCreationCommand(key, session, record, controller.signal),
                new Promise<never>((_resolve, reject) => {
                    rejectAborted = () => reject(controller.signal.reason);
                    controller.signal.addEventListener("abort", rejectAborted, { once: true });
                    if (controller.signal.aborted) rejectAborted();
                }),
            ]);
            if (result.summary || result.receipt.state === "rejected") return result;
        } catch {
            signal?.throwIfAborted();
            assertScope(session, record.workspaceId);
        } finally {
            clearTimeout(timer);
            if (rejectAborted) controller.signal.removeEventListener("abort", rejectAborted);
            signal?.removeEventListener("abort", abort);
        }
    }
    return null;
}
export async function forgetRejectedDramaCreationCommand(key: string, session: Session, record: DramaCreationCommand) {
    assertScope(session, record.workspaceId);
    const receipt = await getDramaCommand(record.input.commandId!, record.draftId || undefined);
    assertScope(session, record.workspaceId);
    assertOriginalReceipt(receipt, record);
    if (receipt.state !== "rejected") throw new Error("请先确认上次提交的结果，暂时不能清除记录");
    await clearCommand(key, session, record);
}
