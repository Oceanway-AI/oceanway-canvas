import { dramaSegmentPath } from "@/lib/drama/workspace-route";
import { projectCanvasPath, projectDetailPath, projectNativePath } from "@/lib/workspace-project-links";
import type { MaterialProjectUse, MaterialUseLocation, WorkspaceProjectSummary } from "@/services/api/workspace-projects";

export function materialUseDescription({ linked, locations, incomplete }: MaterialProjectUse) {
    if (locations.some((row) => !["history", "source", "output"].includes(row.kind))) return "当前使用";
    if (locations.some((row) => row.kind === "history")) return linked ? "项目参考 · 历史使用" : "历史使用";
    if (locations.some((row) => row.kind === "source")) return "来源作品";
    if (locations.length) return "视频版本";
    return incomplete ? "项目参考" : "仅作参考";
}

export function materialUsePath(project: WorkspaceProjectSummary, row?: MaterialUseLocation) {
    if (row?.canvasId) {
        const path = projectCanvasPath(project, row.canvasId);
        return row.nodeId ? path + "&focusNode=" + encodeURIComponent(row.nodeId) : path;
    }
    if (project.homeSite === "drama") {
        if (row?.episodeId && row.segmentId) return dramaSegmentPath(encodeURIComponent(project.id), encodeURIComponent(row.episodeId), row.segmentId, row.segmentIndex);
        if (row?.castId) return projectDetailPath(project.id) + "?view=cast&cast=" + encodeURIComponent(row.castId);
    }
    return projectNativePath(project);
}

export function materialUseLabel(row: MaterialUseLocation) {
    const segment = row.episodeId ? `第 ${row.episodeNumber} 集 · 第 ${row.segmentIndex + 1} 段` : "";
    switch (row.kind) {
        case "cast":
            return `资产 · ${row.name}`;
        case "canvas":
            return `画布 · ${row.name || "未命名画布"}`;
        case "segment":
            return `${segment} · 片段参考`;
        case "shot":
            return segment ? `${segment} · 镜头 ${(row.position ?? 0) + 1}` : `镜头 · ${row.name || row.shotId}`;
        case "output":
            return `${segment} · 视频 V${row.version}`;
        case "source":
            return `${segment} · 原始生成 V${row.version}`;
        case "history":
            return `${segment} · 视频 V${row.version} · ${row.position ? "参考图 " + row.position : "参考图（顺序未知）"}`;
    }
}
