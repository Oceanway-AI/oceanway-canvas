import { createCanvasNode } from "./canvas-project-domain";
import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { compareDramaLooks } from "@/lib/drama/segment-looks";
import { findAvailableGenerationGroupPosition } from "./canvas-generation-layout";
import { canonicalize } from "json-canonicalize";
import { reconcileDramaAssetCards } from "./drama-asset-card";
import { arrangeDramaSegment, encloseDramaSegment } from "./drama-segment-layout";
import { isDramaSegmentReference } from "./drama-reference-map";
import { buildDramaCastNode, buildDramaSegmentGroup, dramaPlacement, dramaSegmentPrompt, placeDramaGroup, type DramaProjectionMedia } from "./drama-canvas-projection";
import { recordReplacedMediaVersion } from "./canvas-media-versions";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type CanvasConnection } from "@/types/canvas";
import type { DramaCast, DramaChapter, DramaEpisodeDetail, DramaSettings, DramaTake } from "@/services/api/drama";

export type DramaBinding = NonNullable<CanvasNodeMetadata["dramaBinding"]>;
export function updateDramaMediaPrompt(nodes: CanvasNodeData[], mediaId: string, value: string) {
    const binding = nodes.find((node) => node.id === mediaId)?.metadata?.dramaBinding;
    if (!binding?.field.endsWith("ResourceId")) return nodes;
    const field = binding.kind === "cast" ? "imagePrompt" : "videoPrompt";
    return nodes.map((node) => (node.metadata?.dramaBinding?.id === binding.id && node.metadata.dramaBinding.field === field ? { ...node, metadata: { ...node.metadata, content: value } } : node));
}
export function dramaCanvasAgentContext(projectId: string, nodes: CanvasNodeData[], selectedIds: string[]): import("@/lib/agent-page-context").DramaAgentPageContext {
    const context: import("@/lib/agent-page-context").DramaAgentPageContext = { kind: "drama", projectId, view: "board" };
    if (selectedIds.length !== 1) return context;
    const node = nodes.find((item) => item.id === selectedIds[0]);
    const card = node?.metadata?.dramaAssetCard;
    if (card?.projectId === projectId) context.castId = card.selectedCastId;
    const binding = node?.metadata?.dramaBinding;
    const parent = nodes.find((item) => item.id === node?.parentId)?.metadata?.dramaRef;
    const ref = node?.metadata?.dramaRef || parent;
    const episodeId = binding?.episodeId || ref?.episodeId || parent?.episodeId;
    if (parent?.kind === "segment" && parent.projectId === projectId) context.segmentId = parent.id;
    if (episodeId) context.episodeId = episodeId;
    if (binding?.kind === "cast") context.castId = binding.id;
    else if (ref?.kind === "cast") context.castId = ref.id;
    if (episodeId && (binding?.kind === "segment" || binding?.kind === "shots")) context.segmentId = binding.id;
    else if (episodeId && ref?.kind === "segment") context.segmentId = ref.id;
    return context;
}
export function dramaBindingValue(node: CanvasNodeData) {
    if (node.metadata?.dramaBinding?.field.endsWith("ResourceId")) return node.metadata.storageKey?.replace(/^resource:/, "") || "";
    return node.metadata?.dramaBinding?.kind === "shots" ? JSON.stringify(node.metadata.storyboard?.rows || []) : String(node.metadata?.content || "");
}
export function dramaBindingDirty(node: CanvasNodeData) {
    const binding = node.metadata?.dramaBinding;
    if (binding?.field.endsWith("ResourceId") && node.metadata?.status === "loading") return false;
    if (binding?.kind === "shots") {
        // The API orders JSON object keys; a reordered row is not a user edit.
        try {
            return canonicalize(node.metadata?.storyboard?.rows || []) !== canonicalize(JSON.parse(binding.baseline));
        } catch {
            return true;
        }
    }
    return Boolean(binding && dramaBindingValue(node) !== binding.baseline);
}
function objectKey(node: CanvasNodeData, all: CanvasNodeData[], referenceOnly = false) {
    const binding = node.metadata?.dramaBinding;
    if (binding && !referenceOnly) return `binding:${binding.kind}:${binding.id}:${binding.field}`;
    const presentation = node.metadata?.dramaPresentationKey;
    if (presentation && presentation.includes(":reference:") && node.metadata?.storageKey) return presentation.split(":reference:")[0] + ":image:" + node.metadata.storageKey;
    if (presentation) return presentation;
    const ref = node.metadata?.dramaRef;
    if (!ref) return "";
    const parent = all.find((item) => item.id === node.parentId)?.metadata?.dramaRef;
    return `${node.type}:${ref.kind}:${ref.id}:${parent?.id || ""}`;
}
function boundText(binding: Omit<DramaBinding, "baseline">, title: string, value: string) {
    const node = createCanvasNode(CanvasNodeType.Text, { x: 0, y: 0 }, { content: value, dramaBinding: { ...binding, baseline: value } });
    return { ...node, title, width: 360, height: binding.field === "sourceText" ? 480 : 220 };
}

export function mergeDramaConnections(current: CanvasConnection[], result: ReturnType<typeof reconcileDramaCanvas>) {
    const live = new Set(result.nodes.map((node) => node.id));
    const wanted = new Set(result.connections.map((edge) => edge.id));
    const kept = current.filter((edge) => live.has(edge.fromNodeId) && live.has(edge.toNodeId) && !(result.videoTargets.has(edge.toNodeId) && edge.id === "drama-link:" + edge.fromNodeId + ":" + edge.toNodeId && !wanted.has(edge.id)));
    const endpoints = new Set(kept.map((edge) => edge.fromNodeId + ":" + edge.toNodeId));
    const added = result.connections.filter((edge) => !endpoints.has(edge.fromNodeId + ":" + edge.toNodeId));
    // The projector owns only its own links. Reorder those slots in place when
    // an opening reference arrives later, preserving hand-wired edges and ids.
    const merged = [...kept, ...added];
    const rank = new Map(result.connections.map((edge, i) => [edge.id, i]));
    const order = merged.filter((edge) => rank.has(edge.id)).sort((a, b) => rank.get(a.id)! - rank.get(b.id)!);
    let index = 0;
    const ordered = merged.map((edge) => (rank.has(edge.id) ? order[index++] : edge));
    return ordered.length === current.length && ordered.every((edge, i) => edge === current[i]) ? current : ordered;
}

/** Only the old projector emitted this combination of owner, title and empty metadata. */
function unusedTailPlaceholders(projectId: string, nodes: CanvasNodeData[], connections: readonly CanvasConnection[] | undefined, details: DramaEpisodeDetail[]) {
    const unused = new Set<string>();
    if (!connections || !details.length) return unused;
    const frames = new Map(nodes.filter((node) => node.type === CanvasNodeType.Frame && node.metadata?.dramaRef?.kind === "segment" && node.metadata.dramaRef.projectId === projectId).map((node) => [node.id, node.metadata!.dramaRef!]));
    const segments = new Map(details.flatMap((detail) => detail.segments.map((segment) => [segment.id, { segment, episodeId: detail.episode.id }] as const)));
    for (const node of nodes) {
        const meta = node.metadata;
        if (node.type !== CanvasNodeType.Image || !node.parentId || !meta?.dramaPresentationKey?.endsWith(":first-frame")) continue;
        const owner = frames.get(node.parentId);
        const location = owner && segments.get(owner.id);
        if (!location || location.episodeId !== owner.episodeId || location.segment.request.firstFrameResourceId) continue;
        if (meta.dramaPresentationKey !== `segment:${owner.id}:first-frame` || node.title !== `首帧 · 第 ${location.segment.index} 段尾帧`) continue;
        if (meta.status === "idle" && meta.assetCategory === "material" && !meta.content && Object.keys(meta).every((key) => ["status", "content", "assetCategory", "dramaPresentationKey"].includes(key))) unused.add(node.id);
    }
    if (!unused.size) return unused;
    // Node references can also live inside storyboard rows, media versions and plugin metadata.
    function keepReferences(value: unknown) {
        if (typeof value === "string") unused.delete(value);
        else if (value && typeof value === "object") Object.values(value).forEach(keepReferences);
    }
    for (const edge of connections) {
        unused.delete(edge.fromNodeId);
        unused.delete(edge.toNodeId);
    }
    for (const node of nodes) {
        if (node.parentId) unused.delete(node.parentId);
        keepReferences(node.metadata);
    }
    return unused;
}

/** 只协调业务内容与新对象；原节点 ID、布局、尺寸、手工节点及未保存编辑保持。 */
export function reconcileDramaCanvas(input: {
    projectId: string;
    nodes: CanvasNodeData[];
    connections?: readonly CanvasConnection[];
    cast: DramaCast[];
    details: DramaEpisodeDetail[];
    chapters?: DramaChapter[];
    settings: DramaSettings;
    media: DramaProjectionMedia;
    takesByObject?: Map<string, DramaTake[]>;
    arrangeSegments?: boolean;
    episodeIds?: readonly string[];
    chapterIds?: readonly string[];
}) {
    const castIds = new Set(input.cast.map((cast) => cast.id));
    const details = new Map(input.details.map((detail) => [detail.episode.id, detail]));
    const removed = new Set(
        input.nodes
            .filter((node) => {
                const binding = node.metadata?.dramaBinding;
                const ref = node.metadata?.dramaRef;
                if (binding?.projectId === input.projectId) {
                    if (binding.kind === "cast") return !castIds.has(binding.id);
                    if (binding.kind === "chapter") return input.chapterIds !== undefined && !input.chapterIds.includes(binding.id);
                    if (binding.episodeId && input.episodeIds && !input.episodeIds.includes(binding.episodeId)) return true;
                    if (binding.kind === "shots" || binding.kind === "segment") {
                        const detail = details.get(binding.episodeId || "");
                        return detail !== undefined && !detail.segments.some((segment) => segment.id === binding.id);
                    }
                }
                if (node.type === CanvasNodeType.Frame && ref?.projectId === input.projectId && ref.kind === "segment") {
                    const detail = details.get(ref.episodeId || "");
                    return Boolean(ref.episodeId && input.episodeIds && !input.episodeIds.includes(ref.episodeId)) || (detail !== undefined && !detail.segments.some((segment) => segment.id === ref.id));
                }
                return false;
            })
            .map((node) => node.id),
    );
    // Only authoritative removals retire bindings; unsaved text and free notes remain editable drafts.
    const unusedTails = unusedTailPlaceholders(input.projectId, input.nodes, input.connections, input.details);
    const retained = input.nodes.flatMap<CanvasNodeData>((node) => {
        if (unusedTails.has(node.id)) return [];
        if (removed.has(node.id)) {
            if (!dramaBindingDirty(node)) return [];
            const { dramaBinding: _binding, dramaRef: _ref, dramaPresentationKey: _key, ...metadata } = node.metadata!;
            return [{ ...node, parentId: undefined, title: `${node.title || "内容"} · 未保存草稿`, metadata }];
        }
        return [node.parentId && removed.has(node.parentId) ? { ...node, parentId: undefined } : node];
    });
    const bound = new Set<string>();
    let working: CanvasNodeData[] = retained.map((node) => {
        if (!node.metadata?.dramaBinding) return node;
        const key = objectKey(node, input.nodes);
        if (!bound.has(key)) {
            bound.add(key);
            return node;
        }
        const { dramaBinding: _binding, dramaRef: _ref, dramaPresentationKey: _key, ...metadata } = node.metadata;
        return { ...node, title: `${node.title || "内容"} · 副本`, metadata };
    });
    const connections: CanvasConnection[] = [];
    const castById = new Map(input.cast.map((cast) => [cast.id, cast]));
    const applyGroup = (drafts: CanvasNodeData[], edges: CanvasConnection[] = []) => {
        const existing = new Map(working.map((node) => [objectKey(node, working), node]).filter(([key]) => key) as Array<[string, CanvasNodeData]>);
        const priorFor = (node: CanvasNodeData) =>
            existing.get(objectKey(node, drafts)) ||
            (node.metadata?.dramaBinding && node.metadata.dramaRef
                ? working.find(
                      (prior) =>
                          !prior.metadata?.dramaBinding &&
                          objectKey(prior, working, true) === objectKey(node, drafts, true) &&
                          dramaBindingValue({ ...prior, metadata: { ...prior.metadata, dramaBinding: node.metadata!.dramaBinding } }) === (prior.metadata?.dramaRef?.baseResourceId || ""),
                  )
                : undefined);
        const ids = new Map(drafts.map((node) => [node.id, priorFor(node)?.id || node.id]));
        const changed = new Map<string, CanvasNodeData>();
        const added: CanvasNodeData[] = [];
        for (const draft of drafts) {
            const prior = priorFor(draft);
            const next = {
                ...draft,
                id: ids.get(draft.id)!,
                ...(draft.parentId ? { parentId: ids.get(draft.parentId) || draft.parentId } : {}),
                metadata: { ...draft.metadata, ...(draft.metadata?.videoStartFrameNodeId ? { videoStartFrameNodeId: ids.get(draft.metadata.videoStartFrameNodeId) || draft.metadata.videoStartFrameNodeId } : {}) },
            };
            if (!prior) {
                if (!input.arrangeSegments && next.parentId && working.some((node) => node.id === next.parentId)) {
                    const siblings = [...working, ...added].filter((node) => node.parentId === next.parentId);
                    next.position = findAvailableGenerationGroupPosition(siblings, next.position, next);
                }
                added.push(next);
                continue;
            }
            const promptDraft = next.metadata.dramaBinding?.field.endsWith("ResourceId")
                ? working.find((node) => node.metadata?.dramaBinding?.id === next.metadata.dramaBinding?.id && ["imagePrompt", "videoPrompt"].includes(node.metadata?.dramaBinding?.field || "") && dramaBindingDirty(node))
                : undefined;
            if (promptDraft) next.metadata = { ...next.metadata, prompt: String(promptDraft.metadata?.content || ""), composerContent: String(promptDraft.metadata?.content || "") };
            if (prior.metadata?.dramaBinding && next.metadata.dramaBinding && next.metadata.dramaBinding.revision < prior.metadata.dramaBinding.revision) continue;
            if (prior.metadata?.status === "loading") continue;
            if (dramaBindingDirty(prior)) {
                if (prior.metadata?.dramaBinding?.baseline === next.metadata.dramaBinding?.baseline && prior.metadata?.dramaBinding?.revision !== next.metadata.dramaBinding?.revision)
                    changed.set(prior.id, { ...prior, metadata: { ...prior.metadata, dramaBinding: next.metadata.dramaBinding } });
                continue;
            }
            // 尚未选为业务当前版本的画布媒体保留，不能在后台刷新时覆盖用户的生成结果。
            const oldResource = prior.metadata?.storageKey?.replace(/^resource:/, "");
            const base = prior.metadata?.dramaRef?.baseResourceId;
            if (!prior.metadata?.dramaBinding && base && oldResource && oldResource !== base) continue;
            let merged: CanvasNodeData = {
                ...prior,
                type: next.type,
                title: prior.metadata?.manualTitle ? prior.title : next.title,
                metadata: { ...prior.metadata, ...next.metadata, ...(prior.metadata?.frame ? { frame: prior.metadata.frame } : {}) },
            };
            if (
                prior.metadata?.storageKey &&
                prior.metadata.storageKey !== next.metadata?.storageKey &&
                !isDramaSegmentReference(
                    draft,
                    drafts.find((n) => n.id === draft.parentId),
                )
            )
                merged = recordReplacedMediaVersion(prior, merged, "generate");
            if (canonicalize(merged) !== canonicalize(prior)) changed.set(prior.id, merged);
        }
        if (changed.size || added.length) working = [...working.map((node) => changed.get(node.id) || node), ...added];
        for (const edge of edges) {
            const fromNodeId = ids.get(edge.fromNodeId)!,
                toNodeId = ids.get(edge.toNodeId)!;
            connections.push({ ...edge, id: `drama-link:${fromNodeId}:${toNodeId}`, fromNodeId, toNodeId });
        }
        return added.length > 0;
    };
    for (const cast of [...input.cast].sort((a, b) => compareDramaLooks(a, b, castById))) {
        const image = buildDramaCastNode({ projectId: input.projectId, cast, takes: input.takesByObject?.get(cast.id), media: input.media, ratio: input.settings.assets?.characterRatio, topLeft: { x: 0, y: 0 } });
        const base =
            cast.parentId &&
            working
                .filter((node) => {
                    const binding = node.metadata?.dramaBinding;
                    if (binding?.field !== "imageResourceId" || binding.id === cast.id) return false;
                    const member = castById.get(binding.id);
                    return member && (member.parentId || member.id) === cast.parentId;
                })
                .sort((a, b) => b.position.x + b.width - a.position.x - a.width)[0];
        image.position = base
            ? findAvailableGenerationGroupPosition(
                  working.filter((node) => !node.id.startsWith("drama-section:")),
                  { x: base.position.x + base.width + 48, y: base.position.y },
                  image,
              )
            : dramaPlacement(working, image, { kind: "cast" });
        applyGroup([image]);
    }
    working = reconcileDramaAssetCards(input.projectId, working, input.cast, input.connections);
    for (const detail of input.details) {
        const title = boundText({ projectId: input.projectId, kind: "episode", id: detail.episode.id, episodeId: detail.episode.id, field: "title", revision: detail.episode.revision }, `第 ${detail.episode.number} 集 · 集名`, detail.episode.title);
        title.position = dramaPlacement(working, title, { kind: "segment", episodeId: detail.episode.id });
        applyGroup([title]);
        for (const segment of detail.segments) {
            const group = buildDramaSegmentGroup({ projectId: input.projectId, episode: detail.episode, segment, takes: input.takesByObject?.get(segment.id), shots: detail.shots, castById, aspectRatio: input.settings.aspectRatio, media: input.media });
            const oldFrame = working.find((node) => node.type === CanvasNodeType.Frame && node.metadata?.dramaRef?.id === segment.id);
            // 原投送中未被编辑的提示词直接接管；改过的快照作为手工草稿保留。
            if (oldFrame) {
                // Only retire a managed reference when this segment's authoritative selection is loaded.
                const currentRefs = new Set(group.nodes.filter((node) => node.type === CanvasNodeType.Image).map((node) => objectKey(node, group.nodes)));
                const oldRefs = working.filter((node) => node.parentId === oldFrame.id && node.type === CanvasNodeType.Image && node.metadata?.dramaRef?.kind === "cast");
                const oldCastIds = new Set(oldRefs.map((node) => node.metadata!.dramaRef!.id));
                const newCastIds = new Set(segment.request.references.map((ref) => ref.castId).filter(Boolean));
                const removedRefs = oldRefs.filter((node) => !newCastIds.has(node.metadata!.dramaRef!.id));
                const addedCastIds = [...newCastIds].filter((id) => !oldCastIds.has(id));
                working = working.flatMap<CanvasNodeData>((node) => {
                    if (node.parentId !== oldFrame.id || node.type !== CanvasNodeType.Image || node.metadata?.dramaBinding) return [node];
                    const meta = node.metadata;
                    if (!meta || (meta.dramaRef?.kind !== "cast" && !meta.dramaPresentationKey?.startsWith("segment:" + segment.id + ":")) || currentRefs.has(objectKey(node, working))) return [node];
                    const manuallyLinked = input.connections?.some((edge) => (edge.fromNodeId === node.id || edge.toNodeId === node.id) && edge.id !== "drama-link:" + edge.fromNodeId + ":" + edge.toNodeId);
                    if (!manuallyLinked && !meta.manualTitle && !meta.taskId && !meta.prompt && removedRefs.length === 1 && addedCastIds.length === 1 && meta.dramaRef?.kind === "cast") {
                        const old = castById.get(meta.dramaRef.id),
                            next = castById.get(addedCastIds[0]);
                        if (old?.kind === "character" && next?.kind === "character" && (old.parentId || old.id) === (next.parentId || next.id)) return [{ ...node, metadata: { ...meta, dramaRef: { ...meta.dramaRef, id: next.id } } }];
                    }
                    // Preserve the old node and all user links as a free snapshot if it cannot be rebound unambiguously.
                    const { dramaRef: _ref, dramaPresentationKey: _key, ...metadata } = meta;
                    if (_key === `segment:${segment.id}:first-frame`) {
                        const wasEmptySlot = !meta.storageKey && !meta.content && !meta.assetId && !meta.manualTitle && node.title === `首帧 · 第 ${segment.index} 段尾帧`;
                        return [{ ...node, title: wasEmptySlot ? NODE_DEFAULT_SIZE[CanvasNodeType.Image].title : node.title, metadata: { ...metadata, manualSize: true } }];
                    }
                    return [{ ...node, metadata }];
                });
                working = working.map((node) => {
                    if (node.parentId !== oldFrame.id || node.metadata?.dramaBinding) return node;
                    const fresh = group.nodes.find((item) => item.type === node.type && item.metadata?.dramaBinding);
                    if (!fresh) return node;
                    const same = node.type === CanvasNodeType.Text ? node.metadata?.content === dramaSegmentPrompt(segment) : JSON.stringify(node.metadata?.storyboard?.rows) === fresh.metadata?.dramaBinding?.baseline;
                    return same ? { ...node, metadata: { ...node.metadata, ...fresh.metadata } } : node;
                });
            }
            const placed = placeDramaGroup(group.nodes, oldFrame?.position || dramaPlacement(working, group.size, { kind: "segment", episodeId: detail.episode.id }));
            const added = applyGroup(placed, group.connections);
            if (oldFrame && (added || input.arrangeSegments)) {
                const frame = working.find((node) => node.id === oldFrame.id)!;
                working = input.arrangeSegments ? arrangeDramaSegment(working, frame.id, segment.request.references) : encloseDramaSegment(working, frame);
            }
        }
    }
    for (const chapter of input.chapters || []) {
        const node = boundText({ projectId: input.projectId, kind: "chapter", id: chapter.id, field: "sourceText", revision: chapter.revision }, `原文 · ${chapter.title}`, chapter.sourceText);
        node.position = dramaPlacement(working, node, { kind: "cast" });
        applyGroup([node]);
    }
    const loaded = new Set(input.details.flatMap((detail) => detail.segments.map((segment) => segment.id)));
    const videoTargets = new Set(working.filter((node) => node.metadata?.dramaBinding?.field === "videoResourceId" && loaded.has(node.metadata.dramaBinding.id)).map((node) => node.id));
    return { nodes: working.length === input.nodes.length && working.every((node, index) => node === input.nodes[index]) ? input.nodes : working, connections, videoTargets };
}
