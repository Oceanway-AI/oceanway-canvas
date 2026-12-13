import type { DramaCast } from "@/services/api/drama";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";

/** Retire presentation-only cards. Native nodes keep their IDs, media, edges
 * and absolute positions. User notes/frames remain ordinary canvas content. */
export function reconcileDramaAssetCards(projectId: string, nodes: CanvasNodeData[], cast: DramaCast[], connections: readonly CanvasConnection[] = []) {
    const linked = new Set(connections.flatMap((edge) => [edge.fromNodeId, edge.toNodeId]));
    const castIds = new Set(cast.map((item) => item.id));
    const retired = new Set(nodes.filter((node) => node.metadata?.dramaAssetCard?.projectId === projectId).map((node) => node.id));
    return nodes.flatMap<CanvasNodeData>((node) => {
        const binding = node.metadata?.dramaBinding;
        if (node.type === CanvasNodeType.Text && binding?.projectId === projectId && binding.kind === "cast" && castIds.has(binding.id) && ["name", "appearance", "description", "imagePrompt"].includes(binding.field)) {
            const dirty = String(node.metadata?.content || "") !== binding.baseline;
            if (!dirty && !linked.has(node.id)) return [];
            const { dramaBinding: _binding, dramaRef: _ref, dramaPresentationKey: _key, ...metadata } = node.metadata!;
            return [{ ...node, parentId: retired.has(node.parentId || "") ? undefined : node.parentId, metadata, title: `${node.title} · ${dirty ? "未保存草稿" : "保留笔记"}` }];
        }
        if (retired.has(node.id)) {
            const hasManualChildren = nodes.some((child) => child.parentId === node.id && !child.metadata?.dramaBinding);
            if (!hasManualChildren && !linked.has(node.id)) return [];
            const { dramaAssetCard: _card, ...metadata } = node.metadata!;
            return [{ ...node, metadata }];
        }
        if (retired.has(node.parentId || "") && binding?.kind === "cast") return [{ ...node, parentId: undefined }];
        return [node];
    });
}
