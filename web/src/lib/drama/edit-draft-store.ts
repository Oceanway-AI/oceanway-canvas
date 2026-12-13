import localforage from "localforage";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";

export type DramaLocalEdit<T> = { version: 1; baseline: T; value: T; updatedAt: number };
export type DramaDraftStorage = Pick<LocalForage, "getItem" | "setItem" | "removeItem">;

export function dramaEditDraftKey(scope: string, workspaceId: string, projectId: string, objectId: string) {
    if (!scope || scope === "guest" || !projectId || !objectId) return null;
    return JSON.stringify([scope, workspaceId, projectId, objectId]);
}

/** All writes and deletes for one editor stay ordered, including after its component unmounts. */
export function createDramaEditDraftStore(storage: DramaDraftStorage) {
    const writes = new Map<string, Promise<void>>();
    const queue = (key: string, operation: () => Promise<unknown>) => {
        const prior = writes.get(key) ?? Promise.resolve();
        const result = prior
            .catch(() => {})
            .then(operation)
            .then(() => {});
        writes.set(key, result);
        void result
            .finally(() => {
                if (writes.get(key) === result) writes.delete(key);
            })
            .catch(() => {});
        return result;
    };
    return {
        async read<T>(key: string) {
            await writes.get(key);
            const value = await storage.getItem<DramaLocalEdit<T>>(key);
            return value?.version === 1 && typeof value.updatedAt === "number" && value.baseline !== undefined && value.value !== undefined ? value : null;
        },
        write<T>(key: string, baseline: T, value: T) {
            return queue(key, () => storage.setItem(key, { version: 1, baseline, value, updatedAt: Date.now() } satisfies DramaLocalEdit<T>));
        },
        remove(key: string) {
            return queue(key, () => storage.removeItem(key));
        },
    };
}

export const dramaEditDraftStore = createDramaEditDraftStore(localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_editor_drafts" }));
