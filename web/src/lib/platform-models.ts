import { publishedPriceRanges, type PublishedPriceItem } from "@oceanway/model-picker/price-ranges";

export type PlatformPrice = {
    status: string;
    version: string;
    rate_unit?: string;
    rates: Record<string, string>;
    display_items?: PublishedPriceItem[];
    [key: string]: unknown;
};

export type PlatformModel = {
    is_default?: boolean;
    state?: "summary" | "detail";
    price_version?: string;
    text_capability_revision?: string;
    text_capability_complete?: boolean;
    invocation_status?: string;
    image_input_policy?: PlatformAgentImagePolicy;
    capability_revision?: string;
    connection_revision?: number;
    variants_complete?: boolean;
    variants?: PlatformModelVariantSummary[];
    model_name: string;
    model_type: string;
    model_series?: string;
    logical_model?: string;
    series_info?: PlatformSeriesInfo;
    display_icon?: string;
    display_vendor?: string;
    presentation?: PlatformModelPresentation;
    content?: {
        text_capability?: { context_window_tokens: number; max_output_tokens: number; max_images: number; max_image_bytes: number };
        model_series?: string;
        logical_model?: string;
        display_name?: string;
        source_label?: string;
        vendor_icon?: string;
        tags?: string[];
    };
    price: PlatformPrice;
    media_generation_profile?: Record<string, unknown>;
    [key: string]: unknown;
};

export type PlatformAgentImagePolicy = {
    max_images_per_inspection: number;
    max_image_observations_per_run: number;
    max_source_image_bytes: number;
    max_encoded_images_bytes: number;
    max_request_bytes: number;
};

/** Only a current authorized detail may enable vision; these are separate stages, not a total image count. */
export function platformAgentImagePolicy(model: PlatformModel): PlatformAgentImagePolicy | undefined {
    const policy = model.image_input_policy;
    if (!platformModelControlsReady(model) || model.model_type !== "text" || model.invocation_status !== "published_text" || !model.text_capability_revision || !policy) return undefined;
    const ceilings: PlatformAgentImagePolicy = {
        max_images_per_inspection: 16,
        max_image_observations_per_run: 16,
        max_source_image_bytes: 32 * 1024 * 1024,
        max_encoded_images_bytes: 32 * 1024 * 1024,
        max_request_bytes: 32 * 1024 * 1024,
    };
    for (const key of Object.keys(ceilings) as (keyof PlatformAgentImagePolicy)[]) {
        if (!Number.isSafeInteger(policy[key]) || policy[key] <= 0 || policy[key] > ceilings[key]) return undefined;
    }
    const legacy = model.content?.text_capability;
    if (legacy) {
        if (!Number.isSafeInteger(legacy.max_images) || legacy.max_images <= 0 || !Number.isSafeInteger(legacy.max_image_bytes) || legacy.max_image_bytes <= 0) return undefined;
        return { ...policy, max_images_per_inspection: Math.min(policy.max_images_per_inspection, legacy.max_images) };
    }
    return { ...policy };
}

export function platformModelControlsReady(model?: PlatformModel): boolean {
    return model?.state === "detail" || Boolean(model?.state === "summary" && model.model_type === "text" && model.invocation_status === "published_text" && model.text_capability_complete === true && model.text_capability_revision);
}

export type PlatformModelVariantSummary = {
    id: string;
    references_complete: boolean;
    references: { role: string; mime_types: string[]; min_items?: number; max_items?: number }[];
};

export function platformModelVersion(model: PlatformModel) {
    const identity = [model.model_name, model.model_type, model.price_version || model.price.version];
    // Text limits have their own revision; changing them must invalidate cached details even at the same price.
    return JSON.stringify(model.model_type === "text" ? [...identity, model.text_capability_revision] : [...identity, model.capability_revision, model.connection_revision]);
}

export type PlatformSeriesInfo = { name: string; icon?: string; description?: string; display_order?: number };
export type PlatformModelHealthBucket = { timestamp: number; sample_count: number; success_count: number; success_rate: number | null };
export type PlatformModelHealth = {
    scope: "platform";
    basis: "generation_outcome";
    state: "ready" | "no_data" | "disabled" | "unavailable";
    window_start: number;
    window_end: number;
    sampled_at: number;
    sample_count: number;
    success_count: number;
    success_rate: number | null;
    buckets: PlatformModelHealthBucket[];
};
export type PlatformPriceRange = {
    rate_unit: string;
    dimension: string;
    min: string;
    max: string;
    conditions: { model_name: string; price_version: string; specification: Record<string, unknown>; amount: string }[];
};
export type PlatformModelFeature = {
    id: string;
    kind: "reference" | "parameter" | "output";
    label: string;
    protocol: string;
    variant_id: string;
    operation: string;
    modes: string[];
    field: string;
    role?: string;
    mime_types?: string[];
    min_items?: number;
    max_items?: number;
    values?: unknown[];
    minimum?: number;
    maximum?: number;
    unit?: string;
};
export type PlatformModelPresentation = {
    version: "model-presentation.v1";
    summary: string;
    description: string;
    tags: string[];
    features: PlatformModelFeature[];
    availability: { state: "available" | "unavailable"; reason?: string };
    price_summary: PlatformPriceRange[];
    health: PlatformModelHealth;
};
export type PlatformModelGroup = {
    key: string;
    model_series: string;
    model_type: string;
    logical_model: string;
    display_name: string;
    series_info?: PlatformSeriesInfo;
    model_names: string[];
    available_count: number;
    health: PlatformModelHealth;
    price_summary: PlatformPriceRange[];
};

const priceUnits: Record<string, string> = { million_tokens: "百万 Token", call: "次", second: "秒", count: "个", token: "Token", credit: "单位" };
const priceDimensions: Record<string, string> = { input: "输入", output: "输出", cached: "缓存", cache_read: "缓存读取", cache_write: "缓存写入", cache_write_5m: "缓存写入 5 分钟", cache_write_1h: "缓存写入 1 小时" };

function priceDenominator(range: Pick<PlatformPriceRange, "rate_unit" | "dimension">) {
    if (range.rate_unit === "count" && ["image_count", "images"].includes(range.dimension)) return "张";
    if (range.rate_unit === "count" && ["request", "requests", "call", "calls"].includes(range.dimension)) return "次";
    if (range.rate_unit === "count" && ["video", "videos"].includes(range.dimension)) return "条视频";
    if (range.rate_unit === "million_tokens" && range.dimension === "completion_tokens") return "百万输出 Token";
    return priceUnits[range.rate_unit];
}

function priceDimensionLabel(dimension: string) {
    return priceDimensions[dimension] || "";
}

export function platformPriceRangesLabel(ranges: PlatformPriceRange[]) {
    return ranges
        .map((range) => {
            const amount = range.min === range.max ? range.min : `${range.min}–${range.max}`;
            const dimension = priceDimensionLabel(range.dimension);
            const unit = priceDenominator(range);
            return unit ? `${dimension ? `${dimension} ` : ""}✦ ${amount}/${unit}` : "按实际规格报价";
        })
        .join(" · ");
}

// Screen readers need a spoken currency name for published single amounts and ranges.
export function spokenPlatformPrice(label: string) {
    return label.replace(/✦ (-?\d+(?:\.\d+)?(?:–-?\d+(?:\.\d+)?)?)/g, "$1 OceanWay 积分");
}

export function platformModelPriceLabel(model: PlatformModel) {
    if (model.price.status === "unavailable") return "价格暂不可用";
    const ranges = platformModelPriceRanges(model);
    if (ranges.length) return platformPriceRangesLabel(ranges);
    return platformPriceLabel(model.price);
}

function platformModelPriceRanges(model: PlatformModel): PlatformPriceRange[] {
    return model.presentation?.price_summary?.length ? model.presentation.price_summary : publishedPriceRanges(model.price.display_items, { model_name: model.model_name, price_version: model.price.version });
}

export function platformModelPriceDetails(model: PlatformModel) {
    if (model.model_type !== "video" || model.price.status === "unavailable") return platformModelPriceLabel(model);
    const rows = platformModelPriceRanges(model).flatMap((range) => {
        if (!range.conditions.some((condition) => Object.keys(condition.specification ?? {}).length)) return [platformPriceRangesLabel([range])];
        return range.conditions.map((condition) => priceConditionLabel(range, condition));
    });
    return rows.join(" · ") || platformModelPriceLabel(model);
}

export function platformModelCompactPriceLabel(model: PlatformModel) {
    if (model.model_type !== "text" || model.price.status === "unavailable") return platformModelPriceLabel(model);
    const input = model.presentation?.price_summary.filter((range) => range.dimension === "input") || [];
    return platformPriceRangesLabel(input) || "输入价未提供";
}

function priceConditionLabel(range: PlatformPriceRange, condition: PlatformPriceRange["conditions"][number]) {
    const labels = Object.entries(condition.specification ?? {}).map(([key, value]) => {
        if (["resolution", "quality", "size"].includes(key)) return String(value);
        if (key === "video_input" && value === "none") return "无参考视频";
        if (key === "video_input" && value === "video") return "有参考视频";
        if (key === "audio" && typeof value === "boolean") return value ? "含音频" : "无音频";
        if (["duration", "seconds", "second"].includes(key) && typeof value === "number") return `${value} 秒`;
        return "按实际规格报价";
    });
    return [...labels, platformPriceRangesLabel([{ ...range, min: condition.amount, max: condition.amount }])].join(" ");
}

export function platformPriceConditions(ranges: PlatformPriceRange[]) {
    const models = new Set(ranges.flatMap((range) => range.conditions.map((condition) => condition.model_name)));
    return ranges
        .flatMap((range) =>
            range.conditions.map((condition) => {
                const label = priceConditionLabel(range, condition);
                return models.size > 1 ? `${condition.model_name} · ${label}` : label;
            }),
        )
        .join("\n");
}

// Keep each protocol/variant scope visible; mutually exclusive limits are never added.
export function platformFeatureSummaries(features: PlatformModelFeature[]) {
    const scopes = new Map<string, { key: string; scope: string; labels: string[] }>();
    for (const feature of features) {
        const key = JSON.stringify([feature.protocol, feature.variant_id, feature.operation, feature.modes]);
        let group = scopes.get(key);
        if (!group) {
            group = { key, scope: [feature.protocol, feature.operation || feature.variant_id, ...(feature.modes || [])].filter(Boolean).join(" · "), labels: [] };
            scopes.set(key, group);
        }
        let value = feature.values?.map((item) => (typeof item === "string" ? item : JSON.stringify(item))).join(" / ");
        if (feature.kind === "reference" && feature.max_items !== undefined) value = `≤${feature.max_items}`;
        else if (!value && feature.minimum !== undefined && feature.maximum !== undefined) value = `${feature.minimum}–${feature.maximum}`;
        else if (!value && feature.maximum !== undefined) value = `≤${feature.maximum}`;
        const label = [feature.label || feature.role || feature.field, value, feature.unit].filter(Boolean).join(" ");
        if (!group.labels.includes(label)) group.labels.push(label);
    }
    return [...scopes.values()];
}

export function platformHealthLabel(health?: PlatformModelHealth) {
    if (!health || health.state === "unavailable") return "统计暂不可用";
    if (health.state === "disabled") return "统计未开启";
    if (health.state === "no_data" || health.success_rate === null) return "暂无样本";
    return `${health.success_rate}%`;
}

export function platformHealthTone(rate: number | null) {
    if (rate === null || !Number.isFinite(rate)) return "empty";
    if (rate >= 100) return "success";
    if (rate >= 90) return "good";
    if (rate >= 70) return "warning";
    return "failed";
}

// Prices are already final Platform points. Keep their decimal representation;
// do not multiply again or treat missing prices as a free model.
export function platformPriceLabel(price: PlatformPrice) {
    if (price.status === "unavailable") return "价格暂不可用";
    const unit = priceUnits[price.rate_unit || ""];
    if (price.status === "usage_dependent" || price.usage_schema_required === true || !unit) return "按实际规格报价";
    const rates = Object.entries(price.rates || {})
        .filter(([, value]) => typeof value === "string" && /^\d+(?:\.\d+)?$/.test(value))
        .map(([name, value]) => `${priceDimensionLabel(name)} ✦ ${value}/${priceDenominator({ rate_unit: price.rate_unit!, dimension: name })}`.trim());
    return rates.join(" · ") || "按实际规格报价";
}
