import { useMutation } from "@tanstack/react-query";
import { App, Button } from "antd";
import { ArrowUpRight } from "lucide-react";
import type { WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import { projectNativeURL, projectSiteNames, workspaceProjectScope } from "./project-presentation";

export function ProjectNativeButton({ project, primary = false }: { project: WorkspaceProjectSummary; primary?: boolean }) {
    const { message } = App.useApp();
    const open = useMutation({
        mutationFn: async () => {
            const scope = workspaceProjectScope();
            const url = await projectNativeURL(project);
            if (scope === workspaceProjectScope()) window.location.assign(url);
        },
        onError: (error) => message.error(error.message),
    });
    return (
        <Button type={primary ? "primary" : "default"} icon={<ArrowUpRight className="size-4" />} loading={open.isPending} onClick={() => open.mutate()}>
            在 {projectSiteNames[project.homeSite]} 打开
        </Button>
    );
}
