import type { DramaCast } from "@/services/api/drama";

export type DramaCastGroup = {
    id: string;
    primary: DramaCast;
    members: DramaCast[];
};

/** Display groups only: every member keeps its original identity and parent. */
export function groupDramaCasts(cast: readonly DramaCast[]): DramaCastGroup[] {
    const byId = new Map(cast.map((item) => [item.id, item]));
    const parentRoots = new Map<string, string | undefined>();
    const parentRoot = (item: DramaCast) => {
        const path: string[] = [];
        const seen = new Set<string>();
        let current = item;
        let root: string | undefined;
        while (true) {
            if (parentRoots.has(current.id)) {
                root = parentRoots.get(current.id);
                break;
            }
            if (seen.has(current.id)) break;
            path.push(current.id);
            seen.add(current.id);
            const parent = current.parentId ? byId.get(current.parentId) : undefined;
            if (!parent || parent.kind !== current.kind || parent.projectId !== current.projectId) {
                root = current.id;
                break;
            }
            current = parent;
        }
        for (const id of path) parentRoots.set(id, root);
        return root ?? item.id;
    };
    const families = new Map<string, DramaCastGroup>();
    for (const item of cast) {
        const id = parentRoot(item);
        let family = families.get(id);
        if (!family) {
            family = { id, primary: byId.get(id)!, members: [] };
            families.set(id, family);
        }
        family.members.push(item);
    }

    return [...families.values()].map((group) => ({ ...group, members: [group.primary, ...group.members.filter((member) => member.id !== group.id)] }));
}

export function indexDramaCastGroups(groups: readonly DramaCastGroup[]) {
    return new Map(groups.flatMap((group) => group.members.map((member) => [member.id, group] as const)));
}
