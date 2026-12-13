import localforage from "localforage";
import { assertSuiteCommandSource, suiteCommandSource } from "@/services/suite-source-context";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { createClientUUID } from "@/lib/client-id";
import { dramaEditDraftKey } from "@/lib/drama/edit-draft-store";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { getDramaCommand, requestDramaPromptCandidate, type DramaSegment, type DramaModelChoice } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";

const pending = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_prompt_candidates" });
export type DramaPromptCandidateRecord = { version: 1; projectId: string; episodeId: string; segmentIndex: number; source: string; sourceContext?: string; jobId?: string; input: Parameters<typeof requestDramaPromptCandidate>[3] };
type Session = ReturnType<typeof captureUserSession>;
export function dramaCandidateNotAdmitted(reason: unknown, commandId: string) {
    return reason instanceof ApiError && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === commandId && reason.details.operation === "segment.prompt_candidate";
}
function assertScope(key: string, session: Session) {
    assertCurrentUserSession(session);
    const [scope, workspace] = JSON.parse(key) as string[];
    if (scope !== session.scope || workspace !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换，请重新打开原作品", "AbortError");
}
export function dramaPromptCandidateKey(session: Session, workspaceId: string, projectId: string, segmentId: string) {
    return dramaEditDraftKey(session.scope, workspaceId, projectId, `candidate:${segmentId}`);
}
export async function readDramaPromptCandidate(key: string, session: Session) {
    assertScope(key, session);
    const record = await pending.getItem<DramaPromptCandidateRecord>(key);
    assertScope(key, session);
    return record?.version === 1 && record.input?.commandId && record.projectId && record.episodeId ? record : null;
}
export async function clearDramaPromptCandidate(key: string, session: Session) {
    assertScope(key, session);
    await pending.removeItem(key);
}
export function createDramaPromptCandidate(input: { projectId: string; episodeId: string; segment: DramaSegment; prompt: string; instruction: string; model: DramaModelChoice; source: string }): DramaPromptCandidateRecord {
    const currentPrompt = input.prompt.trim(),
        instruction = input.instruction.trim();
    if (!currentPrompt || !instruction) throw new Error("请填写原提示词和修改要求");
    if (Array.from(currentPrompt).length > 12000 || Array.from(instruction).length > 2000) throw new Error("原提示词最多12000字，修改要求最多2000字");
    if (!input.model.logicalModelId && !input.model.modelKey) throw new Error("请先选择提示词文本模型");
    return {
        version: 1,
        projectId: input.projectId,
        episodeId: input.episodeId,
        segmentIndex: input.segment.index,
        source: input.source,
        sourceContext: suiteCommandSource(input.projectId),
        input: { commandId: createClientUUID(), expectedSegmentId: input.segment.id, expectedRevision: input.segment.revision, currentPrompt, instruction, model: input.model },
    };
}
/** Persist the original intent before a billable request. A retry reuses this exact record. */
export async function submitDramaPromptCandidate(key: string, session: Session, record: DramaPromptCandidateRecord, signal: AbortSignal) {
    assertScope(key, session);
    assertSuiteCommandSource(record.projectId, record.sourceContext);
    await pending.setItem(key, record);
    assertScope(key, session);
    let result: Awaited<ReturnType<typeof requestDramaPromptCandidate>>;
    try {
        assertSuiteCommandSource(record.projectId, record.sourceContext);
        result = await requestDramaPromptCandidate(record.projectId, record.episodeId, record.segmentIndex, record.input, signal);
    } catch (reason) {
        if (dramaCandidateNotAdmitted(reason, record.input.commandId)) await pending.removeItem(key);
        throw reason;
    }
    if (result.command.state === "rejected") {
        await pending.removeItem(key);
        throw new ApiError("原候选请求已被拒绝，请修正后重新提交", { details: { admitted: false, commandState: "rejected", commandId: record.input.commandId, operation: "segment.prompt_candidate" } });
    }
    if (!["accepted", "applied"].includes(result.command.state) || !result.jobId) return record;
    const accepted = { ...record, jobId: result.jobId };
    await pending.setItem(key, accepted);
    assertScope(key, session);
    return accepted;
}
/** Reopening only reads the original command. A missing receipt never submits another write. */
export async function recoverDramaPromptCandidate(key: string, session: Session, record: DramaPromptCandidateRecord, signal: AbortSignal) {
    assertScope(key, session);
    assertSuiteCommandSource(record.projectId, record.sourceContext);
    if (record.jobId) return record;
    const receipt = await getDramaCommand(record.input.commandId, record.projectId, signal);
    const result = receipt.result as { jobId?: unknown } | undefined;
    if (receipt.state === "rejected") {
        await pending.removeItem(key);
        throw new ApiError("原候选请求已被拒绝，请修正后重新提交", { details: { admitted: false, commandState: "rejected", commandId: record.input.commandId, operation: "segment.prompt_candidate" } });
    }
    if (typeof result?.jobId !== "string") return record;
    const accepted = { ...record, jobId: result.jobId };
    await pending.setItem(key, accepted);
    assertScope(key, session);
    return accepted;
}
