import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "antd";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { dramaEditDraftKey, dramaEditDraftStore, type DramaLocalEdit } from "@/lib/drama/edit-draft-store";
import { useUserStore } from "@/stores/use-user-store";

export function useDramaLocalEdit<T>(projectId: string, objectId: string, baseline: T, value: T, dirty: boolean, restore: (saved: DramaLocalEdit<T>) => void | Promise<void>, options: { quietStatus?: boolean; autoRestore?: boolean } = {}) {
    const userId = useUserStore((state) => state.user?.id);
    const workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const session = useMemo(() => captureUserSession(), [userId, workspaceId]);
    const key = dramaEditDraftKey(session.scope, workspaceId, projectId, objectId);
    const openedKey = useRef<string | null>(null);
    if (!openedKey.current && key) openedKey.current = key;
    const scopeChanged = Boolean(key && openedKey.current !== key);
    const [loadedKey, setLoadedKey] = useState<string | null>(null);
    const [loadAttempt, setLoadAttempt] = useState(0);
    const [saved, setSaved] = useState<DramaLocalEdit<T> | null>(null);
    const [status, setStatus] = useState("");
    const [error, setError] = useState("");
    const current = useRef({ baseline, value });
    current.current = { baseline, value };
    const serialized = JSON.stringify({ baseline, value });
    const generation = useRef(0);
    useEffect(() => {
        let active = true;
        setSaved(null);
        setLoadedKey(null);
        setStatus("");
        setError("");
        if (scopeChanged) {
            setError("账号或付款空间已切换，请重新打开作品后编辑");
            return () => {
                active = false;
                generation.current++;
            };
        }
        if (key)
            void dramaEditDraftStore
                .read<T>(key)
                .then(async (draft) => {
                    assertCurrentUserSession(session);
                    if (!active) return;
                    if (draft && options.autoRestore) {
                        await restore(draft);
                        assertCurrentUserSession(session);
                        if (!active) return;
                        setSaved(null);
                    } else setSaved(draft);
                    setLoadedKey(key);
                })
                .catch((reason) => {
                    if (active) {
                        setError(reason instanceof Error ? reason.message : "无法读取本机草稿");
                    }
                });
        return () => {
            active = false;
            generation.current++;
        };
    }, [key, session, scopeChanged, loadAttempt]);
    const preserve = async () => {
        if (!key || scopeChanged) throw new Error("登录或付款空间已变化，请重新打开作品");
        if (loadedKey !== key) throw new Error("本机原草稿尚未读到，请先重新读取");
        assertCurrentUserSession(session);
        const ticket = ++generation.current;
        setStatus("正在保存到本机");
        setError("");
        try {
            await dramaEditDraftStore.write(key, current.current.baseline, current.current.value);
            assertCurrentUserSession(session);
            if (ticket === generation.current) setStatus("修改已保存到本机，尚未保存到作品");
        } catch (reason) {
            if (ticket === generation.current) {
                setStatus("");
                setError(reason instanceof Error ? reason.message : "本机存储失败");
            }
            throw reason;
        }
    };
    const clear = async () => {
        if (!key || scopeChanged) return;
        if (loadedKey !== key) throw new Error("本机原草稿尚未读到，请先重新读取");
        assertCurrentUserSession(session);
        await dramaEditDraftStore.remove(key);
        setSaved(null);
        setStatus("");
    };
    useEffect(() => {
        if (!key || scopeChanged || loadedKey !== key || saved) return;
        if (dirty) void preserve().catch(() => {});
        else void clear().catch((reason) => setError(reason instanceof Error ? reason.message : "本机草稿清理失败"));
    }, [serialized, dirty, key, loadedKey, saved, scopeChanged]);
    const notice = (
        <>
            {saved && !options.autoRestore ? (
                <div className="drama-sg-note" role="status">
                    <p>发现本机未保存修改</p>
                    <Button
                        size="small"
                        onClick={async () => {
                            try {
                                await restore(saved);
                                setSaved(null);
                                setStatus("已恢复本机修改，请核对后保存到作品");
                            } catch {
                                setError("本机草稿格式无效，未应用到当前内容");
                            }
                        }}
                    >
                        恢复并核对
                    </Button>
                    <Button size="small" onClick={() => void clear().catch((reason) => setError(String(reason)))}>
                        放弃本机修改
                    </Button>
                </div>
            ) : null}
            {status && dirty && !options.quietStatus ? (
                <p className="drama-sg-note" role="status">
                    {status}
                </p>
            ) : null}
            {error ? (
                <p className="drama-sg-note is-error" role="alert">
                    {error}
                    {!scopeChanged && key && loadedKey !== key ? (
                        <Button size="small" onClick={() => setLoadAttempt((attempt) => attempt + 1)}>
                            重新读取本机草稿
                        </Button>
                    ) : null}
                </p>
            ) : null}
        </>
    );
    return { notice, preserve, clear, ready: loadedKey === key && !scopeChanged };
}
