import { defaultModelCapabilityConfig } from "@/lib/model-capabilities";
import type { NativeMediaVariant } from "@/lib/platform-native-media";

export function commerceNativeImageFixture() {
    const profile = defaultModelCapabilityConfig();
    const image = profile.image!;
    // Same contract shape as the live GPT catalog: a custom default outside the K presets.
    image.size = {
        parameter: "size",
        default: "1280x720",
        allowCustom: true,
        values: ["1024x1024", "1536x864", "2560x1440", "3840x2160"],
        presets: [
            { tier: "1.5K", ratio: "1:1", size: "1024x1024" },
            { tier: "1.5K", ratio: "16:9", size: "1536x864" },
            { tier: "2K", ratio: "16:9", size: "2560x1440" },
            { tier: "4K", ratio: "16:9", size: "3840x2160" },
        ],
    };
    image.resolution = { supported: true, values: ["1.5K", "2K", "4K"], default: "" };
    image.parameters = [
        { name: "/size", label: "/size", type: "string", default: "1280x720" },
        { name: "/quality", label: "/quality", type: "string", default: "auto" },
        { name: "/n", label: "/n", type: "integer", default: 1 },
    ];
    image.references.maxImages = 16;
    profile.text!.references.maxImages = 24;
    const variant: NativeMediaVariant = {
        id: "generate",
        gateway_protocol: "openai.image.generate",
        media_generation_v1: true,
        defaults: { "/size": "1280x720", "/quality": "auto", "/n": 1 },
        specifications_schema: { properties: { "/size": { type: "string" }, "/quality": { type: "string" }, "/n": { type: "integer", enum: [1] } } },
        native_request_variant: {
            protocol: "openai.image.generate",
            path: "/v1/images/generations",
            modes: ["async"],
            request_schema: {},
            native_reference_inputs: [],
            size_presets: image.size.presets!.map((preset) => ({ id: preset.size, resolution: preset.tier, aspect_ratio: preset.ratio, values: { size: preset.size } })),
        },
    };
    const edit: NativeMediaVariant = {
        ...variant,
        id: "edit",
        gateway_protocol: "openai.image.edit",
        native_request_variant: {
            ...variant.native_request_variant,
            protocol: "openai.image.edit",
            path: "/v1/images/edits",
            native_reference_inputs: [{ id: "image", pointer: "/image", transport: "image-reference-array", role: "reference_image", min_items: 1, max_items: 16 }],
        },
    };
    return { profile, variants: [variant, edit] };
}
