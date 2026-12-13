import { normalizeImageValue, type ImageCapabilityConfig } from "@/lib/model-capabilities";
import { applyNativeImagePreset } from "@/lib/platform-native-image-size";
import { nativeMediaProfile } from "@/lib/platform-native-media";
import type { AiConfig } from "@/stores/use-config-store";
import { imageSizeLabel } from "./catalog";

const nativeImageControls = (profile: ImageCapabilityConfig) => profile.parameters?.some((field) => field.name.startsWith("/"));

export function commerceImageOptions(profile?: ImageCapabilityConfig) {
    const ratios = [...new Set([...(profile?.size.values || []), profile?.size.default].filter((value): value is string => Boolean(value)))];
    const defaultRatio = profile?.size.default || ratios[0] || "";
    const tiers = profile?.resolution.values || [];
    const defaultResolution = profile?.resolution.supported
        ? tiers.find((value) => value === profile.resolution.default) || profile.size.presets?.find((preset) => preset.size === defaultRatio)?.tier || (nativeImageControls(profile) ? "auto" : tiers[0] || "")
        : profile?.quality.default || "auto";
    const resolutions = [...new Set(profile?.resolution.supported ? [defaultResolution, ...tiers].filter(Boolean) : [defaultResolution])];
    return { ratios, resolutions, defaultRatio, defaultResolution };
}

export function normalizeCommerceImageSettings(profile: ImageCapabilityConfig, current: { ratio: string; resolution: string }) {
    const options = commerceImageOptions(profile);
    return {
        ratio: options.ratios.includes(current.ratio) ? current.ratio : options.defaultRatio,
        resolution: options.resolutions.find((value) => value.toLowerCase() === current.resolution.toLowerCase()) || options.defaultResolution,
    };
}

export function commerceImageSelectionValid(profile: ImageCapabilityConfig, ratio: string, resolution: string) {
    const options = commerceImageOptions(profile);
    return options.ratios.includes(ratio) && options.resolutions.includes(resolution);
}

export type CommerceImageParameters = { size: string; quality?: string; imageResolution?: string; count: 1 };

export function commerceImageParameters(profile: ImageCapabilityConfig, ratio: string, resolution: string): CommerceImageParameters {
    // Platform fields are native JSON pointers, not the legacy host parameter names.
    if (nativeImageControls(profile)) {
        if (!commerceImageSelectionValid(profile, ratio, resolution)) throw new Error("当前模型不支持所选画幅或分辨率");
        const preset = resolution !== "auto" ? profile.size.presets?.find((item) => item.tier === resolution && imageSizeLabel(item.size) === imageSizeLabel(ratio)) : undefined;
        if (resolution !== "auto" && profile.size.presets?.length && !preset) throw new Error("当前比例与清晰度组合没有已发布的尺寸预设");
        return { size: preset?.size || ratio, quality: profile.quality.default || undefined, ...(resolution !== "auto" && profile.resolution.supported ? { imageResolution: resolution } : {}), count: 1 };
    }
    const normalized = normalizeImageValue(profile, { size: ratio, imageResolution: resolution, quality: profile.quality.default, count: "1" });
    return { size: String(normalized.size || ratio), quality: normalized.quality, imageResolution: normalized.imageResolution, count: 1 };
}

/** Use the same native body for the displayed quote and the eventual submission. */
export function commerceImageRequestConfig(config: AiConfig, model: string, params: CommerceImageParameters): AiConfig {
    const next = { ...config, model, size: params.size, imageResolution: params.imageResolution ?? "", quality: params.quality ?? "" };
    const profile = nativeMediaProfile(config, model);
    if (!profile) return next;
    const variant = profile.variants.find((item) => item.id === profile.defaultId);
    if (!variant) throw new Error("图片模型默认规格不可用，请刷新模型目录");
    const fields = variant.specifications_schema.properties;
    const preset = variant.native_request_variant.size_presets?.find((item) => {
        const size = item.values.size;
        return (!params.imageResolution || item.resolution === params.imageResolution) && (size === params.size || item.aspect_ratio === params.size);
    });
    const values: Record<string, unknown> = preset ? applyNativeImagePreset(variant, {}, preset.id) : {};
    const setPublished = (pointers: string[], value: unknown) => {
        const pointer = pointers.find((key) => Object.hasOwn(fields, key));
        if (pointer && value !== undefined && value !== "") values[pointer] = value;
    };
    if (!preset) {
        setPublished(["/size", "/aspect_ratio", "/metadata/aspect_ratio", "/ratio", "/generationConfig/imageConfig/aspectRatio"], params.size);
        setPublished(["/resolution", "/metadata/resolution", "/generationConfig/imageConfig/imageSize", "/image_size"], params.imageResolution);
    }
    setPublished(["/quality"], params.quality);
    setPublished(["/n"], 1);
    // The ecommerce composer owns these fields; canvas variant/parameter state must not leak in.
    return { ...next, nativeVariantId: "", nativeImageChoiceId: "", nativeParameters: JSON.stringify(values) };
}
