import { useCallback, useEffect, useRef, useState, type SetStateAction } from "react";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { newRecreationDraft, reviseRecreationDraft, serializeRecreationDraft as serial } from "@/lib/viral-recreation/draft";
import { viralRecreations, type RecreationDraft } from "@/services/api/viral-recreations";
import { getActiveUserScope } from "@/lib/user-scope";

export function useRecreationDraft(owner: string) {
    const [draft, loadDraft] = useState<RecreationDraft>(() => newRecreationDraft());
    const setDraft = useCallback((action: SetStateAction<RecreationDraft>) => loadDraft((previous) => reviseRecreationDraft(previous, typeof action === "function" ? action(previous) : action)), []);
    const [ready, setReady] = useState(false);
    const [saveState, setSaveState] = useState("正在恢复草稿");
    const [saveError, setSaveError] = useState("");
    const revision = useRef(0);
    const queue = useRef(Promise.resolve());
    const current = useRef(draft);
    current.current = draft;
    const persisted = useRef("");
    const conflict = useRef(false);
    const identity = useRef(owner);
    identity.current = owner;
    useEffect(() => {
        let active = true;
        setReady(false);
        conflict.current = false;
        setSaveError("");
        void (async () => {
            const storage = localForageStorageForScope(owner);
            const cached = await storage.getItem("viral-recreation:draft:v2");
            const local: RecreationDraft | undefined = cached ? JSON.parse(cached) : undefined;
            try {
                const cloud = await viralRecreations.draft();
                if (!active) return;
                revision.current = cloud.draftRevision;
                const differs = local && serial(local) !== serial(cloud);
                const chosen = local && local.draftRevision === cloud.draftRevision ? local : cloud;
                loadDraft(chosen.input.commandId ? chosen : { ...chosen, input: { ...chosen.input, commandId: crypto.randomUUID() } });
                persisted.current = serial(cloud);
                if (differs && local.draftRevision !== cloud.draftRevision) {
                    conflict.current = true;
                    loadDraft(local.input.commandId ? local : { ...local, input: { ...local.input, commandId: crypto.randomUUID() } });
                    setSaveError("本地草稿和云端版本不同。选择载入云端，或以当前编辑更新云端。");
                }
                setSaveState(serial(chosen) === serial(cloud) ? "已保存" : "本地编辑待保存");
            } catch (error) {
                if (!active) return;
                if (local) {
                    loadDraft(local.input.commandId ? local : { ...local, input: { ...local.input, commandId: crypto.randomUUID() } });
                    revision.current = local.draftRevision;
                }
                setSaveState("本地草稿");
                setSaveError(error instanceof Error ? error.message : "云端草稿读取失败");
                conflict.current = true;
            }
            if (active) setReady(true);
        })().catch((error) => {
            if (active) {
                setSaveError(String(error));
                setReady(true);
            }
        });
        return () => {
            active = false;
        };
    }, [owner]);
    useEffect(() => {
        if (!ready || serial(draft) === persisted.current) return;
        setSaveState("正在保存");
        const timer = setTimeout(() => {
            queue.current = queue.current
                .then(async () => {
                    if (identity.current !== owner || getActiveUserScope() !== owner) return;
                    const snapshot = { ...current.current, draftRevision: revision.current };
                    await localForageStorageForScope(owner).setItem("viral-recreation:draft:v2", JSON.stringify(snapshot));
                    if (conflict.current) {
                        setSaveState("已保存到本机");
                        return;
                    }
                    const saved = await viralRecreations.saveDraft(snapshot);
                    if (identity.current !== owner) return;
                    revision.current = saved.draftRevision;
                    persisted.current = serial(snapshot);
                    await localForageStorageForScope(owner).setItem("viral-recreation:draft:v2", JSON.stringify({ ...current.current, draftRevision: saved.draftRevision }));
                    setSaveState(serial(current.current) === serial(snapshot) ? "已保存" : "正在保存");
                    setSaveError("");
                })
                .catch((error) => {
                    if (identity.current === owner) {
                        conflict.current = true;
                        setSaveState("已保存到本机");
                        setSaveError(error instanceof Error ? error.message : "云端保存失败");
                    }
                });
        }, 700);
        return () => clearTimeout(timer);
    }, [draft, ready, owner]);
    const resolveSave = useCallback(
        async (keepLocal: boolean) => {
            await queue.current;
            const cloud = await viralRecreations.draft();
            revision.current = cloud.draftRevision;
            const next = keepLocal ? await viralRecreations.saveDraft({ ...current.current, draftRevision: cloud.draftRevision }) : cloud;
            revision.current = next.draftRevision;
            persisted.current = serial(next);
            conflict.current = false;
            loadDraft(next.input.commandId ? next : { ...next, input: { ...next.input, commandId: crypto.randomUUID() } });
            setSaveError("");
            setSaveState("已保存");
            await localForageStorageForScope(owner).setItem("viral-recreation:draft:v2", JSON.stringify(next));
        },
        [owner],
    );
    return { draft, setDraft, ready, saveState, saveError, resolveSave };
}
