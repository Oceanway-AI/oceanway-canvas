import type { JSONContent } from "@tiptap/core";
import type { Node as ProseMirrorNode } from "@tiptap/pm/model";
import { canvasResourceMentionToken, type CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";

export const DRAMA_PROMPT_RESOURCE = "dramaPromptResource";
export const DRAMA_PROMPT_DURATION = "dramaPromptDuration";
export type DramaPromptAssetKind = "role" | "location" | "prop" | "material";

export function dramaPromptReferenceName(reference: CanvasResourceReference) {
    return (reference.displayLabel || reference.label).replace(/^@?(?:参考图|图片)\s*\d+\s*[·:：]\s*/, "");
}

export function dramaPromptReferenceKind(reference: CanvasResourceReference): DramaPromptAssetKind {
    const kind = (reference as CanvasResourceReference & { assetKind?: string }).assetKind || reference.category;
    return kind === "character" || reference.kind === "character" ? "role" : kind === "scene" ? "location" : kind === "prop" ? "prop" : "material";
}

export function dramaPromptReferenceNode(reference: CanvasResourceReference, token = canvasResourceMentionToken(reference)): JSONContent {
    return {
        type: DRAMA_PROMPT_RESOURCE,
        attrs: {
            referenceId: reference.id,
            canonicalToken: canvasResourceMentionToken(reference),
            token,
            label: dramaPromptReferenceName(reference),
            assetKind: dramaPromptReferenceKind(reference),
            storageKey: reference.previewStorageKey || reference.storageKey || "",
            previewUrl: reference.previewUrl || "",
        },
    };
}

function referenceTokens(references: CanvasResourceReference[]) {
    const matches = new Map<string, CanvasResourceReference | null>();
    const add = (token: string, reference: CanvasResourceReference) => {
        if (!token || token.length < 2) return;
        const previous = matches.get(token);
        const sameIdentity = previous?.id === reference.id && canvasResourceMentionToken(previous) === canvasResourceMentionToken(reference);
        matches.set(token, previous === undefined || sameIdentity ? reference : null);
    };
    for (const reference of references) {
        const canonical = canvasResourceMentionToken(reference);
        // Bare names still need word boundaries and dialogue protection, even
        // when the model's attachment mode uses them as canonical mentions.
        if (/^[@＠]/.test(canonical) || /^@?(?:参考图|图片)\s*\d+$/.test(canonical)) add(canonical, reference);
        if (reference.label) add(`@${reference.label}`, reference);
        const number = /^@?(?:参考图|图片)\s*(\d+)$/.exec(reference.label)?.[1];
        if (number) {
            add(`参考图${number}`, reference);
            add(`@参考图${number}`, reference);
            add(`@图片${number}`, reference);
        }
        if (reference.nodeId && !reference.assetId) add(`@[node:${reference.nodeId}]`, reference);
    }
    return [...matches].filter((entry): entry is [string, CanvasResourceReference] => entry[1] !== null).sort((a, b) => b[0].length - a[0].length);
}

function tokenBoundary(token: string, value: string, end: number) {
    const next = value[end];
    if (!next || token.endsWith("]")) return true;
    return /\d$/.test(token) ? !/\d/.test(next) : /\s|[,.!?;:，。！？；：、)\]}】）]/u.test(next);
}

function referenceNames(references: CanvasResourceReference[]) {
    const names = new Map<string, CanvasResourceReference | null>();
    for (const reference of references) {
        const name = dramaPromptReferenceName(reference).trim();
        if (!name || /^@?(?:参考图|图片)\s*\d+$/.test(name) || /[\r\n]/.test(name)) continue;
        const previous = names.get(name);
        const sameIdentity = previous?.id === reference.id && canvasResourceMentionToken(previous) === canvasResourceMentionToken(reference);
        names.set(name, previous === undefined || sameIdentity ? reference : null);
    }
    // Keep ambiguous longer names in the scan so they cannot fall back to a
    // shorter, unrelated asset with a coincidentally matching prefix.
    return [...names].sort((a, b) => b[0].length - a[0].length);
}

function nameBoundary(name: string, text: string, start: number) {
    const previous = text[start - 1] || "",
        next = text[start + name.length] || "";
    if (previous === "@" || previous === "＠") return false;
    const word = /[\p{Script=Latin}\p{N}\p{M}_]/u;
    return !(word.test(name[0]) && word.test(previous)) && !(word.test(name.at(-1)!) && word.test(next));
}

function dialogueRanges(text: string) {
    const ranges: Array<{ from: number; to: number }> = [];
    let afterColon = false,
        from = -1;
    for (let index = 0; index < text.length; index++) {
        const char = text[index];
        if (from >= 0) {
            if (char === '"' || char === "“" || char === "”") {
                ranges.push({ from, to: index });
                from = -1;
            }
            continue;
        }
        if (afterColon && /\s/.test(char)) continue;
        if (afterColon && (char === '"' || char === "“" || char === "”")) {
            from = index + 1;
            afterColon = false;
            continue;
        }
        afterColon = char === ":" || char === "：";
    }
    if (from >= 0) ranges.push({ from, to: text.length });
    return ranges;
}

/** Decorate only supplied reference tokens or unique full names and cNN seconds.
 * Names retain their exact source lexeme; quoted dialogue is never auto-bound. */
export function parseDramaPrompt(value: string, references: CanvasResourceReference[], preserveAtOffset?: number): JSONContent {
    const tokens = referenceTokens(references);
    const names = referenceNames(references),
        dialogue = dialogueRanges(value);
    let lineOffset = 0;
    const content = value.split("\n").map((line): JSONContent => {
        const duration = /^([\t ]*c\d+\s*(?:,\s*|\s*\/\s*|\s+))(\d+(?:\.\d+)?)(\s*s)\b/i.exec(line);
        const durationStart = duration ? duration[1].length : -1;
        const durationEnd = duration ? durationStart + duration[2].length + duration[3].length : -1;
        const nodes: JSONContent[] = [];
        let start = 0;
        let index = 0;
        const pushText = (end: number) => {
            if (end > start) nodes.push({ type: "text", text: line.slice(start, end) });
        };
        while (index < line.length) {
            if (duration && index === durationStart && Number.isFinite(Number(duration[2])) && lineOffset + durationEnd !== preserveAtOffset) {
                pushText(index);
                nodes.push({ type: DRAMA_PROMPT_DURATION, attrs: { seconds: duration[2], suffix: duration[3] } });
                index = start = durationEnd;
                continue;
            }
            const reference = tokens.find(([token]) => line.startsWith(token, index) && tokenBoundary(token, line, index + token.length) && lineOffset + index + token.length !== preserveAtOffset);
            const named = reference
                ? undefined
                : names.find(
                      ([name]) =>
                          line.startsWith(name, index) &&
                          nameBoundary(name, line, index) &&
                          lineOffset + index + name.length !== preserveAtOffset &&
                          !dialogue.some((range) => lineOffset + index < range.to && lineOffset + index + name.length > range.from),
                  );
            const matched = reference || (named?.[1] ? ([named[0], named[1]] as const) : undefined);
            if (!matched) {
                if (named) {
                    index += named[0].length;
                    continue;
                }
                index++;
                continue;
            }
            pushText(index);
            nodes.push(dramaPromptReferenceNode(matched[1], matched[0]));
            index = start = index + matched[0].length;
        }
        pushText(line.length);
        lineOffset += line.length + 1;
        return { type: "paragraph", content: nodes };
    });
    return { type: "doc", content };
}

export function dramaPromptNodeText(node: JSONContent, readable = false): string {
    if (node.type === "text") return node.text || "";
    if (node.type === "hardBreak") return "\n";
    if (node.type === DRAMA_PROMPT_RESOURCE) return String(node.attrs?.[readable ? "label" : "token"] || "");
    if (node.type === DRAMA_PROMPT_DURATION) return `${node.attrs?.seconds || "0"}${readable ? "s" : node.attrs?.suffix || "s"}`;
    return (node.content || []).map((child) => dramaPromptNodeText(child, readable)).join(node.type === "doc" ? "\n" : "");
}

export function normalizeDramaDuration(input: string, previous: string, maximum = Number.POSITIVE_INFINITY) {
    const value = input.trim().replace(/[。．,，]/g, ".");
    if (!/^-?\d+(?:\.\d*)?$/.test(value) || !Number.isFinite(Number(value))) return previous;
    const limit = Number.isFinite(maximum) && maximum > 0 ? maximum : Number.POSITIVE_INFINITY;
    return Math.max(0, Math.min(limit, Math.round(Number(value) * 10) / 10)).toFixed(1);
}

export function dramaPromptTextOffset(doc: ProseMirrorNode, position: number) {
    let result = 0;
    let done = false;
    doc.forEach((block, offset, index) => {
        if (done) return;
        if (index > 0) result++;
        block.forEach((node, inside) => {
            if (done) return;
            const start = offset + 1 + inside;
            if (position <= start) {
                done = true;
                return;
            }
            const text = dramaPromptNodeText(node.toJSON());
            if (position < start + node.nodeSize) {
                result += node.isText ? position - start : text.length;
                done = true;
            } else result += text.length;
        });
        if (position <= offset + block.nodeSize - 1) done = true;
    });
    return result;
}

export function dramaPromptDocumentPosition(doc: ProseMirrorNode, textOffset: number) {
    let remaining = Math.max(0, textOffset);
    let result = 1;
    let done = false;
    doc.forEach((block, offset, index) => {
        if (done) return;
        if (index > 0) remaining--;
        result = offset + 1;
        block.forEach((node, inside) => {
            if (done) return;
            const length = dramaPromptNodeText(node.toJSON()).length;
            const start = offset + 1 + inside;
            if (remaining <= length) {
                result = start + (node.isText ? Math.max(0, remaining) : remaining > 0 ? node.nodeSize : 0);
                done = true;
            } else {
                remaining -= length;
                result = start + node.nodeSize;
            }
        });
        if (remaining === 0) done = true;
    });
    return Math.max(1, Math.min(doc.content.size - 1, result));
}
