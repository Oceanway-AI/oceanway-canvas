import { useEffect, useState } from "react";
import { Button } from "antd";
import { useUserStore } from "@/stores/use-user-store";
import { listPendingDramaWorkspaceCommands, recoverDramaWorkspaceCommand, subscribeDramaWorkspaceCommands, type PendingWorkspaceCommand, type WorkspaceCommandResult } from "@/services/drama-workspace-command";

const labels: Record<string, string> = {
    "segment.video.reprocess": "继续处理视频",
    "segment.take.restore": "恢复视频版本",
    "segment.video.adopt": "采用段视频",
    "project.delete": "删除作品",
    "cast.import": "关联作品素材",
    "job.cancel": "撤出队列",
    "bible.regenerate_truncated": "恢复截断设定",
    "episode.create": "新增分集",
    "episode.delete": "删除分集",
    "chapters.produce": "补选章节",
    "shot.insert": "插入镜头",
    "shot.first": "创建首镜头",
    "shot.delete": "删除镜头",
    "cast.look.delete": "删除造型",
    "production.mode": "切换制作模式",
    "media.release": "开始生成图片和视频",
    "episode.approve": "通过审阅",
    retry_failed: "重试所选失败项",
};
export function WorkspaceCommandRecovery({ projectId, operations, onRecovered }: { projectId: string; operations?: string[]; onRecovered: (result: WorkspaceCommandResult, record: PendingWorkspaceCommand) => void }) {
    const userId = useUserStore((state) => state.user?.id),
        workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId);
    const [rows, setRows] = useState<PendingWorkspaceCommand[]>([]),
        [error, setError] = useState(""),
        [busy, setBusy] = useState(""),
        [attempt, setAttempt] = useState(0);
    useEffect(() => {
        let current = true;
        const read = () =>
            void listPendingDramaWorkspaceCommands(projectId)
                .then((value) => {
                    if (current) {
                        setRows(value);
                        setError("");
                    }
                })
                .catch((reason) => {
                    if (current) setError(reason instanceof Error ? reason.message : "无法读取上次操作的进度");
                });
        read();
        const unsubscribe = subscribeDramaWorkspaceCommands(read);
        return () => {
            current = false;
            unsubscribe();
        };
    }, [projectId, userId, workspaceId, attempt]);
    const recover = async (record: PendingWorkspaceCommand, replay: boolean) => {
        setBusy(record.commandId);
        setError("");
        try {
            const result = await recoverDramaWorkspaceCommand(record, replay);
            if (result) onRecovered(result, record);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "上次操作的结果尚未确认");
        } finally {
            setBusy("");
        }
    };
    const pending = rows.filter((record) => !operations || operations.includes(record.intent.operation));
    return pending.length || error ? (
        <div className="drama-workspace-recovery" role="status">
            {pending.map((record) => (
                <div key={record.commandId}>
                    <span>{labels[record.intent.operation]} · 结果待确认</span>
                    <Button size="small" loading={busy === record.commandId} disabled={Boolean(busy)} onClick={() => void recover(record, false)}>
                        查询结果
                    </Button>
                    <Button size="small" disabled={Boolean(busy)} onClick={() => void recover(record, true)}>
                        继续上次操作
                    </Button>
                </div>
            ))}
            {error ? (
                <p role="alert">
                    {error}
                    <Button size="small" onClick={() => setAttempt((value) => value + 1)}>
                        重新读取
                    </Button>
                </p>
            ) : null}
        </div>
    ) : null;
}
