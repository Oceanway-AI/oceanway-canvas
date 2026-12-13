import localforage from "localforage";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { createClientUUID } from "@/lib/client-id";
import { useUserStore } from "@/stores/use-user-store";
import { ApiError } from "@/services/api/request";

const records = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "suite_commands" });
const active = new Set<string>();
type Pending = { commandId: string; payload: string };

export async function readSuiteCommand<I>(operation: string, target: string): Promise<I | null> {
    const session = captureUserSession();
    const workspace = useUserStore.getState().workspaceContext?.workspaceId || "";
    assertCurrentUserSession(session);
    const pending = await records.getItem<Pending>(JSON.stringify([session.scope, workspace, operation, target]));
    assertCurrentUserSession(session);
    if (workspace !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("空间已切换", "AbortError");
    return pending ? (JSON.parse(pending.payload) as I) : null;
}

// Unknown responses keep the original command and payload across reloads.
// Records contain user intent only; sessions and entry tickets never go here.
export async function submitSuiteCommand<I, R>(operation: string, target: string, input: I, send: (request: I & { commandId: string }) => Promise<R>): Promise<R> {
    const session = captureUserSession();
    const workspace = useUserStore.getState().workspaceContext?.workspaceId || "";
    const check = () => {
        assertCurrentUserSession(session);
        if (workspace !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("空间已切换", "AbortError");
    };
    check();
    const key = JSON.stringify([session.scope, workspace, operation, target]);
    if (active.has(key)) throw new Error("正在提交，请稍候");
    active.add(key);
    try {
        const payload = JSON.stringify(input);
        const prior = await records.getItem<Pending>(key);
        check();
        if (prior && prior.payload !== payload) throw new Error("上次操作结果尚未确认，请先重试原操作");
        const pending = prior || { commandId: createClientUUID(), payload };
        await records.setItem(key, pending);
        check();
        let result: R;
        try {
            result = await send({ ...input, commandId: pending.commandId });
        } catch (error) {
            check();
            // These endpoints replay successful commands before checking a new
            // baseline. A confirmed invalid/conflicting command did not write.
            if (error instanceof ApiError && (error.status === 400 || error.status === 409 || (error.status === 404 && error.reason === "suite_target_unavailable"))) await records.removeItem(key);
            throw error;
        }
        check();
        await records.removeItem(key);
        return result;
    } finally {
        active.delete(key);
    }
}
