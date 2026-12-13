import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { isSuiteCanvasFocus } from "@/lib/suite-canvas-host";
import type { SuiteSnapshot } from "@/services/api/suite";

type Source = { canvasId: string; projectId: string; focus?: string; session: ReturnType<typeof captureUserSession> };
let current: Source | undefined;

// Installed only by the live canvas permission guard, never from query strings.
// URLs are resolved synchronously when each request is issued, so a later
// navigation cannot retarget an already submitted command.
export function bindSuiteSourceContext(canvasId: string, source: SuiteSnapshot) {
    const value: Source = { canvasId, projectId: source.ref.projectId, session: captureUserSession() };
    current = value;
    return () => {
        if (current === value) {
            current = undefined;
        }
    };
}

export function suiteSourceContext(projectId: string) {
    if (!current) {
        return undefined;
    }
    assertCurrentUserSession(current.session);
    if (current.projectId !== projectId) throw new Error("目标不属于当前来源项目，请重新打开对应画布");
    return current;
}

// Persist identity only. A replay must re-enter the permission-checked source
// canvas; stored URLs never become a routing or authorization authority.
export function suiteCommandSource(projectId: string) {
    const source = suiteSourceContext(projectId);
    return source ? JSON.stringify([source.canvasId, source.projectId]) : "";
}

export function assertSuiteCommandSource(projectId: string, expected?: string) {
    if (suiteCommandSource(projectId) !== (expected || "")) throw new Error("命令属于原来源画布，请重新打开原画布后继续");
}

export function suiteProjectAPI(projectId: string, domain: "dramas" | "projects") {
    suiteSourceContext(projectId);
    return `/${domain}/${encodeURIComponent(projectId)}`;
}

export function rememberSuiteCanvasFocus(projectId: string, focus: string) {
    const source = suiteSourceContext(projectId);
    if (!source || !isSuiteCanvasFocus(focus)) return;
    source.focus = focus;
}
