export type TreeRow = { id: string; pid?: string | number | null };
export type TreeNode = { id: string; x: number; y: number; width: number; height: number; depth: number };
export const clampTreeZoom = (zoom: number) => Math.max(0.55, Math.min(2.5, zoom));
export const fitAppearanceTree = (width: number, height: number, treeWidth: number, treeHeight: number) => clampTreeZoom(Math.min(width / Math.max(1, treeWidth), height / Math.max(1, treeHeight)));
/** A display-only forest; malformed ancestry never rewrites saved relationships. */
export function layoutAppearanceTree(rows: readonly TreeRow[]) {
    const ids = new Set(rows.map((row) => row.id)),
        parents = new Map<string, string | null>();
    for (const row of rows) parents.set(row.id, row.pid && String(row.pid) !== "0" && ids.has(String(row.pid)) ? String(row.pid) : null);
    const complete = new Set<string>();
    for (const row of rows) {
        const path = new Set<string>();
        let id: string | null = row.id;
        while (id !== null && !complete.has(id)) {
            if (path.has(id)) {
                parents.set(id, null);
                break;
            }
            path.add(id);
            id = parents.get(id) ?? null;
        }
        for (const item of path) complete.add(item);
    }
    const children = new Map<string | null, string[]>();
    for (const [id, parent] of parents) {
        const list = children.get(parent) || [];
        list.push(id);
        children.set(parent, list);
    }
    const nodes: TreeNode[] = [],
        edges: { from: string; to: string }[] = [];
    // Iterative traversal also keeps corrupt, unusually deep historical data renderable.
    const stack = (children.get(null) || [])
        .slice()
        .reverse()
        .map((id) => ({ id, depth: 0, exit: false }));
    const order: string[] = [];
    const positions = new Map<string, number>();
    let leaf = 0,
        maxDepth = 0;
    while (stack.length) {
        const item = stack.pop()!,
            kids = children.get(item.id) || [];
        if (!item.exit) {
            order.push(item.id);
            stack.push({ ...item, exit: true });
            for (const id of [...kids].reverse()) stack.push({ id, depth: item.depth + 1, exit: false });
            continue;
        }
        const x = kids.length ? (positions.get(kids[0])! + positions.get(kids[kids.length - 1])!) / 2 : 24 + leaf++ * 292;
        positions.set(item.id, x);
        maxDepth = Math.max(maxDepth, item.depth);
        nodes.push({ id: item.id, x, y: 24 + item.depth * 382, width: 260, height: 330, depth: item.depth });
    }
    const byId = new Map(nodes.map((node) => [node.id, node]));
    for (const [id, parent] of parents) if (parent !== null) edges.push({ from: parent, to: id });
    return { nodes: order.map((id) => byId.get(id)!), edges, width: Math.max(308, leaf * 292 + 16), height: rows.length ? maxDepth * 382 + 378 : 298 };
}

/** Change only display coordinates; each orientation retains the same ancestry and node sizes. */
export function orientAppearanceTree(tree: ReturnType<typeof layoutAppearanceTree>, horizontal: boolean) {
    if (!horizontal) return tree;
    const nodes = tree.nodes.map((node) => ({ ...node, x: 24 + node.depth * 316, y: 24 + ((node.x - 24) * 382) / 292 }));
    return { ...tree, nodes, width: Math.max(308, ...nodes.map((node) => node.x + node.width + 24)), height: Math.max(378, ...nodes.map((node) => node.y + node.height + 24)) };
}

export type TreePositions = Record<string, { x: number; y: number }>;
/** Saved positions only affect live nodes. New nodes retain their automatic location. */
export function positionAppearanceTree(tree: ReturnType<typeof layoutAppearanceTree>, positions: TreePositions) {
    const nodes = tree.nodes.map((node) => {
        const p = positions[node.id];
        return p && Number.isFinite(p.x) && Number.isFinite(p.y) ? { ...node, x: Math.max(0, Math.min(1000000, p.x)), y: Math.max(0, Math.min(1000000, p.y)) } : node;
    });
    return { ...tree, nodes, width: Math.max(308, ...nodes.map((n) => n.x + n.width + 24)), height: Math.max(378, ...nodes.map((n) => n.y + n.height + 24)) };
}
