import type { NativeMediaVariant } from "@/lib/platform-native-media";
import type { RecreationMedia } from "@/services/api/viral-recreations";

export function recreationParameterEdits(previous: Record<string, unknown>, displayed: Record<string, unknown>, next: Record<string, unknown>) {
    return Object.fromEntries(Object.entries(next).filter(([key, value]) => Object.hasOwn(previous, key) || JSON.stringify(value) !== JSON.stringify(displayed[key])));
}

// Keep in sync with recreation.ReferenceParameters: both page and canvas use
// reference framing before ordinary model defaults, preserving explicit edits.
export function recreationReferenceParameters(explicit: Record<string, unknown>, variant: NativeMediaVariant | undefined, video?: Pick<RecreationMedia, "width" | "height" | "durationMs">) {
    const values = { ...explicit };
    if (!video || !variant) return values;
    for (const [pointer, field] of Object.entries(variant.specifications_schema.properties)) {
        if (Object.hasOwn(values, pointer)) continue;
        const name = pointer.split("/").at(-1)?.replaceAll("_", "").toLowerCase();
        if (["ratio", "aspectratio"].includes(name ?? "") && video.width > 0 && video.height > 0) {
            const automatic = field.enum?.find((value) => value === "auto" || value === "adaptive");
            const ratios = (field.enum ?? []).flatMap((value) => {
                if (typeof value !== "string") return [];
                const [w, h] = value.split(":").map(Number);
                return w > 0 && h > 0 ? [{ value, distance: Math.abs(Math.log(w / h / (video.width / video.height))) }] : [];
            });
            const selected = automatic ?? ratios.sort((a, b) => a.distance - b.distance)[0]?.value;
            if (selected !== undefined) values[pointer] = selected;
        }
        if (["duration", "seconds"].includes(name ?? "") && video.durationMs && video.durationMs > 0) {
            let seconds = video.durationMs / 1000;
            if (field.type === "integer" || (Array.isArray(field.type) && field.type.includes("integer"))) seconds = Math.round(seconds);
            seconds = Math.max(typeof field.minimum === "number" ? field.minimum : 0, Math.min(typeof field.maximum === "number" ? field.maximum : Infinity, seconds));
            const choices = field.enum?.filter((n): n is number => typeof n === "number" && n > 0);
            const selected = choices?.length ? [...choices].sort((a, b) => Math.abs(a - seconds) - Math.abs(b - seconds))[0] : !field.enum?.length ? seconds : undefined;
            if (selected !== undefined) values[pointer] = selected;
        }
    }
    return values;
}
