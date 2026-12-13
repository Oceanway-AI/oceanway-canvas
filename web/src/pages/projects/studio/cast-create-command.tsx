import localforage from "localforage";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "antd";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import { createClientUUID } from "@/lib/client-id";
import { createDramaCastCommand, getDramaCommand, listDramaCast, type CreateDramaCastInput, type DramaCast } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { dramaFeedback, dramaFeedbackError, SubmissionStatus } from "./command-feedback";

type Record = { projectId: string; input: CreateDramaCastInput & { commandId: string } };
const store = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_cast_create_commands" });
export function useCastCreateCommand(projectId: string, onCreated: (cast: DramaCast) => void) {
    const userId = useUserStore((state) => state.user?.id),
        workspace = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const supported = useUserStore((state) => state.features.dramaEditor?.commandOperations.includes("cast.create") === true);
    const session = useMemo(() => captureUserSession(), [userId, workspace]);
    const key = JSON.stringify([session.scope, workspace, projectId]);
    const identity = useRef({ key, generation: 0 });
    if (identity.current.key !== key) identity.current = { key, generation: identity.current.generation + 1 };
    const generation = identity.current.generation;
    const [loadedGeneration, setLoadedGeneration] = useState(-1);
    const [recordState, setRecord] = useState<Record | null>(null),
        [readyState, setReady] = useState(false),
        [busy, setBusy] = useState(false),
        [error, setError] = useState("");
    const mounted = useRef(true);
    const inFlight = useRef(false);
    const [checking, setChecking] = useState(false),
        [canContinue, setCanContinue] = useState(false);
    const [completedGeneration, setCompletedGeneration] = useState(-1);
    const record = loadedGeneration === generation ? recordState : null;
    const ready = readyState && loadedGeneration === generation;
    const completed = completedGeneration === generation;
    const current = () => mounted.current && identity.current.key === key && identity.current.generation === generation;
    const [loadAttempt, setLoadAttempt] = useState(0);
    const assertScope = () => {
        assertCurrentUserSession(session);
        if (!current()) throw new DOMException("作品已切换，请重新打开", "AbortError");
        if ((useUserStore.getState().workspaceContext?.workspaceId || "") !== workspace) throw new DOMException("付款空间已切换", "AbortError");
    };
    useEffect(() => {
        let active = true;
        mounted.current = true;
        setRecord(null);
        setReady(false);
        setBusy(false);
        setChecking(false);
        setCanContinue(false);
        setError("");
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
                    setRecord(value?.input?.commandId ? value : null);
                    setReady(true);
                    setLoadedGeneration(generation);
                }
            })
            .catch((reason) => {
                if (active && current()) setError("无法读取未完成的保存，请重试");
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
    const handleError = async (reason: unknown, input: Record) => {
        const rejected = reason instanceof ApiError && reason.details?.commandState === "rejected" && reason.details.admitted === false && reason.details.commandId === input.input.commandId && reason.details.operation === "cast.create";
        if (rejected) await clear();
        return rejected;
    };
    const execute = async (input: Record) => {
        const result = await createDramaCastCommand(projectId, input.input);
        assertScope();
        if (result.command.state === "rejected") {
            await clear();
            throw new ApiError("未能保存，请检查名称与外观后重试", { details: { admitted: false, commandState: "rejected", commandId: input.input.commandId, operation: "cast.create" } });
        }
        if (!["accepted", "applied"].includes(result.command.state)) throw new Error("保存结果待确认，请查询状态");
        await clear();
        setCompletedGeneration(generation);
        onCreated(result);
        return { cast: result };
    };
    const submit = async (input: CreateDramaCastInput) => {
        if (!supported) throw new Error("新增设定暂不可用");
        if (!ready || record || inFlight.current || error || completed) throw new Error("请先确认当前保存状态");
        assertScope();
        inFlight.current = true;
        setBusy(true);
        setError("");
        setChecking(false);
        setCanContinue(false);
        const value = JSON.parse(JSON.stringify({ projectId, input: { ...input, commandId: createClientUUID() } })) as Record;
        let stored = false;
        try {
            await store.setItem(key, value);
            stored = true;
            assertScope();
            setRecord(value);
            return await execute(value);
        } catch (reason) {
            const rejected = await handleError(reason, value);
            const feedback = !stored ? "无法保存提交记录，请检查浏览器存储后重试" : rejected ? dramaFeedback(reason, "未能保存，请检查名称与外观后重试") : "保存结果待确认，请查询状态";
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
        if (!record || inFlight.current || (replay && !canContinue)) return;
        assertScope();
        inFlight.current = true;
        setBusy(true);
        setError("");
        setChecking(!replay);
        setCanContinue(false);
        let found = false;
        try {
            if (replay) await execute(record);
            else {
                const receipt = await getDramaCommand(record.input.commandId, projectId);
                found = true;
                assertScope();
                if (receipt.state === "rejected") {
                    await clear();
                    setError("未能保存，请检查名称与外观后重试");
                    return;
                }
                if (!["accepted", "applied"].includes(receipt.state)) return;
                const result = receipt.result as { castId?: string };
                const list = await listDramaCast(projectId);
                assertScope();
                const cast = list.cast.find((item) => item.id === result?.castId);
                if (!cast) throw new Error("设定已保存，等待列表更新");
                await clear();
                setCompletedGeneration(generation);
                onCreated(cast);
            }
        } catch (reason) {
            const rejected = await handleError(reason, record);
            if (current()) {
                setCanContinue(!replay && !found && reason instanceof ApiError && reason.status === 404);
                setError(rejected ? dramaFeedback(reason, "未能保存，请检查名称与外观后重试") : "");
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
                <SubmissionStatus busy={busy} checking={checking} canContinue={canContinue && supported} onCheck={() => void recover(false)} onContinue={() => void recover(true)} />
            ) : completed ? null : error ? (
                <>
                    <span role="alert">{error}</span>
                    <Button
                        size="small"
                        onClick={() => {
                            setError("");
                            if (!ready) setLoadAttempt((value) => value + 1);
                        }}
                    >
                        {ready ? "继续编辑" : "重新读取记录"}
                    </Button>
                </>
            ) : !supported ? (
                <span>新增设定暂不可用</span>
            ) : null}
        </div>
    );
    return { submit, notice, busy, canSubmit: supported && ready && !record && !busy && !completed && !error };
}
