import localforage from "localforage";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "antd";
import { useUserStore } from "@/stores/use-user-store";
import { useChangingPriceKey, useDramaPriceScope } from "./price-query";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { createClientUUID } from "@/lib/client-id";
import { executeDramaAction, getDramaCommand, previewDramaAction, type DramaActionPreviewInput, type DramaCommandReceipt } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { dramaFeedback, dramaFeedbackError, dramaPreviewMessages, isConfirmedPreviewRejection, SubmissionStatus } from "./command-feedback";

export type PendingAction = { projectId: string; input: DramaActionPreviewInput & { commandId: string; previewId: string } };
export type DramaActionPreparation = { prepare: () => Promise<DramaActionPreviewInput>; assertCurrent?: () => void };
const pendingStore = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_action_commands" });
const listeners = new Set<() => void>();
export const subscribeDramaActions = (listener: () => void) => {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
};
const changed = () => {
    for (const listener of listeners) listener();
};
export async function listPendingCastActions(projectId: string) {
    const session = captureUserSession(),
        workspace = useUserStore.getState().workspaceContext?.workspaceId || "";
    const result: PendingAction[] = [];
    await pendingStore.iterate<PendingAction, void>((value, key) => {
        let parts: unknown;
        try {
            parts = JSON.parse(key);
        } catch {
            return;
        }
        if (Array.isArray(parts) && parts[0] === session.scope && parts[1] === workspace && parts[2] === projectId && value?.projectId === projectId && value.input?.operation === "cast.regenerate") result.push(value);
    });
    assertCurrentUserSession(session);
    if (workspace !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
    return result;
}

export function useDramaActionPreview(projectId: string, objectId: string, input: DramaActionPreviewInput | null, onSubmitted: (receipt?: DramaCommandReceipt) => void, displayedDependency?: string) {
    const userId = useUserStore((state) => state.user?.id);
    const workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const capabilities = useUserStore((state) => state.features.dramaEditor);
    const session = useMemo(() => captureUserSession(), [userId, workspaceId]);
    const key = JSON.stringify([session.scope, workspaceId, projectId, objectId]);
    const identity = useRef({ key, version: 0 });
    if (identity.current.key !== key) identity.current = { key, version: identity.current.version + 1 };
    const generation = identity.current.version;
    const inputKey = input ? JSON.stringify(input) : "";
    const latestInput = useRef(inputKey);
    latestInput.current = inputKey;
    const frozenInput = useMemo(() => (inputKey ? (JSON.parse(inputKey) as DramaActionPreviewInput) : null), [inputKey]);
    const [pendingState, setPending] = useState<PendingAction | null>(null);
    const [loadedGeneration, setLoadedGeneration] = useState(-1);
    const pending = loadedGeneration === generation ? pendingState : null;
    const operation = pending?.input.operation || input?.operation;
    const supported = Boolean(operation && capabilities?.contractVersion === 1 && capabilities.previewOperations?.includes(operation));
    const [loadedState, setLoaded] = useState(false);
    const loaded = loadedState && loadedGeneration === generation;
    const [loadAttempt, setLoadAttempt] = useState(0);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [checking, setChecking] = useState(false);
    const [canContinue, setCanContinue] = useState(false);
    const [acceptedInput, setAcceptedInput] = useState<{ generation: number; inputKey: string } | null>(null);
    const submittedInput = acceptedInput?.generation === generation && acceptedInput.inputKey === inputKey;
    const inFlight = useRef(false);
    const alive = useRef(true);
    const current = () => alive.current && identity.current.key === key && identity.current.version === generation;
    const assertScope = () => {
        assertCurrentUserSession(session);
        if (!current()) throw new DOMException("制作对象已切换，请重新打开原操作", "AbortError");
        if ((useUserStore.getState().workspaceContext?.workspaceId || "") !== workspaceId) throw new DOMException("付款空间已切换", "AbortError");
    };
    useEffect(() => {
        let active = true;
        alive.current = true;
        setLoaded(false);
        setBusy(false);
        setPending(null);
        setError("");
        setChecking(false);
        setCanContinue(false);
        inFlight.current = false;
        if (session.scope === "guest") {
            setLoaded(true);
            setLoadedGeneration(generation);
            return;
        }
        void pendingStore
            .getItem<PendingAction>(key)
            .then((value) => {
                assertScope();
                if (active && current()) {
                    setPending(value?.input?.commandId ? value : null);
                    setLoaded(true);
                    setLoadedGeneration(generation);
                }
            })
            .catch((reason) => {
                if (active && current()) setError("无法读取未完成的提交，请重试");
            });
        return () => {
            alive.current = false;
            active = false;
        };
    }, [key, loadAttempt]);
    const priceScope = useDramaPriceScope();
    const settling = useChangingPriceKey(input?.operation === "segment.generate" ? inputKey : null);
    const previewEnabled = supported && Boolean(frozenInput) && loaded && !pending && !busy && !submittedInput && !settling;
    const preview = useQuery({
        queryKey: ["drama-action-preview", session.scope, workspaceId, projectId, inputKey, priceScope],
        queryFn: ({ signal }) => previewDramaAction(projectId, frozenInput!, signal),
        enabled: previewEnabled,
        staleTime: 15000,
        refetchInterval: previewEnabled ? 30000 : false,
        retry: false,
    });
    const quoteLabel =
        !supported || !input || pending || busy || submittedInput || preview.isError
            ? ""
            : settling || preview.isFetching || !loaded
              ? "本次核价中"
              : preview.data?.allowed && preview.data.pricing.quotedPoints
                ? `本次预计 ${preview.data.pricing.quotedPoints} 积分`
                : "";
    const finish = async (accepted = true, receipt?: DramaCommandReceipt, submittedKey = inputKey) => {
        if (accepted && current()) setAcceptedInput({ generation, inputKey: submittedKey });
        await pendingStore.removeItem(key);
        changed();
        assertScope();
        if (current()) {
            setPending(null);
            if (accepted) onSubmitted(receipt);
        }
    };
    const clearRejectedPreview = async (reason: unknown, command: PendingAction, refresh = true) => {
        if (!(reason instanceof ApiError) || reason.details?.admitted !== false || reason.details.commandState !== "rejected" || reason.details.commandId !== command.input.commandId || reason.details.operation !== command.input.operation) return false;
        // A typed attempt error alone cannot exclude another concurrently accepted request with the same command.
        assertScope();
        await pendingStore.removeItem(key);
        changed();
        setPending(null);
        setCanContinue(false);
        if (refresh) await preview.refetch();
        return true;
    };
    const recover = async (replay: boolean) => {
        if (!pending || inFlight.current || (replay && !canContinue)) return;
        inFlight.current = true;
        setBusy(true);
        setChecking(!replay);
        setCanContinue(false);
        setError("");
        try {
            assertScope();
            const result = replay ? await executeDramaAction(pending.projectId, pending.input) : await getDramaCommand(pending.input.commandId, pending.projectId);
            assertScope();
            if (["accepted", "applied", "rejected"].includes(result.state)) {
                const { commandId: _commandId, previewId: _previewId, ...intent } = pending.input;
                await finish(result.state !== "rejected", result, JSON.stringify(intent));
                if (result.state === "rejected") {
                    setError("未能提交，请检查当前配置后再试");
                    await preview.refetch();
                }
            } else {
                setCanContinue(false);
            }
        } catch (reason) {
            const rejected = replay && (await clearRejectedPreview(reason, pending));
            if (current()) {
                setCanContinue(!replay && reason instanceof ApiError && reason.status === 404);
                setError(rejected ? dramaFeedback(reason, "未能提交，请检查当前配置后再试") : "");
            }
        } finally {
            if (current()) {
                setBusy(false);
                setChecking(false);
                inFlight.current = false;
            }
        }
    };
    const execute = async (preparation?: DramaActionPreparation) => {
        if (submittedInput) throw new Error("已提交，请等待内容更新");
        if (!loaded || pending || inFlight.current || capabilities?.contractVersion !== 1) throw new Error("请等待当前操作就绪");
        if (!preparation && (!previewEnabled || !frozenInput || !preview.data?.allowed || !preview.data.previewId || preview.isFetching || preview.isError)) throw new Error("请等待当前操作就绪");
        assertScope();
        inFlight.current = true;
        setBusy(true);
        setChecking(false);
        setCanContinue(false);
        setError("");
        let quote = preview.data;
        let actionInput = frozenInput;
        let record: PendingAction | undefined;
        let stored = false;
        let attempted = false;
        let rejectedReceipt = false;
        const assertIntent = () => {
            assertScope();
            preparation?.assertCurrent?.();
            if (!preparation && latestInput.current !== inputKey) throw new Error("内容已变化，请重新操作");
        };
        const refresh = async () => {
            assertIntent();
            const refreshed = preparation ? { data: await previewDramaAction(projectId, actionInput!), error: null } : await preview.refetch();
            assertIntent();
            if (refreshed.error || !refreshed.data) throw dramaFeedbackError(refreshed.error, "暂时无法提交，请稍后重试");
            if (!refreshed.data.allowed || !refreshed.data.previewId) throw new Error(dramaPreviewMessages(refreshed.data.dependencies)[0] || "当前配置暂不可用，请检查模型和素材");
            if (refreshed.data.expiresAt && (!Number.isFinite(Date.parse(refreshed.data.expiresAt)) || Date.parse(refreshed.data.expiresAt) <= Date.now())) throw new Error("暂时无法提交，请稍后重试");
            return refreshed.data;
        };
        try {
            if (preparation) {
                assertIntent();
                actionInput = JSON.parse(JSON.stringify(await preparation.prepare())) as DramaActionPreviewInput;
                assertIntent();
                if (!capabilities.previewOperations?.includes(actionInput.operation)) throw new Error("此操作暂不可用");
                quote = await refresh();
            }
            if (!actionInput || !quote) throw new Error("请等待当前操作就绪");
            if (quote.expiresAt && (!Number.isFinite(Date.parse(quote.expiresAt)) || Date.parse(quote.expiresAt) <= Date.now())) quote = await refresh();
            for (let attempt = 0; attempt < 2; attempt++) {
                assertIntent();
                stored = false;
                attempted = false;
                record = { projectId, input: { ...actionInput, previewId: quote.previewId!, commandId: createClientUUID() } };
                await pendingStore.setItem(key, record);
                stored = true;
                changed();
                assertIntent();
                setPending(record);
                let result: DramaCommandReceipt;
                try {
                    attempted = true;
                    result = await executeDramaAction(projectId, record.input);
                } catch (reason) {
                    if (attempt === 0 && isConfirmedPreviewRejection(reason, record.input.commandId, record.input.operation)) {
                        await clearRejectedPreview(reason, record, false);
                        stored = false;
                        record = undefined;
                        quote = await refresh();
                        continue;
                    }
                    throw reason;
                }
                assertScope();
                if (result.state === "rejected") {
                    rejectedReceipt = true;
                    await finish(false);
                    await preview.refetch();
                    throw new Error("未能提交，请检查当前配置后再试");
                }
                if (!["accepted", "applied"].includes(result.state)) throw new Error("提交结果待确认，请查询状态");
                await finish(true, result, JSON.stringify(actionInput));
                return;
            }
        } catch (reason) {
            if (stored && !attempted && record) {
                let removed = false;
                try {
                    const saved = await pendingStore.getItem<PendingAction>(key);
                    if (saved?.input.commandId === record.input.commandId) await pendingStore.removeItem(key);
                    changed();
                    removed = true;
                } catch {
                    // Keep the original command visible when local cleanup cannot be confirmed.
                }
                const feedback = removed ? `本次未提交，${dramaFeedback(reason, "操作条件已变化，请重新操作")}` : "提交结果待确认，请查询状态";
                if (current()) {
                    setPending(removed ? null : record);
                    setCanContinue(false);
                    setError(removed ? feedback : "");
                }
                throw new Error(feedback, { cause: reason });
            }
            const rejected = rejectedReceipt || (record ? await clearRejectedPreview(reason, record) : false);
            const feedback = !record ? dramaFeedback(reason, "暂时无法提交，请稍后重试") : !stored ? "无法保存提交记录，请检查浏览器存储后重试" : rejected ? dramaFeedback(reason, "未能提交，请检查当前配置后再试") : "提交结果待确认，请查询状态";
            if (current()) setError(!stored || rejected ? feedback : "");
            throw stored && !rejected ? new Error(feedback, { cause: reason }) : dramaFeedbackError(reason, feedback);
        } finally {
            if (current()) {
                setBusy(false);
                inFlight.current = false;
            }
        }
    };
    const dependencies = dramaPreviewMessages(preview.data?.dependencies);
    // 视频区已展示的依赖仍参与执行校验。其他阻塞原因继续在操作区显示。
    const noticeMessages = displayedDependency ? dramaPreviewMessages(preview.data?.dependencies?.filter((item) => item.reason !== displayedDependency)) : dependencies;
    const alreadyDisplayed = dependencies.length > 0 && !noticeMessages.length;
    const generatingOwnAsset =
        acceptedInput?.generation === generation && input?.operation === "cast.regenerate" && preview.data?.allowed === false && Boolean(preview.data.dependencies.length) && preview.data.dependencies.every((item) => item.reason === "cast_busy_or_locked");
    const notice = (
        <div className="drama-action-preview" role="status">
            {pending || busy ? (
                <SubmissionStatus busy={busy} checking={checking} canContinue={canContinue && supported} onCheck={() => void recover(false)} onContinue={() => void recover(true)} />
            ) : submittedInput ? null : !loaded ? (
                error ? (
                    <>
                        <span>{error}</span>
                        <Button size="small" onClick={() => setLoadAttempt((value) => value + 1)}>
                            重新读取记录
                        </Button>
                    </>
                ) : null
            ) : error ? (
                <span role="alert">{error}</span>
            ) : !input ? null : !supported ? (
                <span>此操作暂不可用</span>
            ) : preview.isError ? (
                <>
                    <span>{dramaFeedback(preview.error, "暂时无法提交，请稍后重试")}</span>
                    <Button size="small" onClick={() => void preview.refetch()}>
                        重试
                    </Button>
                </>
            ) : preview.data && !preview.data.allowed && !generatingOwnAsset && !alreadyDisplayed ? (
                <span>{noticeMessages[0] || "当前配置暂不可用，请检查模型和素材"}</span>
            ) : null}
        </div>
    );
    return {
        notice,
        blockingError:
            !busy && !pending && !submittedInput
                ? error ||
                  (loaded && input && !supported
                      ? "此操作暂不可用"
                      : preview.isError
                        ? dramaFeedback(preview.error, "无法读取生成条件，请重新操作")
                        : preview.data && !preview.data.allowed && !generatingOwnAsset
                          ? dependencies[0] || "请检查模型和素材后重新操作"
                          : "")
                : "",
        execute,
        busy,
        pending: Boolean(pending),
        pendingInput: pending?.input,
        preview: preview.data,
        quoteLabel,
        quoted: preview.data?.pricing.state === "quoted" || Boolean(preview.data?.pricing.quotedPoints),
        canPrepare: capabilities?.contractVersion === 1 && Boolean(capabilities.previewOperations?.length) && loaded && !pending && !busy && !submittedInput,
        canExecute: previewEnabled && !preview.isFetching && !preview.isError && preview.data?.allowed === true && Boolean(preview.data.previewId),
    };
}
