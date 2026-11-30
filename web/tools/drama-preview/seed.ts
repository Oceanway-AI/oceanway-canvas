import type { DramaCast, DramaEpisodeDetail, DramaModelCatalog, DramaSettings, DramaSummary } from "../../src/services/api/drama";

export const models = Object.fromEntries(["text", "image", "video"].map((kind) => [kind, { channelId: "preview", modelKey: `preview-${kind}`, label: { text: "剧本模型", image: "形象模型", video: "视频模型" }[kind] }])) as DramaSettings["models"];
export const catalog: DramaModelCatalog = {
    defaults: models,
    options: {
        text: [{ choice: models.text, capability: "text", label: "剧本模型", priceLabel: "" }],
        image: [{ choice: models.image, capability: "image", label: "形象模型", priceLabel: "", imageRatios: ["16:9", "9:16", "1:1"], imageResolutions: ["2k"], defaultImageResolution: "2k" }],
        video: [
            {
                choice: models.video,
                capability: "video",
                label: "视频模型",
                priceLabel: "",
                maxVideoSeconds: 15,
                tailFrameChain: true,
                videoRatios: ["16:9", "9:16"],
                generateAudio: true,
                videoResolutions: ["720p"],
                defaultVideoResolution: "720p",
            },
        ],
    },
};
export function createSeed() {
    const projectId = "drama-preview";
    const settings: DramaSettings = {
        aspectRatio: "16:9",
        episodeSeconds: 45,
        stylePrompt: "东方奇幻，电影质感，柔和自然光",
        styleName: "东方奇幻",
        language: "中文普通话",
        assets: { mode: "portrait", characterPrompt: "{{角色名称}}，{{角色设定}}，角色形象参考", scenePrompt: "{{场景名称}}，{{场景设定}}，电影场景", characterRatio: "9:16", resolution: "2k", propResolution: "2k", sceneResolution: "2k" },
        storyboard: { segmentMode: "auto", segmentSeconds: 15, segmentMinSeconds: 4, segmentMaxSeconds: 15, pacing: "fast", dialogue: "standard", transition: "auto", transitionMs: 300, performance: 5, cameraMotion: 5 },
        reviewMode: "auto",
        mediaMode: "manual",
        concurrency: 4,
        models,
        referenceLimit: 0,
        episodeMode: "chapter",
        chaptersPerEpisode: 1,
        videoContinuity: "parallel",
        videoResolution: "720p",
    };
    const cast: DramaCast[] = [
        { id: "cast-lin", kind: "character", name: "银龙", aliasesJson: '["苍龙"]', description: "穿行于云海与古殿之间的银色巨龙", appearance: "银灰色细密鳞片，弯曲龙角，金色瞳孔，长须随风飘动", imageResourceId: "image-2" },
        { id: "cast-zhou", kind: "scene", name: "风暴云天", aliasesJson: '["雷云"]', description: "龙影浮现的风暴天空", appearance: "浓重的灰绿云层与透云的金色天光", imageResourceId: "image-1" },
        { id: "cast-sea", kind: "scene", name: "雾海", aliasesJson: "[]", description: "银龙穿行的层叠云海", appearance: "低垂云雾与柔和天光，银色龙尾在云间若隐若现", imageResourceId: "image-3" },
        { id: "cast-compass", kind: "scene", name: "古殿", aliasesJson: '["神殿"]', description: "云海深处的古老宫殿", appearance: "重檐飞阁的深色剪影，风暴与龙影笼罩殿顶", imageResourceId: "image-4" },
    ].map((row, index) => ({ projectId, role: row.kind === "character" ? "主角" : "", voiceInstructions: "", importance: 5, imageStatus: "ready", imageVersion: 1, locked: false, position: index, ...row }) as DramaCast);
    const episodes: Record<string, DramaEpisodeDetail> = {};
    for (let ep = 1; ep <= 2; ep++) {
        const id = `ep-${ep}`;
        const titles = ep === 1 ? ["雾中初现", "龙吟回响", "循光而行"] : ["渡过云海", "古殿的秘密", "云天深处"];
        const prompts = [
            "雾海在天光中缓缓翻涌。银龙穿过风暴云天，修长的龙身盘旋而上，鳞片映出冷银色的光。\n镜头从远景缓缓推近龙眼，金色瞳孔睁开，龙须随风飘动。\n一声低沉的龙吟穿透云雾，保持东方奇幻电影质感，动作自然连贯。",
            "银龙从雾海中俯身，目光投向古殿。风暴云天在身后翻涌，殿顶的轮廓被天光勾亮。\n特写龙眼后切至俯视全景，镜头沿视线缓慢下降。\n以风声和龙吟营造古老、庄严的氛围。",
            "银龙沿着古殿上方盘旋，雾海渐渐散开，风暴云天露出一道明亮的光隙。\n镜头由近及远，抬升为开阔全景，殿宇与龙身保持清晰的空间关系。\n龙吟渐远，风声与云层的翻涌声交织。",
        ];
        const shots = titles.flatMap((title, index) =>
            [0, 1].map((n) => ({
                id: `${id}-shot-${index}-${n}`,
                projectId,
                episodeId: id,
                position: index * 2 + n,
                segmentIndex: index,
                segmentTitle: title,
                scene: "雾海",
                sceneCastId: "cast-sea",
                castIdsJson: '["cast-lin"]',
                lookCastIdsJson: "[]",
                propIdsJson: "[]",
                speaker: "",
                dialogue: "",
                action: n === 0 ? "银龙穿过雾海，风暴云天透出微光。" : "银龙俯身望向古殿。",
                shotSize: n === 0 ? "远景" : "中景",
                camera: n === 0 ? "缓慢推进" : "平移",
                transition: "cut" as const,
                durationMs: n === 0 ? 7000 : 8000,
                imagePrompt: "",
                videoPrompt: "",
                sourceQuote: "",
            })),
        );
        const segments = titles.map((title, index) => ({
            id: `${id}-segment-${index}`,
            revision: 1,
            index,
            title,
            shotIds: shots.filter((s) => s.segmentIndex === index).map((s) => s.id),
            durationMs: 15000,
            videoPrompt: prompts[index],
            generated: prompts[index],
            custom: false,
            promptStatus: "ready" as const,
            videoStatus: ep === 2 && index === 2 ? ("draft" as const) : ("ready" as const),
            videoResourceId: ep === 2 && index === 2 ? undefined : "video-1",
            videoSeconds: 15,
            videoModel: models.video,
            referenceMode: "auto" as const,
            audioReferenceMode: "auto" as const,
            request: {
                operation: "reference_to_video" as const,
                seconds: 15,
                maxVideoSeconds: 15,
                aspectRatio: "16:9",
                resolution: "720p",
                generateAudio: true,
                firstFramePending: false,
                references: [{ castId: cast[0].id, label: "参考图1", kind: cast[0].kind, name: cast[0].name, resourceId: cast[0].imageResourceId, sent: true }],
                referenceCapacity: 8,
                modelMaxImages: 8,
                header: "参考图1：银龙",
                audioReferences: [],
                modelMaxAudios: 0,
            },
        }));
        episodes[id] = {
            episode: {
                id,
                projectId,
                number: ep,
                title: ep === 1 ? "雾中初现" : "越过云海",
                synopsis: ep === 1 ? "一声龙吟穿透晨雾，银龙从风暴云天中浮现，云海深处的古殿逐渐显露。" : "银龙越过层叠云海，俯身望向失落古殿，一段沉睡千年的往事即将苏醒。",
                hook: "雾海深处传来龙吟",
                cliffhanger: "新的航线在云端显现",
                chapterIdsJson: `["chapter-${ep}"]`,
                sourceFormat: "script",
                stage: ep === 1 ? "done" : "video",
                error: "",
                shotCount: 6,
                durationMs: 45000,
                approved: true,
                finalResourceId: ep === 1 ? "video-1" : undefined,
                finalStale: false,
                subtitleSrt: "",
                revision: 1,
            },
            shots,
            segments,
            chapters: [{ id: `chapter-${ep}`, title: `第${ep}章 ${titles[0]}`, position: ep - 1, wordCount: 1200 }],
            jobs: [],
        };
    }
    const summary: DramaSummary = {
        project: { id: projectId, name: "雾海龙吟", description: "银龙穿越云海，寻找失落千年的古殿。", stylePresetId: "", status: "active", revision: 1, createdAt: "2026-11-30T08:00:00Z", updatedAt: "2026-11-30T08:00:00Z" },
        production: {
            status: "paused",
            stage: "produce",
            pauseReason: "",
            settings,
            planDone: true,
            planCursor: 2,
            sampleApproved: true,
            assetsReleased: true,
            logline: "循着一声龙吟，穿过云海，寻找遗失的答案。",
            tone: "东方奇幻",
            chapterCount: 2,
            wordCount: 2400,
            reservedChapterCount: 0,
            reservedWordCount: 0,
        },
        episodes: [],
        jobCounts: {},
        inbox: [],
        castCount: 4,
    };
    return { summary, episodes, cast };
}
export type PreviewState = ReturnType<typeof createSeed>;
export function summarize(state: PreviewState) {
    state.summary.episodes = Object.values(state.episodes).map(({ episode, segments }) => ({
        ...episode,
        sourceFormat: episode.sourceFormat || "novel",
        mediaReleased: true,
        awaitingMedia: false,
        stats: {
            segments: segments.length,
            promptReady: segments.filter((s) => s.promptStatus === "ready" || s.custom).length,
            videoReady: segments.filter((s) => s.videoStatus === "ready").length,
            videoGenerated: segments.filter((s) => s.videoResourceId).length,
            failed: segments.filter((s) => s.videoStatus === "failed").length,
        },
    }));
    return state.summary;
}
