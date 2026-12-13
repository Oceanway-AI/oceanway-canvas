import { expect, test } from "bun:test";
import { reconcileDramaCanvas, dramaCanvasAgentContext } from "@/lib/canvas/drama-live-binding";
import { buildDramaCastNode } from "@/lib/canvas/drama-canvas-projection";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { CanvasNodeType, type CanvasConnection } from "@/types/canvas";
import type { DramaCast, DramaSettings, DramaTake } from "@/services/api/drama";

const base = {
    id: "hero",
    assetId: "native-hero",
    assetVersionId: "version-hero",
    projectId: "film",
    revision: 2,
    kind: "character",
    name: "苏禾",
    appearance: "蓝衣",
    description: "人物设定",
    imagePrompt: "人物参考",
    imageResourceId: "portrait",
    imageStatus: "ready",
    aliasesJson: "[]",
} as DramaCast;
const look = { ...base, id: "look", assetId: "native-look", assetVersionId: "version-look", parentId: "hero", lookName: "工作服", imageResourceId: "uniform" };
const media = { urlOf: (id: string) => `/resources/${id}`, assetIdOf: (id: string) => `asset-${id}` };
const settings = { assets: { characterRatio: "3:4" } } as DramaSettings;
const image = (cast: DramaCast) => buildDramaCastNode({ projectId: "film", cast, media, topLeft: { x: 200, y: 400 }, takes: [{ id: "take", resourceId: cast.imageResourceId, version: 1, source: "upload" }] as DramaTake[] });
const field = (id: string, content: string) => ({ ...createCanvasNode(CanvasNodeType.Text, { x: 900, y: 800 }, { content, dramaBinding: { projectId: "film", kind: "cast", id: "hero", field: "appearance", revision: 2, baseline: "蓝衣" } }), id });

test("asset-card migration preserves media IDs, takes, manual nodes, connected fields and dirty drafts", () => {
    const primary = image(base),
        variant = image(look);
    const note = createCanvasNode(CanvasNodeType.Text, { x: 50, y: 70 }, { content: "手工笔记" });
    const clean = field("clean", "蓝衣"),
        dirty = { ...field("dirty", "红衣草稿"), metadata: { ...field("unused", "红衣草稿").metadata, dramaBinding: { projectId: "film", kind: "cast" as const, id: "look", field: "appearance" as const, revision: 2, baseline: "蓝衣" } } };
    const connected = { ...field("connected", "人物设定"), metadata: { content: "人物设定", dramaBinding: { projectId: "film", kind: "cast" as const, id: "hero", field: "description" as const, revision: 2, baseline: "人物设定" } } };
    const edges = [
        { id: "manual", fromNodeId: connected.id, toNodeId: note.id },
        { id: "image-ref", fromNodeId: variant.id, toNodeId: note.id },
    ] as CanvasConnection[];
    const input = { projectId: "film", cast: [base, look], details: [], settings, media, connections: edges };
    const result = reconcileDramaCanvas({ ...input, nodes: [primary, variant, clean, dirty, connected, note] });
    expect(result.nodes.find((node) => node.id === clean.id)).toBeUndefined();
    expect(result.nodes.find((node) => node.id === dirty.id)?.metadata?.content).toBe("红衣草稿");
    expect(result.nodes.find((node) => node.id === connected.id)?.metadata?.dramaBinding).toBeUndefined();
    expect(result.nodes.find((node) => node.id === note.id)).toBe(note);
    for (const original of [primary, variant]) {
        const current = result.nodes.find((node) => node.id === original.id)!;
        expect(current.metadata?.storageKey).toBe(original.metadata?.storageKey);
        expect(current.metadata?.assetId).toBe(original.metadata?.assetId);
        expect(current.metadata?.mediaVersions).toEqual(original.metadata?.mediaVersions);
    }
    expect(result.nodes.filter((node) => node.metadata?.dramaAssetCard)).toHaveLength(0);
    expect(edges.every((edge) => result.nodes.some((node) => node.id === edge.fromNodeId) && result.nodes.some((node) => node.id === edge.toNodeId))).toBe(true);
    expect(reconcileDramaCanvas({ ...input, nodes: result.nodes }).nodes).toBe(result.nodes);
});

test("native cards carry stable identities and Agent scope; old frames preserve manual content", () => {
    const primary = image(base),
        variant = image(look);
    const legacy = { ...createCanvasNode(CanvasNodeType.Frame, { x: 10, y: 20 }), id: "legacy", metadata: { dramaAssetCard: { projectId: "film", castId: base.id, selectedCastId: look.id, memberIds: [base.id, look.id] } } };
    const note = { ...createCanvasNode(CanvasNodeType.Text, { x: 50, y: 80 }, { content: "保留手工节点" }), parentId: legacy.id };
    const input = { projectId: "film", cast: [base, look], details: [], settings, media };
    const nodes = reconcileDramaCanvas({ ...input, nodes: [legacy, { ...primary, parentId: legacy.id }, { ...variant, parentId: legacy.id }, note] }).nodes;
    expect(nodes.find((node) => node.id === legacy.id)?.metadata?.dramaAssetCard).toBeUndefined();
    expect(nodes.find((node) => node.id === note.id)).toBe(note);
    for (const [original, cast] of [
        [primary, base],
        [variant, look],
    ] as const) {
        const current = nodes.find((node) => node.id === original.id)!;
        expect(current.type).toBe(CanvasNodeType.Text);
        expect(current.parentId).toBeUndefined();
        expect(current.metadata?.characterAssetId).toBe(cast.assetId);
        expect(current.metadata?.characterVersionId).toBe(cast.assetVersionId);
        expect(current.metadata?.storageKey).toBe(original.metadata?.storageKey);
        expect(dramaCanvasAgentContext("film", nodes, [current.id]).castId).toBe(cast.id);
    }
    expect(reconcileDramaCanvas({ ...input, nodes }).nodes).toBe(nodes);
});

test("scene and prop use native image asset categories with the same stable entity ID", () => {
    for (const kind of ["scene", "prop"] as const) {
        const cast = { ...base, id: kind, kind, assetId: `native-${kind}` };
        const node = image(cast);
        expect(node.type).toBe(CanvasNodeType.Image);
        expect(node.metadata?.assetId).toBe(cast.assetId);
        expect(node.metadata?.assetCategory).toBe(kind === "scene" ? "environment" : "prop");
        expect(node.metadata?.dramaRef?.id).toBe(cast.id);
    }
});
