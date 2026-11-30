import type { DramaCast, DramaSegment, DramaShot } from "@/services/api/drama";

export type DramaAssetMatch = { name: string; candidates: DramaCast[]; ambiguous: boolean };
const escape = (value: string) => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
function aliases(cast: DramaCast): string[] {
    try {
        const values: unknown = JSON.parse(cast.aliasesJson || "[]");
        return Array.isArray(values) ? values.filter((value): value is string => typeof value === "string") : [];
    } catch {
        return [];
    }
}
function names(cast: DramaCast) {
    return [...new Set([cast.name, ...aliases(cast)].map((name) => name.trim()).filter((name) => name.length >= 2))];
}
function namePattern(name: string) {
    return new RegExp(`(?<![A-Za-z0-9])${escape(name)}(?![A-Za-z0-9])`, "gu");
}
const offscreen = /不入画|不出场|未出场|未出现|不出现|画外|仅提及|旁白|提到|提及/;
const quotedSpeech = /“[^”]*”|「[^」]*」|"[^"\n]*"/g;

/** Match only visible action, scene, speaker and prompt, never a name mentioned only in dialogue. */
export function findDramaAssetMatches(segment: DramaSegment, shots: DramaShot[], cast: DramaCast[]): DramaAssetMatch[] {
    const text = [segment.videoPrompt, ...shots.flatMap((shot) => [shot.action, shot.scene, shot.speaker, shot.imagePrompt])].join("\n").replace(quotedSpeech, "");
    const clauses = text.split(/[。；;\n]/).filter((clause) => !offscreen.test(clause));
    const byName = new Map<string, DramaCast[]>();
    for (const item of cast.filter((item) => !item.parentId))
        for (const name of names(item)) {
            const items = byName.get(name) || [];
            if (!items.some((candidate) => candidate.id === item.id)) items.push(item);
            byName.set(name, items);
        }
    // Longest names consume their text first: 林晚宁 must not accidentally select 林晚.
    let remaining = clauses.join("\n");
    const result: DramaAssetMatch[] = [];
    for (const [name, candidates] of [...byName].sort((a, b) => b[0].length - a[0].length)) {
        if (!namePattern(name).test(remaining)) continue;
        remaining = remaining.replace(namePattern(name), " ".repeat(name.length));
        result.push({ name, candidates, ambiguous: candidates.length > 1 });
    }
    return result;
}

const refKey = (ref: DramaSegment["request"]["references"][number]) => (ref.castId ? `cast:${ref.castId}` : `image:${ref.resourceId}`);

/** Append unique cast references while keeping chosen looks, uploaded images and original numbering semantics. */
export function buildDramaAssetCompletion(segment: DramaSegment, selected: DramaCast[], allCast: DramaCast[]) {
    const references = segment.request.references;
    const byId = new Map(allCast.map((cast) => [cast.id, cast]));
    const ids = references.filter((ref) => ref.castId).map((ref) => ref.castId);
    for (const cast of selected) {
        if (!ids.some((id) => id === cast.id || byId.get(id)?.parentId === cast.id)) ids.push(cast.id);
    }
    if (ids.length > 20) throw new Error("补齐后超过每段 20 个参考设定，请减少选择。");
    const nextKeys = [...ids.map((id) => `cast:${id}`), ...references.filter((ref) => !ref.castId).map(refKey)];
    let prompt = segment.videoPrompt.replace(/@?参考图\s*(\d+)/g, (token, number: string) => {
        const previous = references[Number(number) - 1];
        if (!previous) throw new Error(`提示词中的 ${token} 没有对应资产，请先修正引用。`);
        return `参考图${nextKeys.indexOf(refKey(previous)) + 1}`;
    });
    const replacements = new Map<string, number>();
    for (const cast of selected) {
        const chosenId = ids.find((id) => id === cast.id || byId.get(id)?.parentId === cast.id);
        if (!chosenId) continue;
        for (const name of names(cast)) {
            const index = ids.indexOf(chosenId) + 1;
            if (replacements.has(name) && replacements.get(name) !== index) throw new Error(`“${name}”对应多个已选资产，请保留一个后再补齐。`);
            replacements.set(name, index);
        }
    }
    if (replacements.size) {
        const pattern = new RegExp(
            `(?<![A-Za-z0-9])(${[...replacements.keys()]
                .sort((a, b) => b.length - a.length)
                .map(escape)
                .join("|")})(?![A-Za-z0-9])`,
            "gu",
        );
        prompt = prompt
            .split(/(“[^”]*”|「[^」]*」|"[^"\n]*"|[。；;\n])/)
            .map((clause) =>
                offscreen.test(clause) || /^[“「"]/.test(clause)
                    ? clause
                    : clause.replace(pattern, (name, _group, offset: number) => {
                          // Existing manual tags remain intact; do not insert a second label.
                          const manual = /^\s*[（(]?\s*@?参考图\s*(\d+)/.exec(clause.slice(offset + name.length));
                          if (manual) {
                              if (Number(manual[1]) !== replacements.get(name)) throw new Error(`“${name}”已有手动标签指向其他资产，请先确认该引用。`);
                              return name;
                          }
                          return `${name}（参考图${replacements.get(name)}）`;
                      }),
            )
            .join("");
    }
    if (Array.from(prompt.trim()).length > 12000) throw new Error("补齐后提示词超过 12000 字，请精简后再匹配。");
    const changedReferences =
        ids.join("\0") !==
        references
            .filter((ref) => ref.castId)
            .map((ref) => ref.castId)
            .join("\0");
    return { referenceCastIds: changedReferences ? ids : undefined, videoPromptOverride: prompt !== segment.videoPrompt || changedReferences ? prompt : undefined, added: ids.length - references.filter((ref) => ref.castId).length };
}
