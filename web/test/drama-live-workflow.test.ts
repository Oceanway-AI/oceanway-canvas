import { expect, test } from "bun:test";
import { canAdoptCanvasMedia, dramaReferenceMap } from "@/lib/canvas/drama-reference-map";
import { arrangeDramaSegment, encloseDramaSegment } from "@/lib/canvas/drama-segment-layout";
import { mergeDramaConnections } from "@/lib/canvas/drama-live-binding";
import { segmentLookPatch } from "@/lib/drama/segment-looks";
import { prioritizeReference, referenceSummary, removeReference } from "@/lib/drama/reference-plan";
import { segmentTailWait } from "@/lib/drama/drama-format";
import { canonicalize } from "json-canonicalize";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { ensureMediaNodeMinimumSize } from "@/lib/canvas/canvas-node-size";
import { reconcileDramaCanvas, dramaBindingDirty, updateDramaMediaPrompt, dramaCanvasAgentContext } from "@/lib/canvas/drama-live-binding";
import { dramaTakeVersions, findDramaCastNode, isDramaCastAssetNode } from "@/lib/canvas/drama-canvas-projection";
import { agentOutboxInterjectBlocker } from "@/lib/canvas/agent-outbox";
import { dramaProductionStep } from "@/lib/drama/production-step";
import { episodeConsoleReadiness } from "@/lib/drama/episode-asset-readiness";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { dramaEpisodeCastIds, organizeDramaCanvas } from "@/lib/canvas/drama-canvas-organization";
import type { DramaCast, DramaEpisodeDetail, DramaEpisodeRow, DramaSettings, DramaTake } from "@/services/api/drama";

const cast: DramaCast = {
    id: "hero",
    revision: 2,
    projectId: "film",
    kind: "character",
    name: "苏禾",
    aliasesJson: "[]",
    role: "主角",
    description: "行走",
    appearance: "蓝衣",
    imagePrompt: "蓝衣角色",
    voiceInstructions: "",
    importance: 1,
    imageResourceId: "portrait",
    imageStatus: "ready",
    imageVersion: 1,
    locked: false,
    position: 0,
};
const media = { urlOf: (id: string) => `/resources/${id}`, assetIdOf: () => undefined };
const settings = { aspectRatio: "16:9", mediaMode: "manual", assets: { characterRatio: "3:4" } } as DramaSettings;
const detail = {
    episode: { id: "ep", title: "启程", number: 1, revision: 4 },
    shots: [{ id: "shot", segmentIndex: 0, action: "出门", dialogue: "出发", speaker: "苏禾", durationMs: 5000, imagePrompt: "门口", videoPrompt: "前进", castIdsJson: '["hero"]', camera: "跟拍", shotSize: "中景" }],
    segments: [
        {
            id: "seg",
            index: 0,
            revision: 5,
            title: "出发",
            videoPrompt: "走出门外",
            videoResourceId: "video",
            durationMs: 5000,
            request: { references: [{ sent: true, castId: "hero", resourceId: "portrait", kind: "character", label: "参考图1", name: "苏禾" }], seconds: 5, operation: "reference_to_video" },
        },
    ],
} as DramaEpisodeDetail;
const reconcile = (nodes: CanvasNodeData[], patch: Partial<DramaCast> = {}) => reconcileDramaCanvas({ projectId: "film", nodes, cast: [{ ...cast, ...patch }], details: [detail], settings, media });

test("production sections preserve bindings, manual nodes, versions and refresh layout", () => {
    const note = createCanvasNode(CanvasNodeType.Text, { x: 120, y: 80 }, { content: "手工笔记" });
    const initial = reconcile([note]);
    const nodes = organizeDramaCanvas(initial.nodes, "film", [cast], [{ id: "ep", number: 1 }]);
    expect(nodes.find((node) => node.id === note.id)).toBe(note);
    for (const original of initial.nodes) {
        const current = nodes.find((node) => node.id === original.id)!;
        expect(current.metadata).toEqual(original.metadata);
        expect(current.title).toBe(original.title);
        expect(current.width).toBe(original.width);
        expect(current.height).toBe(original.height);
        if (original.parentId) expect(current.parentId).toBe(original.parentId);
    }
    const sections = nodes.filter((node) => node.id.startsWith("drama-section:"));
    const hero = findDramaCastNode(nodes, "hero")!;
    expect(hero.metadata?.dramaBinding?.kind).toBe("cast");
    expect(hero.parentId).toBe("drama-section:film:character");
    expect(nodes.filter(isDramaCastAssetNode)).toHaveLength(1);
    expect(sections).toHaveLength(3);
    for (let index = 1; index < sections.length; index++) expect(sections[index].position.x).toBeGreaterThan(sections[index - 1].position.x + sections[index - 1].width);
    expect(organizeDramaCanvas(nodes, "film", [cast], [{ id: "ep", number: 1 }])).toEqual(nodes);
    const refreshed = reconcile(nodes);
    expect(refreshed.nodes).toEqual(nodes);
    expect(refreshed.connections).toEqual(initial.connections);
    const script = nodes.find((node) => node.metadata?.dramaBinding?.kind === "shots")!;
    expect(dramaCanvasAgentContext("film", nodes, [script.id])).toMatchObject({ episodeId: "ep", segmentId: "seg" });
});

test("capacity changes move only generated input links, preserving existing assets and user wiring", () => {
    const base = detail.segments[0];
    const extra = { castId: "", resourceId: "upload", name: "手绘场景", kind: "image" as const, label: "参考图2", sent: false };
    const planned = { ...base, request: { ...base.request, operation: "reference_to_video" as const, references: [base.request.references[0], extra], firstFramePending: true, tailFrameAsReference: true, modelMaxImages: 2, referenceCapacity: 1 } };
    const data = { ...detail, segments: [planned] };
    const input = { projectId: "film", details: [data], cast: [cast], settings, media };
    const first = reconcileDramaCanvas({ ...input, nodes: [] });
    const before = dramaReferenceMap("film", first.nodes, input.cast, [data]);
    const photo = [...before.references.values()].find((r) => r.reference?.resourceId === extra.resourceId)!;
    const hero = [...before.references.values()].find((r) => r.reference?.castId === cast.id)!;
    expect(first.connections.some((edge) => edge.fromNodeId === photo.node.id)).toBe(false);
    const manual = { ...first.connections.find((edge) => edge.fromNodeId === hero.node.id)!, id: "hand-wired" };
    const current = [...first.connections, manual];
    expect(prioritizeReference(planned, hero.reference!)).toMatchObject({ referenceCastIds: ["hero"], referenceImages: [{ name: "手绘场景", resourceId: "upload", position: 1 }] });
    const mixed = { ...planned, referenceMode: "custom" as const, request: { ...planned.request, references: [hero.reference!, extra, { ...hero.reference!, castId: "other" }] } };
    expect(removeReference(mixed, { ...hero.reference! })).toEqual({ referenceCastIds: ["other"], referenceImages: [{ name: "手绘场景", resourceId: "upload", position: 1 }] });
    const updated = {
        ...planned,
        referenceMode: "custom" as const,
        request: {
            ...planned.request,
            firstFramePending: false,
            firstFrameResourceId: "tail",
            references: [
                { ...extra, sent: true, label: "参考图1" },
                { ...planned.request.references[0], sent: false, label: "参考图2" },
            ],
        },
    };
    expect(referenceSummary(updated.request).summary).toBe("图片位 2/2 · 附图 2 · 含尾帧 1 · 仅文字 1");
    const changed = reconcileDramaCanvas({ ...input, nodes: first.nodes, connections: current, details: [{ ...data, segments: [updated] }] });
    const merged = mergeDramaConnections(current, changed);
    expect(merged).toContain(manual);
    expect(merged.some((edge) => edge.fromNodeId === photo.node.id)).toBe(true);
    expect(merged.filter((edge) => edge.fromNodeId === hero.node.id)).toEqual([manual]);
    expect(changed.nodes.find((node) => node.id === photo.node.id)?.position).toEqual(photo.node.position);
});
test("segment look replacement keeps manual edges, selected scope and only current generated inputs", () => {
    const look = { ...cast, id: "evening", parentId: cast.id, lookName: "晚装", imageResourceId: "evening-image" };
    const missing = { ...cast, id: "bag", kind: "prop" as const, imageResourceId: undefined, imageStatus: "failed" as const };
    const original = detail.segments[0];
    const shot = { ...detail.shots[0], propIdsJson: "[]", lookCastIdsJson: '["evening"]' };
    const segment = { ...original, shotIds: [shot.id], request: { ...original.request, references: [...original.request.references, { castId: "bag", label: "参考图2", name: "包", sent: false, kind: "prop" as const }] } };
    const second = { ...original, id: "next-segment", index: 1, shotIds: [], request: { ...original.request, references: [...original.request.references] } };
    const data = { ...detail, shots: [shot], segments: [segment, second] };
    const input = { projectId: "film", details: [data], cast: [look, missing, cast], settings, media };
    const first = reconcileDramaCanvas({ ...input, nodes: [] });
    const map = dramaReferenceMap("film", first.nodes, input.cast, [data]);
    const ref = [...map.references.values()].find((item) => item.asset?.id === cast.id)!;
    const missingRef = [...map.references.values()].find((item) => item.asset?.id === "bag")!;
    expect(missingRef.reference?.sent).toBe(false);
    expect(first.connections.some((edge) => edge.fromNodeId === missingRef.node.id)).toBe(false);
    expect(dramaCanvasAgentContext("film", first.nodes, [ref.node.id])).toMatchObject({ episodeId: "ep", segmentId: "seg", castId: "hero" });
    expect(segmentLookPatch(segment, cast, look)).toEqual({ referenceCastIds: ["evening", "bag"], expectedSegmentId: "seg", expectedRevision: 5 });
    expect(() => segmentLookPatch(segment, cast, missing)).toThrow();
    const manual = { ...first.connections[0], id: "hand-edge" };
    const nextRef = { ...segment.request.references[0], castId: "evening", resourceId: "evening-image" };
    const nextDetail = { ...data, segments: [{ ...segment, request: { ...segment.request, references: [nextRef, segment.request.references[1]] } }, second] };
    const normal = reconcileDramaCanvas({ ...input, details: [nextDetail], nodes: first.nodes, connections: first.connections });
    expect(normal.nodes.find((node) => node.id === ref.node.id)?.metadata?.dramaRef?.id).toBe("evening");
    const updated = reconcileDramaCanvas({ ...input, details: [nextDetail], nodes: first.nodes, connections: [...first.connections, manual] });
    const edges = mergeDramaConnections([...first.connections, manual], updated);
    expect(edges).toContain(manual);
    expect(edges.some((edge) => edge.id === first.connections[0].id)).toBe(false);
    const nextMap = dramaReferenceMap("film", updated.nodes, input.cast, [nextDetail]);
    expect([...nextMap.references.values()].find((item) => item.reference?.castId === "evening")?.source?.id).toBe(nextMap.sources.get("evening")?.id);
    expect(nextMap.uses.get("evening")).toHaveLength(1);
    expect(nextMap.uses.get("hero")?.map((location) => location.segment.id)).toEqual([second.id]);
    expect(nextMap.uses.get("evening")?.map((location) => location.segment.id)).toEqual([segment.id]);
    const parent = first.nodes.find((node) => node.id === ref.node.parentId)!;
    expect(canAdoptCanvasMedia(ref.node, parent)).toBe(false);
    const free = createCanvasNode(CanvasNodeType.Image, { x: 0, y: 0 }, { storageKey: "resource:free-upload" });
    expect(canAdoptCanvasMedia({ ...free, parentId: parent.id }, parent)).toBe(true);
    expect(canAdoptCanvasMedia({ ...free, metadata: { ...free.metadata, dramaPresentationKey: "segment:seg:first-frame" } }, parent)).toBe(false);
    expect(canAdoptCanvasMedia(map.videos.get(segment.id), parent)).toBe(false);
    const ordered = organizeDramaCanvas(updated.nodes, "film", input.cast, [{ id: "ep", number: 1 }]);
    const hero = findDramaCastNode(ordered, cast.id)!,
        variant = findDramaCastNode(ordered, look.id)!;
    expect(variant.position.y).toBe(hero.position.y);
    expect(variant.position.x).toBeGreaterThan(hero.position.x);
    expect(ordered.find((n) => n.metadata?.dramaBinding?.kind === "shots")!.position.y).toBeLessThan(ordered.find((n) => n.metadata?.dramaBinding?.field === "videoPrompt")!.position.y);
});

test("segment reference cards reopen at their layout size and new references avoid saved siblings", () => {
    const initial = reconcile([]);
    const segmentFrame = initial.nodes.find((n) => n.type === CanvasNodeType.Frame && n.metadata?.dramaRef?.kind === "segment")!;
    const original = initial.nodes.find((n) => n.parentId === segmentFrame.id && n.type === CanvasNodeType.Image)!;
    const retained = { ...original, width: 320, height: 320 };
    const nodes = initial.nodes.map((node) => (node.id === original.id ? retained : node));
    const segment = detail.segments[0];
    const extra = { ...segment.request.references[0], castId: "", kind: "image" as const, label: "参考图2", resourceId: "upload" };
    const data = { ...detail, segments: [{ ...segment, request: { ...segment.request, references: [...segment.request.references, extra], firstFrameResourceId: "tail-image" } }] };
    const project = { projectId: "film", cast: [cast], details: [data], settings, media };
    const refreshed = reconcileDramaCanvas({ ...project, nodes }).nodes;
    const references = (list: CanvasNodeData[]) => list.filter((n) => n.parentId === segmentFrame.id && n.type === CanvasNodeType.Image);
    const overlaps = (a: CanvasNodeData, b: CanvasNodeData) => a.position.x < b.position.x + b.width && b.position.x < a.position.x + a.width && a.position.y < b.position.y + b.height && b.position.y < a.position.y + a.height;
    expect(refreshed.find((n) => n.id === original.id)).toMatchObject({ width: 320, height: 320, position: original.position });
    for (const added of references(refreshed).filter((n) => n.id !== original.id)) {
        expect(refreshed.some((other) => other.id !== added.id && other.parentId === added.parentId && overlaps(added, other))).toBe(false);
    }
    const arranged = reconcileDramaCanvas({ ...project, nodes: refreshed, arrangeSegments: true }).nodes;
    const cards = references(arranged);
    expect(cards).toHaveLength(3);
    for (const card of cards) {
        const loaded = { ...card, metadata: { ...card.metadata, naturalWidth: 2048, naturalHeight: 1024 } };
        expect(ensureMediaNodeMinimumSize(loaded)).toBe(loaded);
        expect(cards.some((other) => other.id !== card.id && overlaps(card, other))).toBe(false);
    }
    expect(cards.find((n) => n.id === original.id)).toMatchObject({ width: 160, height: 160 });
    const reopened = arranged.filter((n) => n.parentId === segmentFrame.id).map(ensureMediaNodeMinimumSize);
    for (const child of reopened) expect(reopened.some((other) => other.id !== child.id && overlaps(child, other))).toBe(false);
    const standalone = { ...original, parentId: undefined, metadata: {} };
    expect(ensureMediaNodeMinimumSize(standalone).width).toBe(320);
});

test("only real tail resources project a card and retiring a legacy slot preserves user work", () => {
    const segment = { ...detail.segments[0], index: 1, videoStatus: "draft" as const, videoResourceId: "", request: { ...detail.segments[0].request, firstFramePending: true } };
    const project = { projectId: "film", cast: [cast], details: [{ ...detail, segments: [segment] }], settings, media };
    const empty = reconcileDramaCanvas({ ...project, nodes: [], connections: [] });
    const frame = empty.nodes.find((n) => n.type === CanvasNodeType.Frame)!;
    const video = empty.nodes.find((n) => n.type === CanvasNodeType.Video)!;
    const key = "segment:seg:first-frame";
    const findTail = (nodes: CanvasNodeData[]) => nodes.find((n) => n.metadata?.dramaPresentationKey === key);
    expect(findTail(empty.nodes)).toBeUndefined();
    expect(segmentTailWait(segment)).toBe("等待第 1 段的尾帧");
    expect(segmentTailWait({ ...segment, index: 0 })).toBeUndefined();
    expect(segmentTailWait({ ...segment, request: { ...segment.request, firstFramePending: false } })).toBeUndefined();
    expect(segmentTailWait({ ...segment, videoStatus: "failed" })).toBeUndefined();
    const slot = { ...createCanvasNode(CanvasNodeType.Image, frame.position, { assetCategory: "material", status: "idle", dramaPresentationKey: key }), parentId: frame.id, title: "首帧 · 第 1 段尾帧" };
    const manual = { ...slot, id: "manual", metadata: {} };
    const annotated = { ...slot, id: "annotated", metadata: { ...slot.metadata, prompt: "手写备注" } };
    const linked = { ...slot, id: "linked" };
    const used = { ...slot, id: "used" };
    const storyboard = { ...createCanvasNode(CanvasNodeType.Script, frame.position, { storyboard: { rows: [], referenceNodeIds: [used.id] } }), id: "user-storyboard" };
    const edge = { ...empty.connections[0], id: "manual-link", fromNodeId: linked.id, toNodeId: manual.id };
    const links = [...empty.connections, edge];
    const nodes = [...empty.nodes, slot, manual, annotated, linked, used, storyboard];
    expect(dramaReferenceMap("film", nodes, [cast], project.details).references.has(slot.id)).toBe(false);
    const cleaned = reconcileDramaCanvas({ ...project, nodes, connections: links });
    expect(cleaned.nodes.map((n) => n.id)).toEqual(nodes.filter((n) => n.id !== slot.id).map((n) => n.id));
    expect(cleaned.nodes.find((n) => n.id === manual.id)).toBe(manual);
    expect(cleaned.nodes.find((n) => n.id === storyboard.id)).toBe(storyboard);
    expect(cleaned.nodes.find((n) => n.id === annotated.id)?.metadata).toMatchObject({ prompt: "手写备注" });
    const protectedImage = cleaned.nodes.find((n) => n.id === linked.id)!;
    expect(protectedImage).toMatchObject({ title: "图片", parentId: frame.id, position: linked.position, width: linked.width, height: linked.height, metadata: { manualSize: true } });
    expect(ensureMediaNodeMinimumSize(protectedImage)).toBe(protectedImage);
    expect(mergeDramaConnections(links, cleaned)).toEqual(links);
    expect(findTail(cleaned.nodes)).toBeUndefined();
    expect(reconcileDramaCanvas({ ...project, nodes: cleaned.nodes, connections: links }).nodes).toBe(cleaned.nodes);
    for (const asReference of [false, true]) {
        const ready = { ...segment, request: { ...segment.request, firstFramePending: false, firstFrameResourceId: "tail-resource", tailFrameAsReference: asReference } };
        const details = [{ ...detail, segments: [ready] }];
        const projected = reconcileDramaCanvas({ ...project, details, nodes: cleaned.nodes, connections: links });
        const tail = findTail(projected.nodes)!;
        expect(tail.title).toBe((asReference ? "开场参考" : "首帧") + " · 第 1 段尾帧");
        expect(tail.metadata?.storageKey).toBe("resource:tail-resource");
        expect(projected.connections.some((e) => e.fromNodeId === tail.id && e.toNodeId === video.id)).toBe(true);
        expect(projected.nodes.find((n) => n.id === video.id)?.metadata?.videoStartFrameNodeId).toBe(asReference ? undefined : tail.id);
        const merged = mergeDramaConnections(links, projected);
        const connected = merged.filter((link) => link.toNodeId === video.id);
        expect(connected.length).toBeGreaterThan(1);
        expect(connected[asReference ? 0 : connected.length - 1].fromNodeId).toBe(tail.id);
        expect(merged[links.indexOf(edge)]).toBe(edge);
        expect(mergeDramaConnections(merged, projected)).toBe(merged);
        expect(segmentTailWait(ready)).toBeUndefined();
        expect(dramaReferenceMap("film", projected.nodes, [cast], details).references.get(tail.id)?.tail).toBe(true);
        const reopened = reconcileDramaCanvas({ ...project, details, nodes: projected.nodes, connections: mergeDramaConnections(links, projected) });
        expect(findTail(reopened.nodes)?.id).toBe(tail.id);
        const retired = reconcileDramaCanvas({ ...project, nodes: reopened.nodes, connections: links });
        expect(findTail(retired.nodes)).toBeUndefined();
        expect(retired.nodes.find((n) => n.id === tail.id)?.metadata?.storageKey).toBe("resource:tail-resource");
    }
});

test("single segment arrangement keeps manual cards, encloses titles and restores its detached video", () => {
    const second = { ...detail.segments[0], id: "other-segment", index: 1 };
    const doc = reconcileDramaCanvas({ projectId: "film", nodes: [], cast: [cast], details: [{ ...detail, segments: [...detail.segments, second] }], settings, media });
    const frame = doc.nodes.find((n) => n.type === CanvasNodeType.Frame && n.metadata?.dramaRef?.id === "seg")!;
    const video = doc.nodes.find((n) => n.metadata?.dramaBinding?.field === "videoResourceId" && n.metadata.dramaBinding.id === "seg")!;
    const ref = doc.nodes.find((n) => n.parentId === frame.id && n.type === CanvasNodeType.Image)!;
    const note = { ...createCanvasNode(CanvasNodeType.Text, ref.position, { content: "保留手工批注" }), parentId: frame.id, width: 230, height: 170 };
    const nodes = [...doc.nodes.map((n) => (n.id === video.id ? { ...n, parentId: undefined, position: { x: 0, y: 0 } } : n.id === ref.id ? { ...n, width: 240, height: 310, metadata: { ...n.metadata, manualSize: true } } : n)), note];
    const result = arrangeDramaSegment(nodes, frame.id);
    const owner = result.find((n) => n.id === frame.id)!;
    const children = result.filter((n) => n.parentId === frame.id);
    expect(result.map((n) => n.id)).toEqual(nodes.map((n) => n.id));
    expect(children.find((n) => n.id === note.id)).toBe(note);
    expect(children.find((n) => n.id === ref.id)).toMatchObject({ width: 240, height: 310 });
    expect(children.find((n) => n.id === video.id)?.metadata).toBe(video.metadata);
    for (const child of children) {
        expect(child.position.x).toBeGreaterThanOrEqual(owner.position.x + 24);
        expect(child.position.y).toBeGreaterThanOrEqual(owner.position.y + 60);
        expect(child.position.x + child.width).toBeLessThanOrEqual(owner.position.x + owner.width - 24);
        expect(child.position.y + child.height).toBeLessThanOrEqual(owner.position.y + owner.height - 24);
        expect(
            children.some(
                (other) =>
                    other !== child &&
                    child.position.x < other.position.x + other.width &&
                    other.position.x < child.position.x + child.width &&
                    child.position.y < other.position.y + other.height + 24 &&
                    other.position.y < child.position.y + child.height + 24,
            ),
        ).toBe(false);
    }
    expect(arrangeDramaSegment(result, frame.id)).toBe(result);
    for (const node of nodes.filter((n) => n.id !== frame.id && n.parentId !== frame.id && n.id !== video.id)) expect(result.find((n) => n.id === node.id)).toBe(node);
    const collapsed = { ...owner, width: 240, height: 144, metadata: { ...owner.metadata, frame: { ...owner.metadata!.frame!, collapsed: true } } };
    const farther = { ...note, position: { x: owner.position.x + owner.width + 100, y: owner.position.y + owner.height } };
    const expanded = encloseDramaSegment([...result.filter((n) => n.id !== frame.id && n.id !== note.id), collapsed, farther], collapsed).find((n) => n.id === frame.id)!;
    expect(expanded).toMatchObject({ width: 240, height: 144, metadata: { frame: { collapsed: true } } });
    expect(expanded.metadata!.frame!.expandedWidth).toBeGreaterThan(owner.width);
});

test("episode asset directory includes prepared assets before shots and used looks by ID", () => {
    const assets = [cast, { ...cast, id: "look", parentId: "hero" }, { ...cast, id: "bag", kind: "prop" as const }];
    const beforeShots = { episode: { assetCastIdsJson: '["bag"]' }, shots: [], segments: [] } as unknown as DramaEpisodeDetail;
    expect([...dramaEpisodeCastIds(beforeShots, assets)]).toEqual(["bag"]);
    const afterShots = { ...beforeShots, shots: [{ ...detail.shots[0], castIdsJson: '["hero"]', lookCastIdsJson: '["look"]', propIdsJson: "[]" }] };
    expect([...dramaEpisodeCastIds(afterShots, assets)].sort()).toEqual(["bag", "hero", "look"]);
});

test("whole-work projection is stable and keeps layout and free notes", () => {
    const note = createCanvasNode(CanvasNodeType.Text, { x: -100, y: 30 }, { content: "我的笔记" });
    const first = reconcile([note]);
    const moved = first.nodes.map((node) => ({ ...node, position: { x: node.position.x + 12, y: node.position.y + 9 } }));
    const next = reconcile(moved);
    expect(next.nodes).toEqual(moved);
    expect(next.connections).toEqual(first.connections);
    expect(new Set(next.nodes.map((node) => node.id)).size).toBe(next.nodes.length);
    expect(next.nodes.filter(dramaBindingDirty)).toHaveLength(0);
});

test("server JSON key ordering does not create edits or replace unchanged canvas nodes", () => {
    const saved = JSON.parse(canonicalize(reconcile([]).nodes)) as CanvasNodeData[];
    expect(saved.filter(dramaBindingDirty)).toHaveLength(0);
    const refreshed = reconcile(saved);
    expect(refreshed.nodes).toBe(saved);
    expect(refreshed.nodes.every((node, index) => node === saved[index])).toBe(true);
    const script = saved.find((node) => node.metadata?.dramaBinding?.kind === "shots")!;
    const edited = structuredClone(script);
    edited.metadata!.storyboard!.rows[0].dialogue = "新的台词";
    expect(dramaBindingDirty(edited)).toBe(true);
});

test("remote media edits update the same object while legacy field drafts survive as notes", () => {
    const original = reconcile([]).nodes;
    const image = original.find((item) => item.metadata?.dramaBinding?.field === "imageResourceId")!;
    const node = createCanvasNode(CanvasNodeType.Text, { x: 88, y: 99 }, { content: "我改成红衣", dramaBinding: { projectId: "film", kind: "cast", id: "hero", field: "appearance", revision: 2, baseline: "蓝衣" } });
    const dirty = [...original, node];
    const conflict = reconcile(dirty, { revision: 3, appearance: "他改成白衣" }).nodes.find((item) => item.id === node.id)!;
    expect(conflict.metadata?.content).toBe("我改成红衣");
    expect(conflict.metadata?.dramaBinding).toBeUndefined();
    expect(conflict.position).toEqual(node.position);
    const updated = reconcile(original, { revision: 3, imageResourceId: "new-portrait" }).nodes;
    expect(updated.find((item) => item.id === image.id)?.metadata?.storageKey).toBe("resource:new-portrait");
    expect(reconcile(updated).nodes.find((item) => item.id === image.id)?.metadata?.storageKey).toBe("resource:new-portrait");
    const retired = reconcileDramaCanvas({ projectId: "film", nodes: dirty, cast: [], details: [], episodeIds: [], settings, media }).nodes;
    expect(retired.some((item) => item.metadata?.dramaBinding)).toBe(false);
    expect(retired.find((item) => item.id === node.id)?.metadata?.content).toBe("我改成红衣");
    const copied = reconcile([...original, { ...node, id: "copy" }]).nodes.find((item) => item.id === "copy")!;
    expect(copied.metadata?.dramaBinding).toBeUndefined();
    expect(copied.metadata?.dramaRef).toBeUndefined();
});

test("segment composer edits its canonical prompt, and resource-only asset versions stay selectable", () => {
    const nodes = reconcile([]).nodes;
    const video = nodes.find((item) => item.metadata?.dramaBinding?.field === "videoResourceId")!;
    const edited = updateDramaMediaPrompt(nodes, video.id, "新视频提示词");
    expect(edited.find((item) => item.metadata?.dramaBinding?.field === "videoPrompt")?.metadata?.content).toBe("新视频提示词");
    const current = reconcile(edited).nodes.find((item) => item.id === video.id)!;
    expect(current.metadata?.composerContent).toBe("新视频提示词");
    const versions = dramaTakeVersions(
        [
            { id: "a", version: 1, resourceId: "old", source: "upload" },
            { id: "b", version: 2, resourceId: "portrait", source: "generate" },
        ] as DramaTake[],
        "portrait",
        media,
        "image",
    );
    expect(versions.mediaVersions).toHaveLength(2);
    expect(versions.currentMediaVersionId).toBe("drama-take-b");
});

test("Agent selection follows the selected business object and cannot interject into another episode", () => {
    const nodes = reconcile([]).nodes;
    const script = nodes.find((item) => item.metadata?.dramaBinding?.kind === "shots")!;
    const page = dramaCanvasAgentContext("film", nodes, [script.id]);
    expect(page).toEqual({ kind: "drama", projectId: "film", view: "board", episodeId: "ep", segmentId: "seg" });
    const ctx = { run: { status: "running", canvasId: "", pageContext: page }, connected: true, stopping: false, canvasBusy: false, requestPending: false } as const;
    expect(agentOutboxInterjectBlocker({ text: "继续", status: "queued", pageContext: page }, ctx)).toBeNull();
    expect(agentOutboxInterjectBlocker({ text: "继续", status: "queued", pageContext: { ...page, episodeId: "other" } }, ctx)).toContain("下一轮");
});

test("one next action follows assets, prompts, videos and export without approvals", () => {
    const ready = { ready: true, readyCount: 1, total: 1, missing: [] };
    const incomplete = { ...ready, ready: false, readyCount: 0 };
    expect(episodeConsoleReadiness(ready, undefined)).toBeUndefined();
    expect(episodeConsoleReadiness(incomplete, ready)).toBe(incomplete);
    expect(episodeConsoleReadiness(ready, incomplete)).toBe(incomplete);
    expect(episodeConsoleReadiness(ready, ready)).toBe(ready);
    const row = { stage: "review", assetReadiness: { ready: false, missing: [] }, nextAction: { action: "prepare_assets" }, stats: { segments: 2, promptReady: 2, videoReady: 0 } } as unknown as DramaEpisodeRow;
    expect(dramaProductionStep(row).label).toBe("补齐本集资产");
    row.nextAction.action = "storyboards";
    expect(dramaProductionStep(row).label).toBe("补齐本集提示词");
    expect(dramaProductionStep(row, false).edit).toBe("prompt");
    row.stats.segments = 0;
    expect(dramaProductionStep(row).label).toBe("生成分镜与提示词");
    expect(dramaProductionStep(row, false).edit).toBe("table");
    row.nextAction.action = "wait";
    expect(dramaProductionStep(row).panel).toBe("jobs");
    row.nextAction.action = "release_media";
    expect(dramaProductionStep(row).label).toBe("生成本集视频");
    row.nextAction.action = "edit_final";
    expect(dramaProductionStep(row).label).toBe("剪辑与导出");
    expect(dramaProductionStep({ ...row, finalResourceId: "ready", finalStale: false }).label).toBe("查看成片");
    expect(dramaProductionStep({ ...row, finalResourceId: "ready", finalStale: true }).label).toBe("剪辑与导出");
});
