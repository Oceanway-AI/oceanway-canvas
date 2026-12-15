import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { assertProjectScope } from "@/lib/workspace-project-scope";
import { ApiError } from "@/services/api/request";
import { getWorkspaceProject } from "@/services/api/workspace-projects";

// A lost acknowledgement is not a reason to resend a write. Confirm the resulting relationship once.
export async function saveProjectReference(scope: string, session: ReturnType<typeof captureUserSession>, projectId: string, assetId: string, linked: boolean, write: () => Promise<unknown>) {
    const check = () => {
        assertCurrentUserSession(session);
        assertProjectScope(scope);
    };
    check();
    try {
        await write();
    } catch (error) {
        check();
        if (!(error instanceof ApiError) || !error.retryable) throw error;
        const detail = await getWorkspaceProject(projectId, session.signal);
        check();
        if (detail.project.id !== projectId || !Array.isArray(detail.materials) || detail.materials.some((asset) => asset.id === assetId) !== linked) throw error;
    }
    check();
}
