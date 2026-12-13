import { compareDramaLooks } from "@/lib/drama/segment-looks";
import { createCanvasNode } from "./canvas-project-domain";
import { buildDramaAssetUsage } from "@/lib/drama/asset-usage";
import type { DramaCast, DramaEpisodeDetail, DramaEpisodeRow } from "@/services/api/drama";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

/** Scope follows prepared assets and actual shot/reference IDs, never display names. */
export function dramaEpisodeCastIds(detail: DramaEpisodeDetail, cast: readonly DramaCast[]) {
    const ids = new Set<string>();
    try {
        const prepared: unknown = JSON.parse(detail.episode.assetCastIdsJson || "[]");
        if (Array.isArray(prepared))
            prepared.forEach((id) => {
                if (typeof id === "string") ids.add(id);
            });
    } catch {
        /* Old works can still be located by their actual shot references. */
    }
    const usage = buildDramaAssetUsage(detail, cast);
    [...usage.segments.flatMap((segment) => segment.assets), ...usage.unassignedShots.flatMap((shot) => shot.assets)].forEach((asset) => {
        if (asset.castId) ids.add(asset.castId);
    });
    for (const asset of cast) if (ids.has(asset.id) && asset.parentId) ids.add(asset.parentId);
    return ids;
}

const sectionPrefix = (projectId: string) => `drama-section:${projectId}:`;

/** Explicit layout command. Ordinary refresh never reflows user positions.
 * Only business roots (and their children) move. Free/manual groups stay intact.
 * Native frames are presentation only: no copied assets, changed bindings or tasks.
 */
export function organizeDramaCanvas(nodes: CanvasNodeData[], projectId: string, cast: readonly DramaCast[], episodes: readonly Pick<DramaEpisodeRow, "id" | "number">[]) {
    const prefix = sectionPrefix(projectId);
    const sections = new Map(nodes.filter((node) => node.id.startsWith(prefix)).map((node) => [node.id, node]));
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const castById = new Map(cast.map((item) => [item.id, item]));
    const episodeById = new Map(episodes.map((item) => [item.id, item]));
    const groups = new Map<string, { title: string; order: number; columns: number; roots: CanvasNodeData[] }>();
    const add = (key: string, title: string, order: number, columns: number, node: CanvasNodeData) => {
        if (!groups.has(key)) groups.set(key, { title, order, columns, roots: [] });
        groups.get(key)!.roots.push(node);
    };
    for (const node of nodes) {
        if (sections.has(node.id) || (node.parentId && byId.has(node.parentId) && !sections.has(node.parentId))) continue;
        const ref = node.metadata?.dramaRef;
        const binding = node.metadata?.dramaBinding;
        if (ref?.projectId !== projectId && binding?.projectId !== projectId) continue;
        if (ref?.kind === "cast" || binding?.kind === "cast") {
            const asset = castById.get(ref?.id || binding!.id);
            if (!asset) continue;
            const kind = asset.kind;
            add(kind, kind === "character" ? "02 · 角色与造型" : kind === "scene" ? "03 · 场景" : "04 · 道具", kind === "character" ? 2 : kind === "scene" ? 3 : 4, 4, node);
        } else if (binding?.kind === "chapter" || binding?.kind === "episode") {
            add("script", "01 · 原文与剧本", 1, 2, node);
        } else if (ref?.kind === "final") {
            add("final", "06 · 成片", 10000, 2, node);
        } else {
            const episodeId = ref?.episodeId || binding?.episodeId;
            const episode = episodeId && episodeById.get(episodeId);
            if (episode) add(`episode:${episode.id}`, `05 · 第 ${episode.number} 集 · 分镜 → 提示词与参考 → 视频`, 100 + episode.number, 1, node);
        }
    }
    if (!groups.size) return nodes;
    const children = new Map<string, CanvasNodeData[]>();
    for (const node of nodes) if (node.parentId) children.set(node.parentId, [...(children.get(node.parentId) || []), node]);
    const descendants = (root: CanvasNodeData): CanvasNodeData[] => {
        const result: CanvasNodeData[] = [],
            seen = new Set<string>();
        const visit = (node: CanvasNodeData) => {
            if (seen.has(node.id)) return;
            seen.add(node.id);
            result.push(node);
            (children.get(node.id) || []).forEach(visit);
        };
        visit(root);
        return result;
    };
    const movable = new Set([...groups.values()].flatMap((group) => group.roots.flatMap((root) => descendants(root).map((node) => node.id))));
    const untouched = nodes.filter((node) => !movable.has(node.id) && !sections.has(node.id));
    // Do not put generated sections over free notes or hand-built groups.
    const originX = untouched.length ? Math.max(...untouched.map((node) => node.position.x + node.width)) + 200 : 80;
    const updated = new Map<string, CanvasNodeData>();
    const newSections: CanvasNodeData[] = [];
    let x = originX;
    for (const [key, group] of [...groups].sort((a, b) => a[1].order - b[1].order)) {
        group.roots.sort((a, b) => {
            const ar = a.metadata?.dramaRef,
                br = b.metadata?.dramaRef;
            const ab = a.metadata?.dramaBinding,
                bb = b.metadata?.dramaBinding;
            const left = castById.get(ar?.id || ab?.id || ""),
                right = castById.get(br?.id || bb?.id || "");
            if (left && right) return compareDramaLooks(left, right, castById);
            return (castById.get(ar?.id || ab?.id || "")?.position ?? ar?.segmentIndex ?? ab?.index ?? 0) - (castById.get(br?.id || bb?.id || "")?.position ?? br?.segmentIndex ?? bb?.index ?? 0) || a.id.localeCompare(b.id);
        });
        const id = prefix + key;
        // Native frames cannot nest. Episode columns keep their existing segment
        // frames intact and use a text heading rather than a second parent frame.
        const framed = group.roots.every((node) => node.type !== CanvasNodeType.Frame);
        const chunks = group.roots.map((root) => {
            const members = descendants(root);
            return {
                root,
                members,
                left: Math.min(...members.map((n) => n.position.x)),
                top: Math.min(...members.map((n) => n.position.y)),
                right: Math.max(...members.map((n) => n.position.x + n.width)),
                bottom: Math.max(...members.map((n) => n.position.y + n.height)),
            };
        });
        const cellWidth = Math.max(...chunks.map((chunk) => chunk.right - chunk.left));
        const familyOf = (node: CanvasNodeData) => {
            const item = castById.get(node.metadata?.dramaRef?.id || node.metadata?.dramaBinding?.id || "");
            return key === "character" && item ? item.parentId || item.id : node.id;
        };
        const counts = new Map<string, number>();
        for (const chunk of chunks) {
            const family = familyOf(chunk.root);
            counts.set(family, (counts.get(family) || 0) + 1);
        }
        const columns = Math.min(Math.max(group.columns, ...counts.values()), chunks.length);
        let column = 0;
        let y = 160,
            rowHeight = 0;
        chunks.forEach((chunk, index) => {
            const family = familyOf(chunk.root);
            if (column >= columns || (column && (index === 0 || family !== familyOf(chunks[index - 1].root)) && column + counts.get(family)! > columns)) {
                column = 0;
                y += rowHeight + 64;
                rowHeight = 0;
            }
            const dx = x + 48 + column * (cellWidth + 48) - chunk.left,
                dy = y - chunk.top;
            for (const member of chunk.members) updated.set(member.id, { ...member, ...(member.id === chunk.root.id && framed ? { parentId: id } : {}), position: { x: member.position.x + dx, y: member.position.y + dy } });
            column++;
            rowHeight = Math.max(rowHeight, chunk.bottom - chunk.top);
        });
        const width = columns * (cellWidth + 48) + 48,
            height = y + rowHeight + 48 - 80;
        const previous = sections.get(id);
        const frame = previous || createCanvasNode(framed ? CanvasNodeType.Frame : CanvasNodeType.Text, { x, y: 80 });
        newSections.push({
            ...frame,
            id,
            title: group.title,
            position: { x, y: 80 },
            width,
            height: framed ? height : 56,
            metadata: { ...frame.metadata, ...(framed ? { frame: { collapsed: false, expandedWidth: width, expandedHeight: height } } : { content: group.title }) },
        });
        x += width + 200;
    }
    // Empty former sections may contain user notes; preserve them and their contents.
    const replacements = new Map(newSections.map((node) => [node.id, node]));
    return [...nodes.map((node) => updated.get(node.id) || replacements.get(node.id) || node), ...newSections.filter((node) => !byId.has(node.id))];
}
