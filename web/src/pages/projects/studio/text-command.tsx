import localforage from "localforage";
import { Button } from "antd";
import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { createClientUUID } from "@/lib/client-id";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { getDramaCommand, previewDramaAction, rewriteDramaEpisodeCommand, writeDramaSegmentPromptsCommand, type DramaActionPreviewInput, type DramaTextCommandAccepted, type RewriteDramaEpisodeInput } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";
import { dramaFeedback, dramaFeedbackError, dramaPreviewMessages, isConfirmedPreviewRejection, SubmissionStatus } from "./command-feedback";

export type DramaTextIntent =
    | { operation: "segment.prompts"; episodeId: string; input: Omit<Parameters<typeof writeDramaSegmentPromptsCommand>[2], "commandId" | "previewId"> }
    | { operation: "episode.rewrite"; episodeId: string; input: RewriteDramaEpisodeInput & { expectedProductionRevision: number } };
type Record = { projectId: string; commandId: string; previewId?: string; intent: DramaTextIntent };
const store = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_text_commands" });
function previewInput(intent: DramaTextIntent): DramaActionPreviewInput {
    if (intent.operation === "segment.prompts")
        return {
            operation: intent.operation,
            target: { episodeId: intent.episodeId, segments: intent.input.segments },
            input: { onlySelected: true },
            expectedProductionRevision: intent.input.expectedProductionRevision,
            expectedEpisodeRevision: intent.input.expectedEpisodeRevision,
            expectedSegments: intent.input.expectedSegments,
            dispatchPolicy: "selected_only",
        };
    const { expectedProductionRevision, ...rewrite } = intent.input;
    return { operation: intent.operation, target: { episodeId: intent.episodeId }, input: { onlySelected: true, rewrite }, expectedProductionRevision, expectedEpisodeRevision: rewrite.revision, dispatchPolicy: "selected_only" };
}

export function useDramaTextCommand(projectId: string, slot: string, onAccepted: (episodeId: string) => void, automaticIntent?: DramaTextIntent | null) {
    const userId = useUserStore((state) => state.user?.id),
        workspace = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const operations = useUserStore((state) => state.features.dramaEditor?.commandOperations);
    const previewOperations = useUserStore((state) => state.features.dramaEditor?.previewOperations);
    const session = useMemo(() => captureUserSession(), [userId, workspace]);
    const key = JSON.stringify([session.scope, workspace, projectId, slot]);
    const identity = useRef({ key, version: 0 });
    if (identity.current.key !== key) identity.current = { key, version: identity.current.version + 1 };
    const generation = identity.current.version;
    const [loadedGeneration, setLoadedGeneration] = useState(-1);
    const [recordState, setRecord] = useState<Record | null>(null),
        [readyState, setReady] = useState(false),
        [busy, setBusy] = useState(false),
        [error, setError] = useState("");
    const mounted = useRef(true);
    const inFlight = useRef(false);
    const [checking, setChecking] = useState(false),
        [canContinue, setCanContinue] = useState(false);
    const [acceptedIntent, setAcceptedIntent] = useState<{ generation: number; key: string } | null>(null);
    const record = loadedGeneration === generation ? recordState : null;
    const ready = readyState && loadedGeneration === generation;
    const current = () => mounted.current && identity.current.key === key && identity.current.version === generation;
    const [loadAttempt, setLoadAttempt] = useState(0);
    const automaticKey = automaticIntent ? JSON.stringify(automaticIntent) : "";
    const latestAutomaticKey = useRef(automaticKey);
    latestAutomaticKey.current = automaticKey;
    const automatic = useMemo(() => (automaticKey ? (JSON.parse(automaticKey) as DramaTextIntent) : null), [automaticKey]);
    const submittedInput = acceptedIntent?.generation === generation && acceptedIntent.key === automaticKey;
    const preview = useQuery({
        queryKey: ["drama-text-preview", session.scope, workspace, projectId, automaticKey],
        queryFn: ({ signal }) => previewDramaAction(projectId, previewInput(automatic!), signal),
        enabled: ready && !record && !busy && !submittedInput && Boolean(automatic && previewOperations?.includes(automatic.operation)),
        staleTime: 15_000,
        retry: false,
    });
    const assertScope = () => {
        assertCurrentUserSession(session);
        if (!current()) throw new DOMException("制作对象已切换，请重新打开原文字操作", "AbortError");
        if ((useUserStore.getState().workspaceContext?.workspaceId || "") !== workspace) throw new DOMException("付款空间已切换", "AbortError");
    };
    useEffect(() => {
        let active = true;
        mounted.current = true;
        setRecord(null);
        setReady(false);
        setBusy(false);
        setError("");
        setChecking(false);
        setCanContinue(false);
        inFlight.current = false;
        if (session.scope === "guest") {
            setReady(true);
            setLoadedGeneration(generation);
            return;
        }
        void store
            .getItem<Record>(key)
            .then((value) => {
                assertScope();
                if (active && current()) {
                    setRecord(value?.commandId ? value : null);
                    setReady(true);
                    setLoadedGeneration(generation);
                }
            })
            .catch((reason) => {
                if (active && current()) setError("无法读取未完成的提交，请重试");
            });
        return () => {
            mounted.current = false;
            active = false;
        };
    }, [key, loadAttempt]);
    const clear = async () => {
        await store.removeItem(key);
        assertScope();
        if (current()) setRecord(null);
    };
    const send = (value: Record) => {
        if (!value.previewId) throw new Error("请先查询上次提交的状态");
        return value.intent.operation === "segment.prompts"
            ? writeDramaSegmentPromptsCommand(projectId, value.intent.episodeId, { ...value.intent.input, previewId: value.previewId, commandId: value.commandId })
            : rewriteDramaEpisodeCommand(projectId, value.intent.episodeId, { ...value.intent.input, previewId: value.previewId, commandId: value.commandId });
    };
    const accepted = async (value: Record, result: DramaTextCommandAccepted) => {
        if (result.command.state === "rejected") {
            await clear();
            throw new ApiError("未能提交，请检查模型与内容后再试", { details: { admitted: false, commandState: "rejected", commandId: value.commandId, operation: value.intent.operation } });
        }
        if (!["accepted", "applied"].includes(result.command.state)) throw new Error("提交结果待确认，请查询状态");
        if (current()) setAcceptedIntent({ generation, key: JSON.stringify(value.intent) });
        await clear();
        if (current()) onAccepted(value.intent.episodeId);
        return result;
    };
    const reject = async (reason: unknown, value: Record) => {
        if (reason instanceof ApiError && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === value.commandId && reason.details.operation === value.intent.operation) {
            await clear();
            return true;
        }
        return false;
    };
    const submit = async (intent: DramaTextIntent) => {
        if (!ready || record || inFlight.current) throw new Error("请先查询上次提交的状态");
        if (acceptedIntent?.generation === generation && acceptedIntent.key === JSON.stringify(intent)) throw new Error("已提交，请等待内容更新");
        if (!operations?.includes(intent.operation) || !previewOperations?.includes(intent.operation)) throw new Error("文字生成功能暂不可用");
        assertScope();
        inFlight.current = true;
        setBusy(true);
        setChecking(false);
        setCanContinue(false);
        setError("");
        const intentKey = JSON.stringify(intent);
        const frozenIntent = JSON.parse(intentKey) as DramaTextIntent;
        let value: Record | undefined;
        let storing = false,
            stored = false;
        const assertIntent = () => {
            assertScope();
            if (automaticKey === intentKey && latestAutomaticKey.current !== intentKey) throw new Error("内容已变化，请重新操作");
        };
        const refresh = async () => {
            assertIntent();
            const result = await previewDramaAction(projectId, previewInput(frozenIntent));
            assertIntent();
            return result;
        };
        try {
            const cached = automaticKey === intentKey ? preview.data : undefined;
            let quote = cached && (!cached.expiresAt || Date.parse(cached.expiresAt) > Date.now()) ? cached : await refresh();
            for (let attempt = 0; attempt < 2; attempt++) {
                assertIntent();
                if (!quote.allowed || !quote.previewId) throw new Error(dramaPreviewMessages(quote.dependencies)[0] || "请检查模型、预算和所选内容");
                if (quote.expiresAt && (!Number.isFinite(Date.parse(quote.expiresAt)) || Date.parse(quote.expiresAt) <= Date.now())) throw new Error("暂时无法提交，请稍后重试");
                value = { projectId, commandId: createClientUUID(), intent: frozenIntent, previewId: quote.previewId };
                storing = true;
                await store.setItem(key, value);
                stored = true;
                assertIntent();
                setRecord(value);
                let result: DramaTextCommandAccepted;
                try {
                    result = await send(value);
                } catch (reason) {
                    if (attempt === 0 && isConfirmedPreviewRejection(reason, value.commandId, value.intent.operation)) {
                        await reject(reason, value);
                        storing = false;
                        stored = false;
                        value = undefined;
                        quote = await refresh();
                        continue;
                    }
                    throw reason;
                }
                assertScope();
                return await accepted(value, result);
            }
            throw new Error("暂时无法提交，请稍后重试");
        } catch (reason) {
            const rejected = value ? await reject(reason, value) : false;
            const feedback = !stored ? (storing ? "无法保存提交记录，请检查浏览器存储后重试" : dramaFeedback(reason, "暂时无法提交，请稍后重试")) : rejected ? dramaFeedback(reason, "未能提交，请检查模型与内容后再试") : "提交结果待确认，请查询状态";
            if (current()) setError(!stored || rejected ? feedback : "");
            throw stored && !rejected ? new Error(feedback, { cause: reason }) : dramaFeedbackError(reason, feedback);
        } finally {
            if (current()) {
                setBusy(false);
                inFlight.current = false;
            }
        }
    };
    const recover = async (replay: boolean) => {
        if (!record || inFlight.current || (replay && (!canContinue || !record.previewId))) return;
        assertScope();
        inFlight.current = true;
        setBusy(true);
        setChecking(!replay);
        setCanContinue(false);
        setError("");
        try {
            if (replay) await accepted(record, await send(record));
            else {
                const receipt = await getDramaCommand(record.commandId, projectId);
                assertScope();
                if (receipt.state === "rejected") {
                    await clear();
                    setError("未能提交，请检查模型与内容后再试");
                } else if (["accepted", "applied"].includes(receipt.state)) {
                    setAcceptedIntent({ generation, key: JSON.stringify(record.intent) });
                    await clear();
                    onAccepted(record.intent.episodeId);
                }
            }
        } catch (reason) {
            const rejected = await reject(reason, record);
            if (current()) {
                setCanContinue(!replay && reason instanceof ApiError && reason.status === 404);
                setError(rejected ? dramaFeedback(reason, "未能提交，请检查模型与内容后再试") : "");
            }
        } finally {
            if (current()) {
                setBusy(false);
                setChecking(false);
                inFlight.current = false;
            }
        }
    };
    const notice = (
        <div className="drama-action-preview" role="status">
            {record || busy ? (
                <SubmissionStatus
                    busy={busy}
                    checking={checking}
                    canContinue={canContinue && Boolean(record?.previewId) && operations?.includes(record!.intent.operation) === true}
                    onCheck={() => void recover(false)}
                    onContinue={() => void recover(true)}
                />
            ) : submittedInput ? null : error ? (
                <>
                    <span role="alert">{error}</span>
                    {!ready ? (
                        <Button size="small" onClick={() => setLoadAttempt((value) => value + 1)}>
                            重新读取记录
                        </Button>
                    ) : null}
                </>
            ) : automatic && preview.isError ? (
                <>
                    <span>{dramaFeedback(preview.error, "暂时无法提交，请稍后重试")}</span>
                    <Button size="small" onClick={() => void preview.refetch()}>
                        重试
                    </Button>
                </>
            ) : automatic && preview.data && !preview.data.allowed ? (
                <span>{dramaPreviewMessages(preview.data.dependencies)[0] || "当前配置暂不可用，请检查模型和素材"}</span>
            ) : null}
        </div>
    );
    return {
        submit,
        notice,
        pending: Boolean(record),
        busy,
        ready,
        previewReady: Boolean(!submittedInput && (!automatic || (preview.data?.allowed && !preview.isFetching && !preview.isError))),
        supports: (operation: DramaTextIntent["operation"]) => operations?.includes(operation) === true && previewOperations?.includes(operation) === true,
    };
}
