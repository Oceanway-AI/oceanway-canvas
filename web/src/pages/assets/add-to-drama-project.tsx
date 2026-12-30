import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { App } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { ReferenceProjectSelect } from "@/components/assets/reference-project-select";
import { useWorkspaceProjectScope, workspaceProjectScope } from "@/lib/workspace-project-scope";
import { addLibraryReferenceToDramaProject } from "@/services/library-project-reference";

import type { LibraryAsset } from "./asset-library-format";

export function AddToDramaProject({ asset, onClose }: { asset: LibraryAsset; onClose: () => void }) {
    const scope = useWorkspaceProjectScope();
    return <ScopedReference key={scope + asset.id} scope={scope} asset={asset} onClose={onClose} />;
}

function ScopedReference({ asset, onClose, scope }: { asset: LibraryAsset; onClose: () => void; scope: string }) {
    const client = useQueryClient();
    const { message } = App.useApp();
    const [projectId, setProjectId] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const submit = async () => {
        if (!projectId || busy || scope !== workspaceProjectScope()) return;
        setBusy(true);
        setError("");
        try {
            await addLibraryReferenceToDramaProject(projectId, asset, scope);
            if (scope !== workspaceProjectScope()) return;
            void client.invalidateQueries({ queryKey: ["workspace-project"] });
            void client.invalidateQueries({ queryKey: ["material-usage", scope] });
            void client.invalidateQueries({ queryKey: ["project-references", scope, projectId] });
            void client.invalidateQueries({ queryKey: ["project-files", scope] });
            void client.invalidateQueries({ queryKey: ["asset-library"] });
            void client.invalidateQueries({ queryKey: ["asset-picker"] });
            message.success("已加入项目素材的手动参考");
            onClose();
        } catch (e) {
            setError(e instanceof Error ? e.message : "加入项目失败");
        } finally {
            setBusy(false);
        }
    };
    return (
        <AppModal open title="加入项目参考" okText="确认加入" onCancel={onClose} onOk={() => void submit()} confirmLoading={busy} okButtonProps={{ disabled: !projectId }}>
            <p className="mb-3">{asset.title}</p>
            <ReferenceProjectSelect
                value={projectId}
                onChange={(id) => {
                    setProjectId(id);
                    setError("");
                }}
                disabled={busy}
            />
            <p className="mt-3 text-sm text-muted-foreground">加入后可在作品内查看，保留镜头和角色的当前用图。</p>
            {error ? (
                <p role="alert" className="text-destructive">
                    {error}
                </p>
            ) : null}
        </AppModal>
    );
}
