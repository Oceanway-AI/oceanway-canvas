import { describe, test } from "node:test";
import assert from "node:assert/strict";
import type { DramaCast, DramaSegment, DramaShot } from "@/services/api/drama";
import { findDramaAssetMatches, buildDramaAssetCompletion } from "./asset-match";

const actor = (id: string, name: string, aliases: string[] = [], parentId?: string) => ({ id, name, kind: "character", aliasesJson: JSON.stringify(aliases), parentId }) as DramaCast;
const segment = (videoPrompt: string, ids: string[] = []) =>
    ({ videoPrompt, request: { references: ids.map((id, index) => ({ castId: id, name: id, label: `参考图${index + 1}`, kind: "character", resourceId: `image-${id}`, sent: true })) } }) as DramaSegment;
describe("asset reference completion", () => {
    test("does not tag names spoken in dialogue", () => {
        const casts = [actor("a", "林知夏"), actor("b", "周砚")];
        const input = segment("林知夏说：“周砚，你在哪里？”");
        assert.deepEqual(
            findDramaAssetMatches(input, [], casts).map((m) => m.name),
            ["林知夏"],
        );
        assert.equal(buildDramaAssetCompletion(input, [casts[0]], casts).videoPromptOverride, "林知夏（参考图1）说：“周砚，你在哪里？”");
    });
    test("matches action and aliases, excluding offscreen and dialogue-only mentions", () => {
        const casts = [actor("a", "林知夏", ["知夏"]), actor("b", "周砚"), actor("c", "林晚")];
        const shot = { action: "知夏抬头。", scene: "", speaker: "", imagePrompt: "", dialogue: "周砚说过这里有龙。" } as DramaShot;
        assert.deepEqual(
            findDramaAssetMatches(segment("旁白提到周砚。林晚不入画。"), [shot], casts).map((m) => m.name),
            ["知夏"],
        );
    });
    test("long names do not select shorter names; duplicate names need selection", () => {
        const casts = [actor("a", "林晚宁"), actor("b", "林晚"), actor("c", "林晚宁")];
        const matches = findDramaAssetMatches(segment("林晚宁向前走"), [], casts);
        assert.equal(matches.length, 1);
        assert.equal(matches[0].ambiguous, true);
        assert.equal(matches[0].candidates.length, 2);
    });
    test("keeps an existing look instead of adding the base actor", () => {
        const casts = [actor("a", "林知夏"), actor("look", "林知夏旅装", [], "a")];
        const result = buildDramaAssetCompletion(segment("林知夏抬头", ["look"]), [casts[0]], casts);
        assert.equal(result.referenceCastIds, undefined);
        assert.equal(result.added, 0);
        assert.equal(result.videoPromptOverride, "林知夏（参考图1）抬头");
    });
    test("keeps uploaded image identity when adding casts shifts reference numbers", () => {
        const casts = [actor("a", "林知夏"), actor("b", "周砚")];
        const input = segment("林知夏（参考图1）与周砚，背景参照参考图2。", ["a"]);
        input.request.references.push({ castId: "", name: "背景", kind: "image", label: "参考图2", resourceId: "upload", sent: true });
        const result = buildDramaAssetCompletion(input, casts, casts);
        assert.deepEqual(result.referenceCastIds, ["a", "b"]);
        assert.equal(result.videoPromptOverride, "林知夏（参考图1）与周砚（参考图2），背景参照参考图3。");
        assert.equal(input.request.references[1].resourceId, "upload");
    });
    test("is idempotent after saving", () => {
        const casts = [actor("a", "林知夏")];
        const input = segment("林知夏（参考图1）望向远处", ["a"]);
        assert.deepEqual(buildDramaAssetCompletion(input, casts, casts), { referenceCastIds: undefined, videoPromptOverride: undefined, added: 0 });
    });
    test("refuses a stale or conflicting manual tag without silently relinking it", () => {
        const casts = [actor("a", "林知夏"), actor("b", "周砚")];
        assert.throws(() => buildDramaAssetCompletion(segment("林知夏（参考图3）", ["a"]), casts, casts), /没有对应资产/);
        assert.throws(() => buildDramaAssetCompletion(segment("林知夏（参考图2）", ["a", "b"]), casts, casts), /手动标签指向其他资产/);
    });
    test("refuses conflicting aliases in selected assets", () => {
        const casts = [actor("a", "林知夏", ["小林"]), actor("b", "林晚", ["小林"])];
        assert.throws(() => buildDramaAssetCompletion(segment("小林与林知夏"), casts, casts), /多个已选资产/);
    });
    test("does not match Latin names embedded in other words", () => {
        assert.deepEqual(
            findDramaAssetMatches(segment("Anna passed Ann."), [], [actor("a", "Ann")]).map((m) => m.name),
            ["Ann"],
        );
        assert.deepEqual(findDramaAssetMatches(segment("Anna"), [], [actor("a", "Ann")]), []);
    });
    test("enforces native reference and prompt size limits", () => {
        const casts = Array.from({ length: 21 }, (_, i) => actor(`a${i}`, `角色${i}`));
        assert.throws(() => buildDramaAssetCompletion(segment("角色0"), casts, casts), /20/);
        assert.throws(() => buildDramaAssetCompletion(segment("甲".repeat(12001)), [], []), /12000/);
    });
});
