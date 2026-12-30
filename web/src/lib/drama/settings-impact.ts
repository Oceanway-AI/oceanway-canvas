import type { DramaCast, DramaEpisodeDetail, DramaSettings } from "@/services/api/drama";

/** Describe regeneration, without invalidating or replacing the user's existing work. */
export function dramaSettingsImpact(current: DramaSettings, next: DramaSettings): string[] {
    const changed = (a: unknown, b: unknown) => JSON.stringify(a ?? null) !== JSON.stringify(b ?? null);
    const keysChanged = (keys: (keyof DramaSettings)[]) => keys.some((key) => changed(current[key], next[key]));
    const modelChanged = (keys: (keyof DramaSettings["models"])[]) => keys.some((key) => changed(current.models[key], next.models[key]));
    const effects: string[] = [];
    if (keysChanged(["bibleSkill"]) || modelChanged(["bibleText"])) effects.push("资产提取规则已改变；已有角色、场景和道具描述不会自动更新，需在作品资产重新整理相关设定。");
    if (keysChanged(["assets", "stylePrompt", "styleName"]) || modelChanged(["image", "characterImage", "sceneImage", "propImage"]))
        effects.push("要让已有资产使用新的图片方案，需在作品资产重新生成相关参考图；引用旧图的视频需随后重做，锁定或已上传的素材保留。");
    if (keysChanged(["storyboard", "episodeSeconds", "scriptSkill", "novelDialogueMode", "language"]) || modelChanged(["scriptText"])) effects.push("要让已有分镜使用新的拆分规则，需在对应集重新改编分镜，并重写相关提示词；已有视频不会随设置改变。");
    if (keysChanged(["promptSkill", "worldNotes", "videoContinuity", "soundMode"]) || modelChanged(["promptText"])) effects.push("要让已有提示词使用新配置，需在对应剧情段重新撰写提示词，再重新生成相关视频。");
    if (keysChanged(["videoResolution", "referenceLimit"]) || modelChanged(["video"])) effects.push("新的视频模型、分辨率或参考图上限只用于之后的请求；已有视频需重新生成才能应用。");
    if (modelChanged(["text"]) || keysChanged(["textThinking"])) effects.push("文字模型或思考设置只影响之后的文字任务；已有资产描述、分镜和提示词如需应用，须重新执行相应步骤。");
    if (keysChanged(["planSkill", "episodeMode", "chaptersPerEpisode"])) effects.push("分集配置只用于尚未规划的章节；已有集和其内容保留。");
    return effects;
}

/** Only existing results are candidates for rework; unfinished content uses the next settings normally. */
export function dramaSettingsImpactScope(current: DramaSettings, next: DramaSettings, cast: DramaCast[]) {
    const changed = (a: unknown, b: unknown) => JSON.stringify(a ?? null) !== JSON.stringify(b ?? null);
    const keys = (names: (keyof DramaSettings)[]) => names.some((key) => changed(current[key], next[key]));
    const model = (key: keyof DramaSettings["models"], fallback: keyof DramaSettings["models"]) =>
        changed(current.models[key]?.modelKey ? current.models[key] : current.models[fallback], next.models[key]?.modelKey ? next.models[key] : next.models[fallback]);
    const assetIds = cast
        .filter((item) => {
            if (!item.imageResourceId) return false;
            const key = item.kind === "character" ? "characterImage" : item.kind === "scene" ? "sceneImage" : "propImage";
            const fields = item.kind === "character" ? (["mode", "characterRatio", "characterPrompt", "resolution"] as const) : item.kind === "scene" ? (["scenePrompt", "sceneResolution"] as const) : (["propPrompt", "propResolution"] as const);
            return keys(["stylePrompt", "styleName"]) || model(key, "image") || fields.some((field) => changed(current.assets?.[field], next.assets?.[field]));
        })
        .map((item) => item.id);
    return {
        assetIds,
        descriptions: keys(["bibleSkill"]) || model("bibleText", "text") || changed(current.textThinking?.bible, next.textThinking?.bible),
        shots: keys(["storyboard", "episodeSeconds", "scriptSkill", "novelDialogueMode", "language"]) || model("scriptText", "text") || changed(current.textThinking?.script, next.textThinking?.script),
        prompts: keys(["promptSkill", "worldNotes", "videoContinuity", "soundMode"]) || model("promptText", "text") || changed(current.textThinking?.prompt, next.textThinking?.prompt),
        videos: keys(["videoResolution", "referenceLimit"]) || model("video", "video"),
    };
}

export function dramaSettingsEpisodeImpact(detail: DramaEpisodeDetail, scope: ReturnType<typeof dramaSettingsImpactScope>) {
    const assets = new Set(scope.assetIds);
    return {
        shots: scope.shots ? detail.shots : [],
        segments: detail.segments.flatMap((segment) => {
            const referenceChanged = segment.request.references.some((reference) => reference.sent && assets.has(reference.castId));
            const prompt = Boolean(segment.videoPrompt) && (scope.shots || scope.prompts);
            const video = Boolean(segment.videoResourceId) && (scope.shots || scope.prompts || scope.videos || referenceChanged);
            return prompt || video ? [{ segment, prompt, video, referenceChanged }] : [];
        }),
    };
}
