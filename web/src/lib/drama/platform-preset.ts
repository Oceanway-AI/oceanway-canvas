import { useQuery } from "@tanstack/react-query";
import { previewDramaSettingsPreset } from "@/lib/drama/settings-presets";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import type { DramaRecommendedSettingsPreset, DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";
import { dramaPresetQuery, dramaPriceScope } from "./price-queries";
import { useUserStore } from "@/stores/use-user-store";

export function useRecommendedDramaSettingsPreset(enabled = true) {
    const userId = useUserStore((state) => state.user?.id);
    const workspace = useUserStore((state) => state.workspaceContext);
    const canUseSkills = useSkillLibraryAccess();
    return useQuery({
        ...dramaPresetQuery(dramaPriceScope(userId, workspace)),
        enabled: enabled && Boolean(userId),
        select: canUseSkills ? undefined : (preset): DramaRecommendedSettingsPreset => ({ ...preset, settings: { ...preset.settings, bibleSkill: undefined, scriptSkill: undefined, promptSkill: undefined } }),
    });
}

export function previewRecommendedDramaSettingsPreset(current: DramaSettingsSnapshot, preset: DramaRecommendedSettingsPreset, options: { canEditGrouping: boolean }) {
    const { episodeSeconds, novelDialogueMode, episodeMode, chaptersPerEpisode, reviewMode, mediaMode, videoContinuity, soundMode, storyboard, bibleSkill, scriptSkill, promptSkill } = preset.settings;
    const settings = { ...current.settings, episodeSeconds, novelDialogueMode, episodeMode, chaptersPerEpisode, reviewMode, mediaMode, videoContinuity, soundMode, storyboard, planSkill: undefined, bibleSkill, scriptSkill, promptSkill };
    return previewDramaSettingsPreset(current, { settings, budgetMicrocredits: current.budgetMicrocredits }, options);
}
