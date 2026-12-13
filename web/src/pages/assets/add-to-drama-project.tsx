import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { Select } from "@/components/ui/base/select";
import { listProjects } from "@/services/api/projects";
import { addLibraryReferenceToDramaProject } from "@/services/library-project-reference";
import { useUserStore } from "@/stores/use-user-store";
import type { LibraryAsset } from "./asset-library-format";

export function AddToDramaProject({ asset, onClose }: { asset: LibraryAsset; onClose: () => void }) {
    const actor = useUserStore((s) => s.user?.id);
    const { message } = App.useApp();
    const [projectId, setProjectId] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const projects = useQuery({ queryKey: ["drama-reference-projects", actor], queryFn: () => listProjects(), retry: false });
    const options = (projects.data?.projects || []).filter((p) => p.project.type === "short-drama").map((p) => ({ value: p.project.id, label: p.project.name }));
    const submit = async () => {
        setBusy(true);
        setError("");
        try {
            await addLibraryReferenceToDramaProject(projectId, asset);
            message.success("已加入项目参考，可在作品画布的项目资产中引入");
            onClose();
        } catch (e) {
            setError(e instanceof Error ? e.message : "加入项目失败");
        } finally {
            setBusy(false);
        }
    };
    return (
        <AppModal open title="加入项目参考" okText="确认加入" onCancel={onClose} onOk={() => void submit()} confirmLoading={busy} okButtonProps={{ disabled: !projectId || !options.some((p) => p.value === projectId) }}>
            <p className="mb-3">{asset.title}</p>
            <Select
                ariaLabel="选择影视项目"
                appearance="field"
                showSearch
                optionFilterProp="label"
                value={projectId || undefined}
                options={options}
                onChange={(value: string) => setProjectId(value)}
                loading={projects.isFetching}
                placeholder="选择影视项目"
            />
            <p className="mt-3 text-sm text-muted-foreground">加入参考后可在项目画布中使用；镜头或角色的当前采用保持不变。</p>
            {projects.error || error ? (
                <p role="alert" className="text-destructive">
                    {error || projects.error?.message}
                </p>
            ) : null}
            {!projects.isPending && !projects.error && !options.length ? <p>请先创建影视项目。</p> : null}
        </AppModal>
    );
}
