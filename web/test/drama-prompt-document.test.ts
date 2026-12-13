import { expect, test } from "bun:test";
import type { CanvasResourceReference } from "../src/lib/canvas/canvas-resource-references";
import { DRAMA_PROMPT_DURATION, DRAMA_PROMPT_RESOURCE, dramaPromptNodeText, normalizeDramaDuration, parseDramaPrompt } from "../src/lib/drama/prompt-document";

const reference = (number: number, name = "陈观"): CanvasResourceReference => ({
    id: `cast-${number}`,
    nodeId: "",
    kind: "image",
    label: `参考图${number}`,
    mentionToken: `参考图${number}`,
    displayLabel: `参考图${number} · ${name}`,
    title: name,
    active: true,
});
const references = [reference(1), reference(10), reference(2, "院落")];

test("OAC prompt token and line text roundtrip is exact and never adopts external tags", () => {
    for (const raw of ["", "\n", "\n\n", "c04,2.0s,参考图1与参考图10\n\n结尾\n", "C01 / 0.50 S  @参考图2", " c02  25.25s 文本", "正文2s不变，参考图999保留。", "<role>external-id</role><duration-ms>2000</duration-ms>", "\uFEFF正文\r\n末行"])
        expect(dramaPromptNodeText(parseDramaPrompt(raw, references))).toBe(raw);
});

test("double-digit references and same display names retain exact independent identities", () => {
    const nodes = parseDramaPrompt("参考图10参考图1 @参考图2 @图片10 参考图100", references).content![0]!.content!;
    expect(nodes.filter((node) => node.type === DRAMA_PROMPT_RESOURCE).map((node) => [node.attrs!.referenceId, node.attrs!.token])).toEqual([
        ["cast-10", "参考图10"],
        ["cast-1", "参考图1"],
        ["cast-2", "@参考图2"],
        ["cast-10", "@图片10"],
    ]);
    expect(dramaPromptNodeText(parseDramaPrompt("陈观与陈观", references))).toBe("陈观与陈观");
    expect(parseDramaPrompt("陈观与陈观", references).content![0]!.content!.some((node) => node.type === DRAMA_PROMPT_RESOURCE)).toBe(false);
});

test("unknown and ambiguous labels remain ordinary text", () => {
    const duplicate = { ...reference(1), id: "another-cast" };
    const doc = parseDramaPrompt("参考图1 参考图3 @unknown", [references[0]!, duplicate]);
    expect(doc.content![0]!.content).toEqual([{ type: "text", text: "参考图1 参考图3 @unknown" }]);
});

test("only cNN line-prefix duration syntax becomes an atom while cNN stays text", () => {
    const doc = parseDramaPrompt("c04,2.0s,(姿态)\nC5 / 4s\n c06 1.2 s\n中间c04,2s\nc04,-2s\nc04,Infinitys\nc04,2seconds", []);
    expect(
        doc
            .content!.flatMap((node) => node.content || [])
            .filter((node) => node.type === DRAMA_PROMPT_DURATION)
            .map((node) => node.attrs!.seconds),
    ).toEqual(["2.0", "4", "1.2"]);
    expect(doc.content![0]!.content![0]).toEqual({ type: "text", text: "c04," });
});

test("duration edits clamp and normalize decimals but invalid draft retains last valid source", () => {
    expect(normalizeDramaDuration("25", "2.0", 15)).toBe("15.0");
    expect(normalizeDramaDuration("30", "2.0")).toBe("30.0");
    expect(normalizeDramaDuration("30", "2.0", 0)).toBe("30.0");
    expect(normalizeDramaDuration("-1", "2.0")).toBe("0.0");
    expect(normalizeDramaDuration("2。76", "2.0")).toBe("2.8");
    expect(normalizeDramaDuration("20", "2.0", 30)).toBe("20.0");
    for (const bad of ["", "abc", "2.3.4", "NaN", "Infinity", "2e4"]) expect(normalizeDramaDuration(bad, "2.5", 30)).toBe("2.5");
    expect(dramaPromptNodeText(parseDramaPrompt("c04,30s", []))).toBe("c04,30s");
});

test("typing a reference number can continue before it becomes an atom", () => {
    const doc = parseDramaPrompt("参考图1", references, 4);
    expect(doc.content![0]!.content).toEqual([{ type: "text", text: "参考图1" }]);
    expect(parseDramaPrompt("参考图10 ", references, 6).content![0]!.content![0]!.attrs!.referenceId).toBe("cast-10");
});

test("readable clipboard serialization differs only in reference display text", () => {
    const doc = parseDramaPrompt("c04,2.0s 参考图1看向参考图2\n参考图10", references);
    expect(dramaPromptNodeText(doc, true)).toBe("c04,2.0s 陈观看向院落\n陈观");
    expect(dramaPromptNodeText(doc)).toBe("c04,2.0s 参考图1看向参考图2\n参考图10");
});

test("unique full Chinese and English reference names decorate existing OAC text losslessly", () => {
    const refs = [reference(1, "Leon Hale"), reference(2, "Clara"), reference(3, "手动轮椅")];
    const raw = "00:00-00:02 Leon Hale推着手动轮椅走向Clara。\nClara pauses beside Leon Hale.";
    const doc = parseDramaPrompt(raw, refs);
    const nodes = doc.content!.flatMap((line) => line.content || []).filter((node) => node.type === DRAMA_PROMPT_RESOURCE);
    expect(nodes.map((node) => node.attrs!.token)).toEqual(["Leon Hale", "手动轮椅", "Clara", "Clara", "Leon Hale"]);
    expect(nodes.map((node) => node.attrs!.canonicalToken)).toEqual(["参考图1", "参考图3", "参考图2", "参考图2", "参考图1"]);
    expect(dramaPromptNodeText(doc)).toBe(raw);
    expect(doc.content!.flatMap((line) => line.content || []).some((node) => node.type === DRAMA_PROMPT_DURATION)).toBe(false);
});

test("name decoration requires complete English words and does not guess first names or aliases", () => {
    const refs = [reference(1, "Leon Hale"), reference(2, "Clara")];
    const raw = "Leon, Hale, Clarabelle, McClara, Clara_2, Clara2, (Clara), Leon Hale's wheel.";
    const nodes = parseDramaPrompt(raw, refs).content![0]!.content!.filter((node) => node.type === DRAMA_PROMPT_RESOURCE);
    expect(nodes.map((node) => node.attrs!.token)).toEqual(["Clara", "Leon Hale"]);
});

test("same display names and appearance identities never bind automatically", () => {
    const refs = [reference(1, "陈观"), reference(2, "陈观"), reference(3, "陈观 · 夜行")];
    const raw = "陈观走向陈观 · 夜行。参考图1和参考图2明确引用。";
    const doc = parseDramaPrompt(raw, refs);
    expect(doc.content![0]!.content!.filter((node) => node.type === DRAMA_PROMPT_RESOURCE).map((node) => node.attrs!.token)).toEqual(["陈观 · 夜行", "参考图1", "参考图2"]);
    expect(dramaPromptNodeText(doc)).toBe(raw);
});

test("colon quoted dialogue stays literal including multiline and incomplete speech", () => {
    const refs = [reference(1, "Clara"), reference(2, "手动轮椅")];
    const raw = 'Clara：“Clara坐在手动轮椅上。\nClara继续说。”手动轮椅移入画面。\n旁白: "Clara uses 手动轮椅" Clara转身。\nClara： “Clara未结束';
    const doc = parseDramaPrompt(raw, refs);
    expect(
        doc
            .content!.flatMap((line) => line.content || [])
            .filter((node) => node.type === DRAMA_PROMPT_RESOURCE)
            .map((node) => node.attrs!.token),
    ).toEqual(["Clara", "手动轮椅", "Clara", "Clara"]);
    expect(dramaPromptNodeText(doc)).toBe(raw);
});

test("attachment names as canonical tokens retain dialogue and word boundaries without numbered aliases", () => {
    const refs = [reference(1, "Clara"), reference(2, "手动轮椅")].map((ref) => ({ ...ref, label: ref.title, displayLabel: ref.title, mentionToken: ref.title }));
    const raw = "Clara：“Clara坐上手动轮椅。”Clarabelle, McClara, Clara_2, Clara2。\n手动轮椅前的Clara。参考图1 @图片2 @Clara @unknown";
    const doc = parseDramaPrompt(raw, refs);
    expect(
        doc
            .content!.flatMap((line) => line.content || [])
            .filter((node) => node.type === DRAMA_PROMPT_RESOURCE)
            .map((node) => [node.attrs!.token, node.attrs!.canonicalToken]),
    ).toEqual([
        ["Clara", "Clara"],
        ["手动轮椅", "手动轮椅"],
        ["Clara", "Clara"],
        ["@Clara", "Clara"],
    ]);
    expect(dramaPromptNodeText(doc)).toBe(raw);
});

test("attachment references with the same canonical name stay ambiguous", () => {
    const refs = [reference(1, "Clara"), reference(2, "Clara")].map((ref) => ({ ...ref, label: "Clara", displayLabel: "Clara", mentionToken: "Clara" }));
    const raw = "Clara转身。@Clara 参考图1 @图片2";
    const doc = parseDramaPrompt(raw, refs);
    expect(doc.content![0]!.content).toEqual([{ type: "text", text: raw }]);
    expect(dramaPromptNodeText(doc)).toBe(raw);
});
