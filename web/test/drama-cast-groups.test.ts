import { expect, test } from "bun:test";
import type { DramaCast } from "../src/services/api/drama";
import { groupDramaCasts, indexDramaCastGroups } from "../src/lib/drama/cast-groups";

const cast = (id: string, name = id, extra: Partial<DramaCast> = {}): DramaCast => ({
    id,
    assetId: `asset-${id}`,
    assetVersionId: `version-${id}`,
    projectId: "project",
    revision: 1,
    kind: "character",
    name,
    aliasesJson: "[]",
    role: "",
    description: "",
    appearance: "",
    voiceInstructions: "",
    importance: 0,
    imageVersion: 1,
    imageStatus: "ready",
    imageResourceId: `${id}-image`,
    locked: false,
    position: 0,
    ...extra,
});
const ids = (items: readonly DramaCast[]) => groupDramaCasts(items).map((group) => [group.id, group.members.map((member) => member.id)]);

test("real parent identities group appearances and retain source objects", () => {
    const primary = cast("hero", "人物");
    const look = cast("coat", "同名", { parentId: primary.id, lookName: "外套" });
    const unrelated = cast("other", "同名");
    const rows = [look, unrelated, primary];
    const before = structuredClone(rows);
    const groups = groupDramaCasts(rows);
    expect(groups.map((group) => [group.id, group.members.map((member) => member.id)])).toEqual([
        ["hero", ["hero", "coat"]],
        ["other", ["other"]],
    ]);
    expect(groups[0].primary).toBe(primary);
    expect(groups[0].members[1]).toBe(look);
    expect(rows).toEqual(before);
    expect(indexDramaCastGroups(groups).get("coat")).toBe(groups[0]);
});

test("aliases describe names but never join distinct native asset families", () => {
    const rows = [cast("actor", "人物"), cast("actor-look", "人物", { parentId: "actor", lookName: "雨衣" }), cast("hero", "主角", { aliasesJson: '["人物"]' }), cast("hero-look", "主角", { parentId: "hero", lookName: "制服" })];
    const before = structuredClone(rows);
    expect(ids(rows)).toEqual([
        ["actor", ["actor", "actor-look"]],
        ["hero", ["hero", "hero-look"]],
    ]);
    expect(rows).toEqual(before);
    expect(indexDramaCastGroups(groupDramaCasts(rows)).get("hero-look")?.primary.id).toBe("hero");
});

test("alias chains preserve each native root identity", () => {
    expect(ids([cast("a", "A", { aliasesJson: '["B"]' }), cast("b", "B", { aliasesJson: '["C"]' }), cast("c", "C"), cast("d", "D")])).toEqual([
        ["a", ["a"]],
        ["b", ["b"]],
        ["c", ["c"]],
        ["d", ["d"]],
    ]);
});

test("same names, fuzzy spellings, roles and unknown aliases never infer an identity", () => {
    const rows = [cast("a", "人物"), cast("b", "人物", { role: "主角" }), cast("c", "主角", { aliasesJson: '["人","人物甲","Actor"]' }), cast("d", "actor")];
    expect(groupDramaCasts(rows).map((group) => group.members.length)).toEqual([1, 1, 1, 1]);
});

test("ambiguous names and multiple explicit targets keep roots separate", () => {
    const ambiguous = [cast("a", "A", { aliasesJson: '["B"]' }), cast("b1", "B"), cast("b2", "B")];
    expect(groupDramaCasts(ambiguous).map((group) => group.members.length)).toEqual([1, 1, 1]);
    const multi = [cast("a", "A", { aliasesJson: '["B","C"]' }), cast("b", "B"), cast("c", "C"), cast("d", "D", { aliasesJson: '["A"]' })];
    expect(groupDramaCasts(multi).map((group) => group.members.length)).toEqual([1, 1, 1, 1]);
});

test("alias cycles and incoming paths preserve their original parent families", () => {
    const rows = [cast("a", "A", { aliasesJson: '["B"]' }), cast("a-look", "A", { parentId: "a" }), cast("b", "B", { aliasesJson: '["A"]' }), cast("c", "C", { aliasesJson: '["B"]' })];
    expect(ids(rows)).toEqual([
        ["a", ["a", "a-look"]],
        ["b", ["b"]],
        ["c", ["c"]],
    ]);
});

test("missing parents stay visible with their own valid descendants", () => {
    const rows = [cast("orphan", "A", { parentId: "deleted", aliasesJson: '["B"]' }), cast("child", "A", { parentId: "orphan" }), cast("b", "B")];
    expect(ids(rows)).toEqual([
        ["orphan", ["orphan", "child"]],
        ["b", ["b"]],
    ]);
});

test("parent cycles remain visible instead of disappearing or recursively looping", () => {
    const rows = [cast("a", "A", { parentId: "b" }), cast("b", "B", { parentId: "a" }), cast("c", "C", { parentId: "a" })];
    expect(ids(rows)).toEqual([
        ["a", ["a"]],
        ["b", ["b"]],
        ["c", ["c"]],
    ]);
});

test("kind and project boundaries apply to aliases and parent relationships", () => {
    const rows = [cast("a", "A", { aliasesJson: '["B"]' }), cast("b", "B", { kind: "prop" }), cast("c", "C", { aliasesJson: '["B"]', projectId: "other" }), cast("d", "D", { parentId: "b" })];
    expect(groupDramaCasts(rows).map((group) => group.members.length)).toEqual([1, 1, 1, 1]);
});

test("malformed alias documents do not partially bind or discard assets", () => {
    for (const aliasesJson of ["", "[", "null", '"B"', '["B",1]', '{"name":"B"}']) {
        expect(ids([cast("a", "A", { aliasesJson }), cast("b", "B")])).toEqual([
            ["a", ["a"]],
            ["b", ["b"]],
        ]);
    }
});

test("self aliases and duplicate explicit targets do not create false cycles", () => {
    expect(ids([cast("a", "A", { aliasesJson: '["A","B","B"]' }), cast("b", "B", { aliasesJson: '["B"]' })])).toEqual([
        ["a", ["a"]],
        ["b", ["b"]],
    ]);
});
