import { queryOptions, type QueryClient } from "@tanstack/react-query";
import { getDramaAssetSchemes, getDramaRemainingEstimate, type DramaRemainingEstimate } from "@/services/api/drama";
import { getRecommendedDramaSettingsPreset } from "@/services/api/drama-settings-presets";
import type { StudioWorkspaceContext } from "@/services/api/studio-workspace";
import { dramaModelCatalogQuery } from "./model-catalog-query";
import { dramaSummaryQuery } from "./drama-summary-query";

export function dramaPriceScope(userId?: string, workspace?: StudioWorkspaceContext | null) {
    return JSON.stringify([userId, workspace?.workspaceId, workspace?.membershipGeneration, workspace?.pickerSession]);
}

export function dramaPresetQuery(scope: string) {
    return queryOptions({
        queryKey: ["drama-recommended-settings-preset", scope],
        queryFn: ({ signal }) => getRecommendedDramaSettingsPreset(signal),
        staleTime: 60_000,
    });
}

export function dramaSchemesQuery(scope: string) {
    return queryOptions({
        queryKey: ["drama-asset-schemes", scope],
        queryFn: getDramaAssetSchemes,
        staleTime: 10 * 60_000,
    });
}

// The list has no consumer of its own. An observer there would abort these
// requests on the very navigation that needs them.
export function prefetchDramaCreation(client: QueryClient, userId: string, workspace?: StudioWorkspaceContext | null) {
    const scope = dramaPriceScope(userId, workspace);
    if (!workspace?.dramaPicker) void client.prefetchQuery(dramaModelCatalogQuery(userId, workspace));
    void client.prefetchQuery(dramaPresetQuery(scope));
    void client.prefetchQuery(dramaSchemesQuery(scope));
}

export function hasRemainingWork(plan?: DramaRemainingEstimate) {
    return Boolean(plan && (plan.prompts || plan.images || plan.videos));
}

export function dramaRemainingQuery(scope: string, projectId: string, version: string) {
    return queryOptions({
        queryKey: ["drama-remaining-estimate", scope, projectId, version],
        queryFn: ({ signal }) => getDramaRemainingEstimate(projectId, version, signal),
        retry: false,
        staleTime: 30_000,
    });
}

// Only for a confirmed project deep link. Hovering a card never prices it.
export async function prefetchDramaRemaining(client: QueryClient, scope: string, projectId: string, current: () => boolean) {
    const summary = dramaSummaryQuery(projectId);
    // The summary identifies the exact saved settings. The picker can still be loading.
    await client.prefetchQuery(summary);
    const state = client.getQueryState(summary.queryKey);
    const plan = state?.data?.production.remainingEstimate;
    if (!current() || state?.status !== "success" || state.isInvalidated || state.data?.project.id !== projectId || !plan?.version || !hasRemainingWork(plan)) return;
    await client.prefetchQuery(dramaRemainingQuery(scope, projectId, plan.version));
}
