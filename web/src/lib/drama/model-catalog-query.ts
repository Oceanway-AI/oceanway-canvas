import { queryOptions } from "@tanstack/react-query";
import { getDramaModels, type DramaModelCatalog } from "@/services/api/drama";
import type { PublicChannelCatalog } from "@/services/api/logical-models";
import type { readStudioPicker } from "@/services/api/personal-media-picker";
import type { StudioWorkspaceContext } from "@/services/api/studio-workspace";

export type PersonalChannel = PublicChannelCatalog & Partial<Pick<Awaited<ReturnType<typeof readStudioPicker>>, "revision" | "drama">>;

// Only the server's authenticated personal domains can provide choices. The
// editor projection is versioned with the very same form used by ModelPicker.
export function dramaCatalogFromPicker(text?: PersonalChannel, media?: PersonalChannel): DramaModelCatalog | undefined {
    if ((!text && !media) || [text, media].some((channel) => channel && (!channel.revision || channel.id !== "oceanway-platform"))) return;
    const catalog: DramaModelCatalog = {
        catalogRevision: JSON.stringify([text?.revision, media?.revision]),
        defaults: { text: {}, image: {}, video: {} },
        options: { text: [], image: [], video: [] },
        unavailable: { text: [], image: [], video: [] },
    };
    for (const row of [...(text?.models ?? []), ...(media?.models ?? [])]) {
        const capability = row.capability;
        if (capability !== "text" && capability !== "image" && capability !== "video") continue;
        const hint = capability === "text" ? undefined : media?.drama?.[row.modelKey];
        const choice = { channelId: "oceanway-platform", modelKey: row.modelKey, label: row.displayName };
        const reason = !row.available ? row.unavailableReason || "当前账号不可用" : capability !== "text" && hint?.capability !== capability ? "模型表单暂未就绪" : hint?.reason;
        if (reason) {
            catalog.unavailable![capability]!.push({ choice, reason });
            continue;
        }
        catalog.options[capability].push({ ...hint, capability, choice, label: row.displayName, priceLabel: row.priceLabel });
        if (row.platform?.is_default) catalog.defaults[capability] = choice;
    }
    return catalog;
}

export function dramaModelCatalogQuery(userId?: string, context?: StudioWorkspaceContext | null) {
    return queryOptions({
        queryKey: ["drama-models", userId, context?.workspaceId, context?.membershipGeneration, context?.pickerSession],
        queryFn: ({ signal }) => getDramaModels(signal),
        staleTime: 60_000,
    });
}
