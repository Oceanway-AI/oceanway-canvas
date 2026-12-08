import type { CanvasModelParameters } from "@/types/canvas";

// Canvas operations separate object paths with dots. Model IDs are data, so a
// persisted map key must encode dots as well as URI punctuation.
export function canvasModelDraftKey(model: string): string {
    return "model:" + encodeURIComponent(model).replaceAll(".", "%2E");
}

export function canvasModelDraft(drafts: Record<string, CanvasModelParameters> | undefined, model: string): CanvasModelParameters | undefined {
    if (!drafts) return undefined;
    const direct = drafts[canvasModelDraftKey(model)] ?? drafts[model];
    if (direct) return direct;
    // Previously synchronized IDs such as wan-3.0 were split by the original
    // dotted-path protocol. Read that saved draft without rewriting other data.
    let current: unknown = drafts;
    for (const segment of model.split(".")) {
        if (!current || typeof current !== "object" || Array.isArray(current) || !Object.hasOwn(current, segment)) return undefined;
        current = (current as Record<string, unknown>)[segment];
    }
    return current && typeof current === "object" && !Array.isArray(current) ? (current as CanvasModelParameters) : undefined;
}
