import { siteURL } from "@/lib/site-url";
import type { WorkspaceProjectSummary } from "@/services/api/workspace-projects";
import { useUserStore } from "@/stores/use-user-store";

export const projectSiteNames = { studio: "Studio", drama: "Drama", commerce: "Commerce" } as const;
export const projectTypeNames = { general: "通用创作", "short-drama": "影视项目", commerce: "商品项目" } as const;

export function workspaceProjectScope() {
    const state = useUserStore.getState();
    return JSON.stringify([state.user?.id, state.workspaceContext?.workspaceId, state.workspaceContext?.membershipGeneration]);
}

export function useWorkspaceProjectScope() {
    return useUserStore((state) => JSON.stringify([state.user?.id, state.workspaceContext?.workspaceId, state.workspaceContext?.membershipGeneration]));
}

export function projectDetailPath(projectId: string) {
    return `/projects/${encodeURIComponent(projectId)}`;
}

export function projectCanvasPath(project: Pick<WorkspaceProjectSummary, "id" | "homeSite">, canvasId: string) {
    const params = new URLSearchParams({ projectId: project.id });
    if (project.homeSite === "drama") params.set("drama", project.id);
    return `/canvas/${encodeURIComponent(canvasId)}?${params}`;
}

export function projectNativeURL(project: WorkspaceProjectSummary) {
    const path = project.homeSite === "commerce" ? `/ecommerce?project=${encodeURIComponent(project.id)}` : projectDetailPath(project.id);
    return siteURL(project.homeSite, path);
}
