import { queryOptions } from "@tanstack/react-query";
import { getDramaModels } from "@/services/api/drama";
import type { StudioWorkspaceContext } from "@/services/api/studio-workspace";

export function dramaModelCatalogQuery(userId?: string, context?: StudioWorkspaceContext | null) {
    return queryOptions({
        queryKey: ["drama-models", userId, context?.workspaceId, context?.membershipGeneration, context?.pickerSession],
        queryFn: ({ signal }) => getDramaModels(signal),
        staleTime: 60_000,
    });
}
