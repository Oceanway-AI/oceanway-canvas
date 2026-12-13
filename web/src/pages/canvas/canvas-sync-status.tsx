import { useTranslation } from "react-i18next";
import { CloudCheck, CloudAlert, LoaderCircle } from "lucide-react";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";
import "./canvas-sync-status.css";

export function CanvasSyncStatus({ projectId }: { projectId: string }) {
    const { t } = useTranslation();
    const progress = useSyncProgressStore((state) => state.syncingProjects[projectId]);
    const failed = progress?.phase === "error" || progress?.localPhase === "error" || Boolean(progress?.errorKind);
    const saving = !failed && (progress?.phase === "pending" || progress?.phase === "saving" || progress?.phase === "uploading" || progress?.localPhase === "pending");
    const tone = failed ? "error" : saving ? "pending" : progress?.phase === "done" ? "done" : "idle";
    const label = failed
        ? `画布未同步：${progress?.localError || progress?.message || "保存失败，修改仍保留"}`
        : saving
          ? t("canvasPage.syncStatus.syncing")
          : progress?.phase === "done"
            ? t("canvasPage.syncStatus.synced")
            : t("canvasPage.syncStatus.notSynced");
    return (
        <span className={`canvas-sync-status-trigger canvas-sync-status-trigger--${tone} inline-flex size-8 items-center justify-center rounded-full`} role="status" aria-label={label} title={label}>
            {failed ? <CloudAlert className="size-4" /> : saving ? <LoaderCircle className="size-4 animate-spin motion-reduce:animate-none" /> : <CloudCheck className="size-4" />}
        </span>
    );
}
