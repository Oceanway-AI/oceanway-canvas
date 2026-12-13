import localforage from "localforage";
import * as api from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { createClientUUID } from "@/lib/client-id";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { assertSuiteCommandSource, suiteCommandSource } from "@/services/suite-source-context";

type StructureIntent =
    | { operation: "shot.first"; id: string; input: Omit<api.DramaFirstShotInput, "commandId"> }
    | { operation: "episode.create"; id: string; input: Omit<Parameters<typeof api.addDramaEpisodeCommand>[1], "commandId"> }
    | { operation: "episode.delete"; id: string; input: Omit<Parameters<typeof api.deleteDramaEpisodeCommand>[2], "commandId"> }
    | { operation: "chapters.produce"; id: string; input: Omit<Parameters<typeof api.produceDramaChaptersCommand>[1], "commandId"> }
    | { operation: "shot.insert"; id: string; input: Omit<Parameters<typeof api.insertDramaShotCommand>[2], "commandId"> }
    | { operation: "shot.delete"; id: string; input: Omit<Parameters<typeof api.deleteDramaShotCommand>[2], "commandId"> }
    | { operation: "cast.look.delete"; id: string; input: Omit<Parameters<typeof api.deleteDramaCastLookCommand>[2], "commandId"> };
type ProductionIntent =
    | { operation: "segment.video.reprocess"; id: string; episodeId: string; index: number; input: Omit<Parameters<typeof api.reprocessDramaSegmentVideoCommand>[3], "commandId"> }
    | { operation: "project.delete"; id: string; input: Omit<Parameters<typeof api.deleteDramaCommand>[1], "commandId"> }
    | { operation: "cast.import"; id: string; input: Omit<Parameters<typeof api.importDramaCastCommand>[1], "commandId"> }
    | { operation: "job.cancel"; id: string; input: Omit<Parameters<typeof api.cancelDramaJobCommand>[2], "commandId"> }
    | { operation: "bible.regenerate_truncated"; id: string; input: Omit<Parameters<typeof api.regenerateTruncatedBibleCommand>[1], "commandId"> }
    | { operation: "production.mode"; id: string; input: Omit<Parameters<typeof api.setDramaModeCommand>[1], "commandId"> }
    | { operation: "media.release"; id: string; input: Omit<Parameters<typeof api.releaseDramaMediaCommand>[1], "commandId"> }
    | { operation: "retry_failed"; id: string; input: Omit<Parameters<typeof api.retryFailedDramaCommand>[1], "commandId"> };
type AdoptionIntent =
    | { operation: "segment.take.restore"; id: string; episodeId: string; index: number; input: Omit<Parameters<typeof api.restoreDramaSegmentTakeCommand>[3], "commandId"> }
    | { operation: "segment.video.adopt"; id: string; episodeId: string; index: number; input: Omit<Parameters<typeof api.adoptDramaSegmentVideoCommand>[3], "commandId"> };
type Intent = StructureIntent | ProductionIntent | AdoptionIntent;
export type WorkspaceCommandResult = api.DramaStructureCommandResult | api.DramaCommandReceipt | api.DramaAdoptionCommandResult;
export type PendingWorkspaceCommand = { version: 1; key: string; userScope: string; workspaceId: string; projectId: string; commandId: string; sourceContext?: string; intent: Intent };
const records = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_workspace_commands" });
const active = new Set<string>();
const listeners = new Set<() => void>();
export const subscribeDramaWorkspaceCommands = (listener: () => void) => {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
};
const changed = () => {
    for (const listener of listeners) listener();
};
const scope = () => ({ session: captureUserSession(), workspaceId: useUserStore.getState().workspaceContext?.workspaceId || "" });
function assertScope(context: ReturnType<typeof scope>) {
    assertCurrentUserSession(context.session);
    if (context.workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
}
function send(record: PendingWorkspaceCommand): Promise<WorkspaceCommandResult> {
    const { intent, projectId, commandId } = record;
    assertSuiteCommandSource(projectId, record.sourceContext);
    switch (intent.operation) {
        case "shot.first":
            return api.createDramaFirstShotCommand(projectId, intent.id, { ...intent.input, commandId });
        case "segment.video.reprocess":
            return api.reprocessDramaSegmentVideoCommand(projectId, intent.episodeId, intent.index, { ...intent.input, commandId });
        case "segment.take.restore":
            return api.restoreDramaSegmentTakeCommand(projectId, intent.episodeId, intent.index, { ...intent.input, commandId });
        case "segment.video.adopt":
            return api.adoptDramaSegmentVideoCommand(projectId, intent.episodeId, intent.index, { ...intent.input, commandId });
        case "project.delete":
            return api.deleteDramaCommand(projectId, { ...intent.input, commandId });
        case "cast.import":
            return api.importDramaCastCommand(projectId, { ...intent.input, commandId });
        case "job.cancel":
            return api.cancelDramaJobCommand(projectId, intent.id, { ...intent.input, commandId });
        case "bible.regenerate_truncated":
            return api.regenerateTruncatedBibleCommand(projectId, { ...intent.input, commandId });
        case "episode.create":
            return api.addDramaEpisodeCommand(projectId, { ...intent.input, commandId });
        case "episode.delete":
            return api.deleteDramaEpisodeCommand(projectId, intent.id, { ...intent.input, commandId });
        case "chapters.produce":
            return api.produceDramaChaptersCommand(projectId, { ...intent.input, commandId });
        case "shot.insert":
            return api.insertDramaShotCommand(projectId, intent.id, { ...intent.input, commandId });
        case "shot.delete":
            return api.deleteDramaShotCommand(projectId, intent.id, { ...intent.input, commandId });
        case "cast.look.delete":
            return api.deleteDramaCastLookCommand(projectId, intent.id, { ...intent.input, commandId });
        case "production.mode":
            return api.setDramaModeCommand(projectId, { ...intent.input, commandId });
        case "media.release":
            return api.releaseDramaMediaCommand(projectId, { ...intent.input, commandId });
        case "retry_failed":
            return api.retryFailedDramaCommand(projectId, { ...intent.input, commandId });
        default:
            throw new Error("此操作已退出当前制作流程，请先查看原命令结果。");
    }
}
async function apply(record: PendingWorkspaceCommand, context: ReturnType<typeof scope>) {
    try {
        const result = await send(record);
        assertScope(context);
        const receipt = "command" in result ? result.command : result;
        if (!["accepted", "applied", "rejected"].includes(receipt.state)) throw new Error("提交仍在处理中，请稍后查询结果");
        await records.removeItem(record.key);
        changed();
        if (receipt.state === "rejected") throw new Error("上次提交未被接受，请检查内容后重新提交");
        return result;
    } catch (reason) {
        if (reason instanceof ApiError && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === record.commandId && reason.details.operation === record.intent.operation) {
            await records.removeItem(record.key);
            changed();
        }
        throw reason;
    }
}
export function submitDramaWorkspaceCommand(projectId: string, intent: StructureIntent): Promise<api.DramaStructureCommandResult>;
export function submitDramaWorkspaceCommand(projectId: string, intent: ProductionIntent): Promise<api.DramaCommandReceipt>;
export function submitDramaWorkspaceCommand(projectId: string, intent: AdoptionIntent): Promise<api.DramaAdoptionCommandResult>;
export async function submitDramaWorkspaceCommand(projectId: string, intent: Intent): Promise<WorkspaceCommandResult> {
    const context = scope();
    const sourceContext = suiteCommandSource(projectId);
    assertScope(context);
    if (!useUserStore.getState().features.dramaEditor?.commandOperations.includes(intent.operation)) throw new Error("暂时无法执行此操作，请稍后重试");
    const key = JSON.stringify([context.session.scope, context.workspaceId, projectId, intent.operation, intent.id]);
    if (active.has(key)) throw new Error("正在提交，请稍候");
    active.add(key);
    try {
        const prior = await records.getItem<PendingWorkspaceCommand>(key);
        assertScope(context);
        if (prior && JSON.stringify(prior.intent) !== JSON.stringify(intent)) throw new Error("上次操作的结果尚未确认，请先查询结果");
        const record = prior || (JSON.parse(JSON.stringify({ version: 1, key, userScope: context.session.scope, workspaceId: context.workspaceId, projectId, sourceContext, commandId: createClientUUID(), intent })) as PendingWorkspaceCommand);
        await records.setItem(key, record);
        changed();
        assertScope(context);
        return await apply(record, context);
    } finally {
        active.delete(key);
    }
}
export async function listPendingDramaWorkspaceCommands(projectId: string) {
    const context = scope();
    assertScope(context);
    const result: PendingWorkspaceCommand[] = [];
    await records.iterate<PendingWorkspaceCommand, void>((value) => {
        if (value?.version === 1 && value.userScope === context.session.scope && value.workspaceId === context.workspaceId && (!projectId || value.projectId === projectId)) result.push(value);
    });
    assertScope(context);
    return result;
}
export async function recoverDramaWorkspaceCommand(record: PendingWorkspaceCommand, replay: boolean) {
    const context = scope();
    assertScope(context);
    assertSuiteCommandSource(record.projectId, record.sourceContext);
    if (record.userScope !== context.session.scope || record.workspaceId !== context.workspaceId) throw new Error("请切回提交时使用的账号和空间后继续");
    if (active.has(record.key)) throw new Error("正在处理上次提交，请稍候");
    active.add(record.key);
    try {
        if (!replay) {
            const receipt = await api.getDramaCommand(record.commandId, record.projectId);
            assertScope(context);
            if (receipt.state === "rejected") {
                await records.removeItem(record.key);
                changed();
                throw new Error("上次提交未被接受，请检查内容后重新提交");
            }
            if (!["accepted", "applied"].includes(receipt.state)) return null;
        }
        return await apply(record, context);
    } finally {
        active.delete(record.key);
    }
}
