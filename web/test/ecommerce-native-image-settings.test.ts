import { expect, test } from "bun:test";
import { commerceImageOptions, commerceImageParameters, commerceImageRequestConfig, commerceImageSelectionValid, normalizeCommerceImageSettings } from "@/pages/ecommerce/image-settings";
import { studioMediaPriceRequest } from "@/services/studio-media-price";
import { defaultConfig } from "@/stores/use-config-store";
import { systemChannelModelChannels } from "@/lib/user-session";
import type { PublicChannelModel } from "@/services/api/logical-models";
import { commerceNativeImageFixture } from "./helpers/ecommerce-native-image-fixture";

const { profile, variants } = commerceNativeImageFixture();
const image = profile.image!;
const row = {
    id: "gpt-fixture",
    modelKey: "gpt-fixture",
    displayName: "GPT fixture",
    capability: "image",
    available: true,
    capabilityConfig: profile,
    platform: { name: "gpt-fixture", model_type: "image", price: { status: "available", version: "price-1" }, media_generation_profile: { default_variant: "generate", variants } },
} as PublicChannelModel;
const config = { ...defaultConfig, channels: systemChannelModelChannels([{ id: "oceanway-platform", name: "OceanWay", displayName: "OceanWay", models: [row] }]) };
const model = "oceanway-platform::gpt-fixture";

test("published pixel default remains usable when no resolution default exists", () => {
    expect(normalizeCommerceImageSettings(image, { ratio: "1280x720", resolution: "" })).toEqual({ ratio: "1280x720", resolution: "auto" });
    expect(commerceImageOptions(image).resolutions).toEqual(["auto", "1.5K", "2K", "4K"]);
    expect(commerceImageSelectionValid(image, "1280x720", "auto")).toBe(true);
    expect(commerceImageParameters(image, "1280x720", "auto").size).toBe("1280x720");
});

test("each K selection uses the published exact pixels for the selected aspect", () => {
    for (const [resolution, size] of [
        ["1.5K", "1536x864"],
        ["2K", "2560x1440"],
        ["4K", "3840x2160"],
    ]) {
        const params = commerceImageParameters(image, "1280x720", resolution);
        expect(params.size).toBe(size);
        const requestConfig = commerceImageRequestConfig({ ...config, nativeVariantId: "unrelated-canvas", nativeParameters: '{"/size":"wrong","/n":10}' }, model, params);
        const request = studioMediaPriceRequest(requestConfig, "image", "product", [{ kind: "image", storageKey: "resource:owned-product" }], "4");
        expect(request?.platform?.variantId).toBe("edit");
        expect(request?.platform?.expectedPriceVersion).toBe("price-1");
        expect(request?.input?.config).toMatchObject({ nativeParameters: { "/size": size, "/quality": "auto", "/n": 1 } });
    }
});

test("unsupported size combinations fail instead of quoting the model default", () => {
    expect(() => commerceImageParameters(image, "1024x1024", "4K")).toThrow("尺寸预设");
    expect(() => commerceImageParameters(image, "1280x720", "8K")).toThrow("分辨率");
    expect(() => commerceImageParameters(image, "invented", "auto")).toThrow("画幅");
});

test("published tier casing and models with no resolution control recover consistently", () => {
    expect(normalizeCommerceImageSettings(image, { ratio: "2560x1440", resolution: "2k" })).toEqual({ ratio: "2560x1440", resolution: "2K" });
    const noResolution = { ...image, resolution: { supported: false, values: [], default: "" } };
    expect(normalizeCommerceImageSettings(noResolution, { ratio: "1280x720", resolution: "1k" }).resolution).toBe("auto");
});
