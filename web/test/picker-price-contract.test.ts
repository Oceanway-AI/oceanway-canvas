import { expect, test } from "bun:test";
import { platformModelPriceLabel, platformModelPriceDetails, type PlatformModel } from "@/lib/platform-models";

const wan = (amount: string): PlatformModel => ({
    model_name: "wan-3.0",
    model_type: "video",
    price: { status: "usage_dependent", version: "wan-price-v1", rates: {}, usage_schema_required: true, display_items: [{ basis: "unit", dimension: "seconds", rate_unit: "second", amount, specification: {} }] },
});

test.each(["150", "100", "120"])("snapshot price display preserves the Wan per-second tariff %s", (amount) => {
    expect(platformModelPriceLabel(wan(amount))).toBe(`✦ ${amount}/秒`);
    expect(platformModelPriceDetails(wan(amount))).toBe(`✦ ${amount}/秒`);
});

test("conditional published prices retain their specification and exact decimal range", () => {
    const model = wan("0.00000000000000000001");
    model.price.display_items![0].specification = { resolution: "720p" };
    model.price.display_items!.push({ basis: "unit", dimension: "seconds", rate_unit: "second", amount: "0.00000000000000000002", specification: { resolution: "1080p" } });
    expect(platformModelPriceLabel(model)).toBe("✦ 0.00000000000000000001–0.00000000000000000002/秒");
    expect(platformModelPriceDetails(model)).toBe("720p ✦ 0.00000000000000000001/秒 · 1080p ✦ 0.00000000000000000002/秒");
});

test("example totals and unavailable prices do not become unit tariffs", () => {
    const model = wan("150");
    model.price.display_items![0].basis = "example";
    expect(platformModelPriceLabel(model)).toBe("按实际规格报价");
    model.price.status = "unavailable";
    expect(platformModelPriceLabel(model)).toBe("价格暂不可用");
});
