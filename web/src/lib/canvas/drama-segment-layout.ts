import { FRAME_HEADER_HEIGHT, FRAME_PADDING } from "./canvas-frame";
import { findAvailableGenerationGroupPosition } from "./canvas-generation-layout";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { DramaSegment } from "@/services/api/drama";

// Allow space for node titles above the body and connection handles at its sides.
const inset = FRAME_PADDING + 16;
const topInset = FRAME_HEADER_HEIGHT + inset;
const gap = 48;
const rowGap = 56;

function fitFrame(frame: CanvasNodeData, children: CanvasNodeData[], shrink: boolean) {
    if (!children.length) return frame;
    const previous = frame.metadata?.frame;
    const left = Math.min(frame.position.x, ...children.map((n) => n.position.x - inset));
    const top = Math.min(frame.position.y, ...children.map((n) => n.position.y - topInset));
    const right = Math.max(...children.map((n) => n.position.x + n.width + inset), shrink ? left : frame.position.x + (previous?.collapsed ? previous.expandedWidth : frame.width));
    const bottom = Math.max(...children.map((n) => n.position.y + n.height + inset), shrink ? top : frame.position.y + (previous?.collapsed ? previous.expandedHeight : frame.height));
    const width = Math.ceil(right - left - 0.00001),
        height = Math.ceil(bottom - top - 0.00001);
    if (Math.abs(left - frame.position.x) < 0.00001 && Math.abs(top - frame.position.y) < 0.00001 && previous?.expandedWidth === width && previous?.expandedHeight === height && (previous.collapsed || (width === frame.width && height === frame.height)))
        return frame;
    return {
        ...frame,
        position: { x: left, y: top },
        width: previous?.collapsed ? frame.width : width,
        height: previous?.collapsed ? frame.height : height,
        metadata: { ...frame.metadata, frame: { ...previous, collapsed: Boolean(previous?.collapsed), expandedWidth: width, expandedHeight: height } },
    };
}

export function encloseDramaSegment(nodes: CanvasNodeData[], frame: CanvasNodeData) {
    const next = fitFrame(
        frame,
        nodes.filter((n) => n.parentId === frame.id),
        false,
    );
    return next === frame ? nodes : nodes.map((n) => (n.id === frame.id ? next : n));
}

/** All coordinates are canvas coordinates. Only the selected segment's managed content moves. */
export function arrangeDramaSegment(nodes: CanvasNodeData[], frameId: string, references?: DramaSegment["request"]["references"]) {
    const frame = nodes.find((n) => n.id === frameId);
    const segment = frame?.metadata?.dramaRef;
    if (frame?.type !== CanvasNodeType.Frame || segment?.kind !== "segment" || frame.metadata?.locked) return nodes;
    const lanes: CanvasNodeData[][] = [[], [], []];
    const fixed: CanvasNodeData[] = [];
    const prefix = "segment:" + segment.id + ":";
    for (const node of nodes) {
        const meta = node.metadata;
        const binding = meta?.dramaBinding;
        const field = binding?.projectId === segment.projectId && binding.id === segment.id && (binding.kind === "shots" || binding.kind === "segment") ? binding.field : undefined;
        // Reattach an unparented canonical output, while respecting deliberate membership in a free group.
        if (node.parentId !== frameId && (node.parentId || !field)) continue;
        const reference = node.type === CanvasNodeType.Image && (meta?.dramaPresentationKey?.startsWith(prefix) || (meta?.dramaRef?.kind === "cast" && meta.dramaRef.projectId === segment.projectId && !binding));
        if (!meta?.locked && (field === "shots" || field === "videoPrompt")) lanes[0].push(node);
        else if (!meta?.locked && reference) lanes[1].push(node);
        else if (!meta?.locked && field === "videoResourceId") lanes[2].push(node);
        else if (node.parentId === frameId) fixed.push(node);
    }
    fixed.sort((a, b) => a.position.y - b.position.y);
    lanes[0].sort((a, b) => Number(b.metadata?.dramaBinding?.field === "shots") - Number(a.metadata?.dramaBinding?.field === "shots"));
    const rank = (node: CanvasNodeData) => {
        if (node.metadata?.dramaPresentationKey === prefix + "first-frame") return Infinity;
        const castId = node.metadata?.dramaRef?.id;
        const index = references?.findIndex((r) => (castId ? r.castId === castId : !r.castId && "resource:" + r.resourceId === node.metadata?.storageKey));
        return index !== undefined && index >= 0 ? index : Number(node.title?.match(/参考图\s*(\d+)/)?.[1] || 10000) - 1;
    };
    lanes[1].sort((a, b) => rank(a) - rank(b));
    const placed = new Map<string, CanvasNodeData>();
    const top = Math.min(frame.position.y + topInset, ...fixed.map((n) => n.position.y));
    let left = Math.min(frame.position.x + inset, ...fixed.map((n) => n.position.x));
    for (const [lane, items] of lanes.entries()) {
        if (!items.length) continue;
        const columns = lane === 1 ? Math.min(3, items.length) : 1;
        const sizes = items.map((n) => {
            if (!n.metadata?.manualSize && !n.metadata?.freeResize) {
                if (lane === 0) return { width: 640, height: n.metadata?.dramaBinding?.field === "shots" ? 360 : 260 };
                if (lane === 1 && n.metadata?.dramaPresentationKey !== prefix + "first-frame") return { width: 160, height: 160 };
            }
            return { width: n.width, height: n.height };
        });
        const widths = Array.from({ length: columns }, (_, i) => Math.max(...sizes.filter((_, j) => j % columns === i).map((n) => n.width)));
        let y = top;
        for (let start = 0; start < items.length; start += columns) {
            const row = items.slice(start, start + columns);
            let x = left;
            let nextY = y;
            for (const [index, node] of row.entries()) {
                const { width, height } = sizes[start + index];
                let cardY = y;
                // Free notes, locked cards and local media remain exactly where their author put them.
                for (const obstacle of fixed) {
                    if (x < obstacle.position.x + obstacle.width + gap && x + width + gap > obstacle.position.x && cardY < obstacle.position.y + obstacle.height + rowGap && cardY + height + rowGap > obstacle.position.y) {
                        cardY = obstacle.position.y + obstacle.height + rowGap;
                    }
                }
                const same = node.parentId === frameId && Math.abs(node.position.x - x) < 0.00001 && Math.abs(node.position.y - cardY) < 0.00001 && node.width === width && node.height === height;
                placed.set(node.id, same ? node : { ...node, parentId: frameId, width, height, position: { x, y: cardY } });
                x += widths[index] + gap;
                nextY = Math.max(nextY, cardY + height + rowGap);
            }
            y = nextY;
        }
        left += widths.reduce((sum, w) => sum + w + gap, 0);
    }
    const fitted = fitFrame(frame, [...fixed, ...placed.values()], !frame.metadata?.manualSize);
    placed.set(frameId, fitted);
    if (!fixed.length) {
        // An enlarged segment may reach a neighbouring segment. Move the managed group together.
        const neighbours = nodes.filter((n) => n.parentId === frame.parentId && !placed.has(n.id));
        const position = findAvailableGenerationGroupPosition(neighbours, fitted.position, fitted);
        const dx = position.x - fitted.position.x,
            dy = position.y - fitted.position.y;
        if (dx || dy) for (const [id, node] of placed) placed.set(id, { ...node, position: { x: node.position.x + dx, y: node.position.y + dy } });
    }
    return nodes.some((n) => placed.has(n.id) && placed.get(n.id) !== n) ? nodes.map((n) => placed.get(n.id) || n) : nodes;
}
