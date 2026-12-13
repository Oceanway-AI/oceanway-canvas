import { localForageStorageForScope } from "@/lib/localforage-storage";
import { modelCatalogCanvasID } from "./model-catalog-context";
import type { ModelCatalogResponse } from "@/services/api/logical-models";
import type { StudioWorkspaceContext } from "@/services/api/studio-workspace";

// Page zero is always live. Platform versions its opaque continuation cursors
// against this payer's full directory, including permissions, prices and defaults.
export function catalogPageCache(userId: string, context: StudioWorkspaceContext | null, revision: string, cursor: string, position: number) {
    if (!revision || !cursor || !Number.isSafeInteger(position) || position < 1 || position > 64 || !context?.pickerSession || !context.supported || context.workspaceKind !== "personal" || context.userId !== userId || context.completeMediaPicker) return;
    const scope = JSON.stringify([userId, context.workspaceId, context.membershipGeneration, context.pickerSession, modelCatalogCanvasID(), revision, cursor]);
    const storage = localForageStorageForScope(userId);
    const key = `studio-catalog:summary-page:v1:${position}`;
    const valid = (page?: ModelCatalogResponse): boolean => {
        const channel = page?.channels?.[0];
        return Boolean(
            page?.source === "platform" &&
            page.catalogRevision === revision &&
            page.channels?.length === 1 &&
            channel?.id === "oceanway-platform" &&
            Array.isArray(channel.models) &&
            channel.models.length <= 50 &&
            channel.models.every((row) => row.platform?.state === "summary" && row.platform.model_name === row.modelKey) &&
            (!page.hasMore || (page.nextCursor && page.nextCursor !== cursor)),
        );
    };
    return {
        async read(): Promise<ModelCatalogResponse | undefined> {
            try {
                const raw = await storage.getItem(key);
                if (!raw) return;
                const saved = JSON.parse(raw);
                if (saved.scope === scope && Date.now() < saved.expires && valid(saved.page)) return saved.page;
            } catch {
                /* Storage is optional; fall back to the live page. */
            }
        },
        async remember(page: ModelCatalogResponse) {
            if (!valid(page)) return;
            try {
                await storage.setItem(key, JSON.stringify({ scope, expires: Date.now() + 5 * 60_000, page }));
            } catch {
                /* Never block a live directory on local storage. */
            }
        },
    };
}
