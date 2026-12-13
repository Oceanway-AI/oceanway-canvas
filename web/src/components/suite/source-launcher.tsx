import { useState } from "react";
import { Button } from "antd";
import { useNavigate } from "react-router";
import { ensureWorkspaceProjectMainCanvas } from "@/services/api/workspace-projects";
import type { SuiteSlotTarget } from "@/services/api/suite";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";

export function SuiteSourceLauncher({ projectId, target, label = "打开主画布" }: { projectId: string; target?: SuiteSlotTarget; label?: string }) {
    const navigate = useNavigate();
    const [pending, setPending] = useState(false);
    const [error, setError] = useState("");
    const open = async () => {
        setPending(true);
        setError("");
        const session = captureUserSession();
        try {
            const canvas = await ensureWorkspaceProjectMainCanvas(projectId, session.signal);
            assertCurrentUserSession(session);
            const params = new URLSearchParams({ projectId });
            if (target?.project.ownerProduct === "drama") {
                params.set("drama", projectId);
                if (target.episodeId) params.set("dramaFocus", "episode:" + target.episodeId);
            }
            navigate(`/canvas/${encodeURIComponent(canvas.id)}?${params}`);
        } catch (cause) {
            if (!session.signal.aborted) setError(cause instanceof Error ? cause.message : "画布暂不可用");
        } finally {
            if (!session.signal.aborted) setPending(false);
        }
    };
    return (
        <span>
            <Button loading={pending} onClick={() => void open()}>
                {label}
            </Button>
            {error ? <span role="alert">{error}</span> : null}
        </span>
    );
}
