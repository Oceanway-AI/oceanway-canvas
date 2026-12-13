import { useState } from "react";
import { Button } from "antd";
import { siteURL } from "@/lib/site-url";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { dramaCanvasPath, resolveDramaCanvas } from "@/services/drama-canvas";

export function useOpenStudioDramaCanvas(project: { id: string; name: string }) {
    const [opening, setOpening] = useState(false);
    const [error, setError] = useState("");
    const open = async (reportError: (reason: string) => void = setError) => {
        const session = captureUserSession();
        setOpening(true);
        setError("");
        try {
            const canvasId = await resolveDramaCanvas(project);
            const url = await siteURL("studio", dramaCanvasPath(canvasId, project.id));
            assertCurrentUserSession(session);
            window.location.assign(url);
        } catch (e) {
            reportError(e instanceof Error ? e.message : "Studio 画布暂时无法打开");
        } finally {
            setOpening(false);
        }
    };
    return { open, opening, error };
}

export function DramaStudioCanvasAction({ project }: { project: { id: string; name: string } }) {
    const { open, opening, error } = useOpenStudioDramaCanvas(project);
    return (
        <span>
            <Button loading={opening} onClick={() => void open()}>
                在 Studio 继续创作
            </Button>
            {error ? (
                <span role="alert" className="ml-2 text-sm text-destructive">
                    {error}
                </span>
            ) : null}
        </span>
    );
}
