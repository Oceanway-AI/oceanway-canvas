import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Input } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";

export function FirstShotModal({
    projectId,
    episodeId,
    productionRevision,
    episodeRevision,
    onSaved,
    onClose,
}: {
    projectId: string;
    episodeId: string;
    productionRevision: number;
    episodeRevision: number;
    onSaved: (id: string) => void;
    onClose: () => void;
}) {
    const [baseline] = useState({ expectedProductionRevision: productionRevision, expectedEpisodeRevision: episodeRevision });
    const [scene, setScene] = useState("");
    const [action, setAction] = useState("");
    const [dialogue, setDialogue] = useState("");
    const [imagePrompt, setImagePrompt] = useState("");
    const save = useMutation({
        mutationFn: () => submitDramaWorkspaceCommand(projectId, { operation: "shot.first", id: episodeId, input: { ...baseline, scene, action, dialogue, imagePrompt } }),
        onSuccess: (result) => onSaved(result.objectId),
    });
    return (
        <AppModal
            open
            title="手工创建首镜头"
            okText="保存镜头"
            cancelText="取消"
            confirmLoading={save.isPending}
            okButtonProps={{ disabled: !scene.trim() || !action.trim() }}
            closable={!save.isPending}
            onCancel={() => !save.isPending && onClose()}
            onOk={() => save.mutate()}
        >
            <p className="mb-4 text-sm text-muted-foreground">保存镜头文字后，可在主画布制作静帧。此操作免费。</p>
            <div className="space-y-3">
                <label className="block">
                    场景
                    <Input aria-label="场景" value={scene} maxLength={240} disabled={save.isPending} onChange={(e) => setScene(e.target.value)} />
                </label>
                <label className="block">
                    动作
                    <Input.TextArea aria-label="动作" value={action} maxLength={4000} disabled={save.isPending} onChange={(e) => setAction(e.target.value)} />
                </label>
                <label className="block">
                    对白（可选）
                    <Input.TextArea aria-label="对白" value={dialogue} maxLength={4000} disabled={save.isPending} onChange={(e) => setDialogue(e.target.value)} />
                </label>
                <label className="block">
                    静帧说明（可选）
                    <Input.TextArea aria-label="静帧说明" value={imagePrompt} maxLength={8000} disabled={save.isPending} onChange={(e) => setImagePrompt(e.target.value)} />
                </label>
            </div>
            {save.error ? (
                <p className="mt-3 text-sm text-destructive" role="alert">
                    {save.error.message}
                </p>
            ) : null}
        </AppModal>
    );
}
