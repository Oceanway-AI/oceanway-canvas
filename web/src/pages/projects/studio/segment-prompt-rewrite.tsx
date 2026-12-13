import { Button, Input } from "antd";
import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { getDramaJob, type DramaEditBaseline, type DramaModelChoice, type DramaSegment } from "@/services/api/drama";
import {
    clearDramaPromptCandidate,
    createDramaPromptCandidate,
    dramaCandidateNotAdmitted,
    dramaPromptCandidateKey,
    readDramaPromptCandidate,
    recoverDramaPromptCandidate,
    submitDramaPromptCandidate,
    type DramaPromptCandidateRecord,
} from "@/services/drama-prompt-rewrite";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";

export function SegmentPromptRewrite({
    projectId,
    episodeId,
    segment,
    prompt,
    model,
    disabled,
    onApply,
}: {
    projectId: string;
    episodeId: string;
    segment: DramaSegment;
    prompt: string;
    model: DramaModelChoice;
    disabled: boolean;
    onApply: (prompt: string, baseline: DramaEditBaseline) => Promise<unknown>;
}) {
    const userId = useUserStore((state) => state.user?.id);
    const supported = useUserStore((state) => state.features.dramaEditor?.contractVersion === 1 && state.features.dramaEditor.budgetedPromptRewrite && state.features.dramaEditor.commandOperations.includes("segment.prompt_candidate"));
    const workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const session = useMemo(() => captureUserSession(), [userId, workspaceId]);
    const key = dramaPromptCandidateKey(session, workspaceId, projectId, segment.id);
    const [instruction, setInstruction] = useState("");
    const [record, setRecord] = useState<DramaPromptCandidateRecord | null>(null);
    const [busy, setBusy] = useState(false);
    const [applying, setApplying] = useState(false);
    const [ready, setReady] = useState(false);
    const [loadAttempt, setLoadAttempt] = useState(0);
    const [missingReceipt, setMissingReceipt] = useState(false);
    const [error, setError] = useState("");
    const abortRef = useRef<AbortController | null>(null);
    const currentSource = JSON.stringify([prompt, segment.revision, segment.request]);
    useEffect(() => {
        const controller = new AbortController();
        abortRef.current = controller;
        setRecord(null);
        setReady(false);
        setError("");
        if (!key) {
            setReady(true);
            return () => controller.abort();
        }
        void readDramaPromptCandidate(key, session)
            .then(async (saved) => {
                if (controller.signal.aborted) return;
                setReady(true);
                if (!saved) return;
                setRecord(saved);
                setInstruction(saved.input.instruction);
                try {
                    const recovered = await recoverDramaPromptCandidate(key, session, saved, controller.signal);
                    if (!controller.signal.aborted) setRecord(recovered);
                } catch (reason) {
                    if (dramaCandidateNotAdmitted(reason, saved.input.commandId) && !controller.signal.aborted) setRecord(null);
                    if (!controller.signal.aborted) {
                        setMissingReceipt(reason instanceof ApiError && reason.status === 404);
                        setError("上次修改的结果尚未确认，可查询进度或继续上次提交");
                    }
                }
            })
            .catch((reason) => {
                if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "读取候选记录失败");
            });
        return () => {
            controller.abort();
            abortRef.current?.abort();
        };
    }, [key, session, loadAttempt]);
    const job = useQuery({
        queryKey: ["drama-candidate", session.scope, workspaceId, projectId, record?.jobId],
        queryFn: ({ signal }) => getDramaJob(projectId, record!.jobId!, signal),
        enabled: Boolean(record?.jobId),
        refetchInterval: ({ state }) => (!state.data || ["queued", "running"].includes(state.data.job.status) ? 2500 : false),
    });
    const candidate = job.data?.candidate;
    const terminal = Boolean(job.data && !["queued", "running"].includes(job.data.job.status));
    const unsettled = Boolean(record && (!record.jobId || !terminal));
    const stale = Boolean(candidate?.stale || (record && record.source !== currentSource));
    const clear = async () => {
        if (key) await clearDramaPromptCandidate(key, session);
        setRecord(null);
        setMissingReceipt(false);
        setError("");
    };
    const submit = async (retry = false) => {
        if (!supported) {
            setError("暂时无法使用 AI 修改提示词，请稍后重试");
            return;
        }
        if (!key) {
            setError("登录状态尚未确认，暂未提交修改");
            return;
        }
        setBusy(true);
        setError("");
        const controller = new AbortController();
        abortRef.current = controller;
        let intent: DramaPromptCandidateRecord | null = null;
        try {
            intent = retry && record ? record : createDramaPromptCandidate({ projectId, episodeId, segment, prompt: candidate && !stale ? candidate.candidateText : prompt, instruction, model, source: currentSource });
            setRecord(intent);
            setMissingReceipt(false);
            const accepted = await submitDramaPromptCandidate(key, session, intent, controller.signal);
            if (!controller.signal.aborted) setRecord(accepted);
        } catch (reason) {
            if (intent && dramaCandidateNotAdmitted(reason, intent.input.commandId) && !controller.signal.aborted) setRecord(null);
            if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "修改结果尚未确认，请稍后查询进度");
        } finally {
            if (!controller.signal.aborted) setBusy(false);
        }
    };
    const recover = async () => {
        if (!key || !record) return;
        setBusy(true);
        setError("");
        const controller = new AbortController();
        abortRef.current = controller;
        try {
            const next = await recoverDramaPromptCandidate(key, session, record, controller.signal);
            if (!controller.signal.aborted) setRecord(next);
        } catch (reason) {
            if (!controller.signal.aborted) {
                if (dramaCandidateNotAdmitted(reason, record.input.commandId)) setRecord(null);
                setMissingReceipt(reason instanceof ApiError && reason.status === 404);
                setError(reason instanceof Error ? reason.message : "修改结果尚未确认，请稍后查询进度");
            }
        } finally {
            if (!controller.signal.aborted) setBusy(false);
        }
    };
    const apply = async () => {
        if (!record?.jobId || !candidate || stale || candidate.validationIssues.length) return;
        setApplying(true);
        setError("");
        try {
            assertCurrentUserSession(session);
            await onApply(candidate.candidateText, { candidateJobId: record.jobId, expectedRevision: candidate.baseRevision, expectedSegmentId: candidate.baseSegmentId });
            await clear();
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "采用失败，候选仍保留");
        } finally {
            setApplying(false);
        }
    };
    return (
        <details className="drama-prompt-candidate">
            <summary>让 AI 按要求修改</summary>
            <div className="mt-3 flex flex-col gap-3">
                {!ready && error ? (
                    <Button size="small" onClick={() => setLoadAttempt((value) => value + 1)}>
                        重新读取修改进度
                    </Button>
                ) : null}
                <Input.TextArea aria-label="提示词修改要求" value={instruction} maxLength={2000} rows={3} disabled={busy || applying || unsettled} onChange={(event) => setInstruction(event.target.value)} placeholder="描述希望修改的内容" />
                {candidate?.candidateText ? <Input.TextArea aria-label="AI 修改候选" value={candidate.candidateText} readOnly rows={8} /> : null}
                {unsettled ? <p role="status">{record?.jobId ? "正在读取修改进度" : "上次提交的结果尚未确认"}</p> : null}
                {!supported ? <p role="status">暂时无法使用 AI 修改提示词，已提交的任务仍可查看。</p> : null}
                {stale ? <p role="status">本段内容已变化，候选不可直接采用。</p> : null}
                {candidate?.validationIssues.length ? <p role="alert">{candidate.validationIssues.join("；")}</p> : null}
                {error || job.error || job.data?.job.error ? (
                    <p role="alert" className="drama-sg-note is-error">
                        {error || job.error?.message || job.data?.job.error}
                    </p>
                ) : null}
                <div className="flex flex-wrap gap-2">
                    {!unsettled ? (
                        <Button loading={busy} disabled={!supported || !ready || disabled || applying || !prompt.trim() || !instruction.trim()} onClick={() => void submit()}>
                            生成修改候选
                        </Button>
                    ) : !record?.jobId ? (
                        <>
                            <Button loading={busy} onClick={() => void recover()}>
                                查询进度
                            </Button>
                            <Button disabled={!supported || busy || disabled} onClick={() => void submit(true)}>
                                {missingReceipt ? "继续上次提交" : "继续处理"}
                            </Button>
                        </>
                    ) : (
                        <Button onClick={() => void job.refetch()}>刷新进度</Button>
                    )}
                    {candidate?.candidateText ? (
                        <Button type="primary" loading={applying} disabled={disabled || busy || applying || stale || candidate.validationIssues.length > 0 || job.data?.job.status !== "succeeded"} onClick={() => void apply()}>
                            采用这版提示词
                        </Button>
                    ) : null}
                    {terminal ? (
                        <Button disabled={busy || applying} onClick={() => void clear().catch((reason) => setError(String(reason)))}>
                            放弃候选
                        </Button>
                    ) : null}
                </div>
            </div>
        </details>
    );
}
