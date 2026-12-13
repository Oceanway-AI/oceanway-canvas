import { expect, test } from "bun:test";
import { buildDramaPromptReferences } from "../src/lib/drama/asset-references";
import type { DramaCast, DramaSegmentReference } from "../src/services/api/drama";

const refs: DramaSegmentReference[] = [
    { castId: "leon", label: "参考图1", kind: "character", name: "Leon Hale", sent: false },
    { castId: "clara", label: "参考图2", kind: "character", name: "Clara", resourceId: "clara-image", sent: true },
    { castId: "chair", label: "参考图3", kind: "prop", name: "手动轮椅", sent: false },
    { castId: "station", label: "参考图4", kind: "scene", name: "旧车站", sent: false },
];
const casts = new Map([
    ["leon", { id: "leon", name: "Leon Hale", kind: "character" } as DramaCast],
    ["clara", { id: "clara", name: "Clara", kind: "character" } as DramaCast],
    ["other", { id: "other", name: "别集人物", kind: "character" } as DramaCast],
]);

test("attachment-only references retain current identities and readable names even when images do not exist", () => {
    const input = structuredClone(refs);
    const result = buildDramaPromptReferences(refs, casts, { attachmentsOnly: true });
    expect(result.map((ref) => [ref.id, ref.label, ref.mentionToken, ref.displayLabel])).toEqual(refs.map((ref) => [`drama-ref:${ref.castId}`, ref.name, ref.name, ref.name]));
    expect(result[0]?.storageKey).toBeUndefined();
    expect(result[1]?.storageKey).toBe("resource:clara-image");
    expect(result.some((ref) => ref.id.includes("other"))).toBe(false);
    expect(result.some((ref) => /参考图\d/.test(ref.mentionToken || ""))).toBe(false);
    expect(refs).toEqual(input);
});
test("numbered protocols preserve their original serialized labels", () => {
    const result = buildDramaPromptReferences(refs, casts);
    expect(result.map((ref) => ref.mentionToken)).toEqual(["参考图1", "参考图2", "参考图3", "参考图4"]);
    expect(result[0]?.displayLabel).toBe("参考图1 · Leon Hale");
});
test("attachment names never acquire invented identities or reference-number commands", () => {
    const bad: DramaSegmentReference[] = [
        { ...refs[0]!, castId: "", name: "Clara" },
        { ...refs[0]!, castId: "empty", name: "" },
        { ...refs[0]!, castId: "number", name: "参考图2" },
        { ...refs[0]!, castId: "multiline", name: "Leon\nHale" },
    ];
    expect(buildDramaPromptReferences(bad, new Map(), { attachmentsOnly: true })).toEqual([]);
});
test("same-name attachments keep separate known identities without borrowing an outside asset", () => {
    const same = [
        { ...refs[0]!, castId: "one", name: "Clara" },
        { ...refs[0]!, castId: "two", name: "Clara" },
    ];
    const result = buildDramaPromptReferences(same, casts, { attachmentsOnly: true });
    expect(result.map((ref) => ref.id)).toEqual(["drama-ref:one", "drama-ref:two"]);
    expect(result.map((ref) => ref.mentionToken)).toEqual(["Clara", "Clara"]);
    expect(result.every((ref) => !ref.storageKey)).toBe(true);
});
