import type { AppProduct } from "@/lib/app-product";
import type { CanvasUnitLink, ProjectAsset, ProjectUnit } from "@/services/api/projects";
import { compactApiParams, http } from "@/services/api/request";

export type WorkspaceProjectSummary = {
    id: string;
    name: string;
    type: "general" | "short-drama" | "commerce";
    homeSite: AppProduct;
    status: string;
    revision: number;
    updatedAt: string;
    coverResourceId?: string;
    mainCanvasId?: string;
};

export type WorkspaceCanvasSummary = {
    id: string;
    projectId: string;
    title: string;
    role: "main" | "auxiliary";
    revision: number;
    updatedAt: string;
};

export type MaterialSync = "pending" | "synced" | "conflict" | "failed";

export type WorkspaceProjectDetail = {
    materialSync?: MaterialSync;
    project: WorkspaceProjectSummary;
    canvases: WorkspaceCanvasSummary[];
    content: Array<ProjectUnit & { parentId?: string; revision: number }>;
    materials: ProjectAsset[];
    canvasUnitLinks: CanvasUnitLink[];
};

export type WorkspaceProjectPage = { items: WorkspaceProjectSummary[]; nextCursor?: string };
export type WorkspaceProjectSite = AppProduct | "all";

export function listWorkspaceProjects(options: { site?: WorkspaceProjectSite; type?: WorkspaceProjectSummary["type"]; query?: string; cursor?: string; limit?: number } = {}, signal?: AbortSignal) {
    return http.get<WorkspaceProjectPage>("/workspace/projects", { params: compactApiParams(options), signal });
}

export function createWorkspaceProject(input: { name: string; type: "general" }, signal?: AbortSignal) {
    return http.post<WorkspaceProjectSummary>("/workspace/projects", input, { signal });
}

export function getWorkspaceProject(projectId: string, signal?: AbortSignal) {
    return http.get<WorkspaceProjectDetail>(`/workspace/projects/${encodeURIComponent(projectId)}`, { signal });
}

export function createWorkspaceProjectCanvas(projectId: string, input: { title?: string; role: WorkspaceCanvasSummary["role"] }, signal?: AbortSignal) {
    return http.post<WorkspaceCanvasSummary>(`/workspace/projects/${encodeURIComponent(projectId)}/canvases`, input, { signal });
}

export function ensureWorkspaceProjectMainCanvas(projectId: string, signal?: AbortSignal) {
    return createWorkspaceProjectCanvas(projectId, { role: "main" }, signal);
}

export type MaterialUseLocation = {
    kind: "canvas" | "cast" | "shot" | "segment" | "history" | "source" | "output";
    name?: string;
    assetVersionId?: string;
    canvasId?: string;
    nodeId?: string;
    shotId?: string;
    castId?: string;
    episodeId?: string;
    episodeNumber?: number;
    segmentId?: string;
    segmentIndex: number;
    takeId?: string;
    version?: number;
    position?: number;
    resourceId?: string;
};
export type MaterialProjectUse = {
    materialSync?: MaterialSync;
    project: WorkspaceProjectSummary;
    linked: boolean;
    locations: MaterialUseLocation[];
    incomplete?: boolean;
};
export type MaterialUsagePage = { items: MaterialProjectUse[]; freeCanvases?: { id: string; title: string; nodes: string[]; materialSync?: MaterialSync }[]; nextCursor?: string };
export function getMaterialUsage(assetId: string, cursor?: string, signal?: AbortSignal) {
    return http.get<MaterialUsagePage>(`/workspace/assets/${encodeURIComponent(assetId)}/usage`, { params: compactApiParams({ cursor, limit: 8 }), signal });
}
