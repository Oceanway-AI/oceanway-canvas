import { useEffect, useState } from "react";
import { Button } from "antd";
import { listPendingDramaEdits, recoverDramaEdit, subscribeDramaEditCommands, type PendingDramaEdit } from "@/services/drama-edit-command";
import { useUserStore } from "@/stores/use-user-store";

const editLabels: Record<PendingDramaEdit["intent"]["operation"], string> = {
    "segment.edit": "保存片段",
    "shot.edit": "保存镜头",
    "chapter.edit": "保存章节",
    "episode.edit": "保存分集",
    "cast.edit": "保存资产设定",
    "settings.edit": "保存制作设置",
    "cast.look.create": "添加造型",
    "cast.look.edit": "保存造型",
    "cast.voice.set": "保存声音",
    "cast.voice.clear": "移除声音",
    "cast.image.set": "保存参考图",
};

export function EditCommandRecovery({ projectId, onRecovered }: { projectId: string; onRecovered: () => void }) {
    const userId = useUserStore((state) => state.user?.id),
        workspace = useUserStore((state) => state.workspaceContext?.workspaceId);
    const [pending, setPending] = useState<PendingDramaEdit[]>([]),
        [error, setError] = useState("");
    const [busy, setBusy] = useState("");
    useEffect(() => {
        let active = true;
        const read = () =>
            void listPendingDramaEdits(projectId)
                .then((value) => {
                    if (active) setPending(value);
                })
                .catch(() => {});
        read();
        const unsubscribe = subscribeDramaEditCommands(read);
        return () => {
            active = false;
            unsubscribe();
        };
    }, [projectId, userId, workspace]);
    const recover = async (record: PendingDramaEdit, replay: boolean) => {
        setBusy(record.commandId);
        setError("");
        try {
            const result = await recoverDramaEdit(record, replay);
            if (result) {
                onRecovered();
                if (result.supersededSinceApply) setError("上次修改已保存，内容随后又有更新，请比较后继续编辑");
            }
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "上次保存的结果尚未确认");
        } finally {
            setBusy("");
        }
    };
    return pending.length || error ? (
        <details className="drama-edit-recovery">
            <summary>保存结果待确认 · {pending.length}</summary>
            {pending.map((record) => (
                <div key={record.commandId}>
                    <span>
                        {editLabels[record.intent.operation]}
                        {record.intent.operation === "segment.edit" ? ` · 第 ${record.intent.index + 1} 段` : ""}
                    </span>
                    <details>
                        <summary>操作详情</summary>
                        <div>提交编号：{record.commandId}</div>
                        {record.intent.operation !== "segment.edit" ? <div>内容编号：{record.intent.id}</div> : null}
                    </details>
                    <Button size="small" loading={busy === record.commandId} onClick={() => void recover(record, false)}>
                        查询保存结果
                    </Button>
                    <Button size="small" disabled={Boolean(busy)} onClick={() => void recover(record, true)}>
                        继续上次保存
                    </Button>
                </div>
            ))}
            {error ? <p role="alert">{error}</p> : null}
        </details>
    ) : null;
}
