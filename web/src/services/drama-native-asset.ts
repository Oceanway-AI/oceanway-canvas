import type { DramaCast } from "./api/drama";
import type { ProjectCharacterDetail } from "./api/projects";
import { clearDramaCastVoice, setDramaCastImage, setDramaCastVoice, updateDramaCast, updateDramaCastLook } from "./drama-asset-edit";

export type FilmAssetDetail = ProjectCharacterDetail & { filmCast: DramaCast };
export function dramaNativeAssetDetail(cast: DramaCast): FilmAssetDetail {
    if (!cast.assetId || !cast.assetVersionId) throw new Error("资产身份尚未升级，请检查当前服务版本");
    return {
        filmCast: cast,
        asset: {
            id: cast.assetId,
            title: cast.lookName || cast.name,
            mediaType: "entity",
            category: cast.kind === "scene" ? "environment" : cast.kind,
            status: "confirmed",
            primaryVersionId: cast.assetVersionId,
            versionCount: 0,
            usages: [cast.projectId],
            position: cast.position,
            updatedAt: "",
        },
        character: {
            versionId: cast.assetVersionId,
            version: 0,
            definition: {
                ...cast.assetDefinition,
                name: cast.lookName || cast.name,
                description: cast.description,
                appearance: cast.appearance,
                multiViewPrompt: cast.imagePrompt || "",
                voiceTimbre: cast.voiceInstructions,
                aliases: JSON.parse(cast.aliasesJson || "[]"),
            },
            representations: cast.imageResourceId ? [{ id: cast.assetVersionId, role: "primary", resourceId: cast.imageResourceId, mediaType: "image" }] : [],
            visualStatus: cast.imageResourceId ? "ready" : "missing",
            voiceStatus: cast.voiceProfileId ? "ready" : "missing",
            ...(cast.voiceProfileId
                ? {
                      voice: {
                          profile: { id: cast.voiceProfileId, name: cast.name, provider: "", voiceKey: "", language: "", timbre: cast.voiceInstructions, sampleResourceId: cast.voiceSampleResourceId, compatibleModels: [], status: "active" },
                          instructions: cast.voiceInstructions,
                      },
                  }
                : {}),
        },
    };
}
function film(detail: ProjectCharacterDetail) {
    if (!("filmCast" in detail)) throw new Error("缺少资产读取版本，请重新打开");
    return (detail as FilmAssetDetail).filmCast;
}
export async function saveDramaNativeAsset(input: { name: string; definition: Record<string, unknown> }, detail: ProjectCharacterDetail) {
    const cast = film(detail),
        value = input.definition;
    const assetDefinition = Object.fromEntries(
        ["role", "physique", "clothing", "personality", "props", "consistencyPrompt", "voiceLanguage", "voiceAge"]
            .filter((key) => !cast.parentId || !["role", "voiceLanguage", "voiceAge"].includes(key))
            .map((key) => [key, typeof value[key] === "string" ? value[key] : ""]),
    );
    const appearance = String(value.appearance || ""),
        imagePrompt = String(value.multiViewPrompt || "");
    const next = cast.parentId
        ? (await updateDramaCastLook(cast.projectId, cast.id, { lookName: input.name, appearance, imagePrompt, assetDefinition, expectedRevision: cast.revision })).look
        : (
              await updateDramaCast(cast.projectId, cast.id, {
                  name: input.name,
                  appearance,
                  imagePrompt,
                  description: String(value.description || ""),
                  aliases: Array.isArray(value.aliases) ? value.aliases.filter((item): item is string => typeof item === "string") : [],
                  voiceInstructions: String(value.voiceTimbre || ""),
                  assetDefinition,
                  expectedRevision: cast.revision,
              })
          ).cast;
    return dramaNativeAssetDetail(next);
}
export async function setDramaNativeAssetImage(resourceId: string, detail: ProjectCharacterDetail) {
    const cast = film(detail);
    return dramaNativeAssetDetail((await setDramaCastImage(cast.projectId, cast.id, resourceId, true, undefined, { expectedRevision: cast.revision })).cast);
}
export async function setDramaNativeAssetVoice(resourceId: string, title: string, detail: ProjectCharacterDetail) {
    const cast = film(detail);
    return dramaNativeAssetDetail((await setDramaCastVoice(cast.projectId, cast.id, { sampleResourceId: resourceId, voiceName: title, restyleSegments: true, expectedRevision: cast.revision })).cast);
}
export async function clearDramaNativeAssetVoice(detail: ProjectCharacterDetail) {
    const cast = film(detail);
    return dramaNativeAssetDetail((await clearDramaCastVoice(cast.projectId, cast.id, true, { expectedRevision: cast.revision })).cast);
}
