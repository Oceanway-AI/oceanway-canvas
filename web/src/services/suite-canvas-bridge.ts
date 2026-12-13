import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";

let activeFlush: { canvasId: string; session: ReturnType<typeof captureUserSession>; save: () => Promise<unknown> } | undefined;
export function registerSuiteCanvasFlush(canvasId: string, save: () => Promise<unknown>) {
    const value = { canvasId, session: captureUserSession(), save };
    activeFlush = value;
    return () => {
        if (activeFlush === value) activeFlush = undefined;
    };
}
export async function flushSuiteCanvas(canvasId: string) {
    const value = activeFlush;
    if (!value || value.canvasId !== canvasId) throw new Error("画布尚未就绪，请稍后重试");
    assertCurrentUserSession(value.session);
    await value.save();
    assertCurrentUserSession(value.session);
}
