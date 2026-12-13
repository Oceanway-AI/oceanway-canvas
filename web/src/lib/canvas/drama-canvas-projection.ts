import { nanoid } from "nanoid";

import { createCanvasNode, createStoryboardRow } from "@/lib/canvas/canvas-project-domain";
import { arrangeDramaSegment } from "./drama-segment-layout";
import { findAvailableGenerationGroupPosition } from "@/lib/canvas/canvas-generation-layout";
import { fitNodeSize } from "@/lib/canvas/canvas-node-size";
import { createDefaultTracks, DEFAULT_VIDEO_TRACK_ID } from "@/lib/timeline/timeline-tracks";
import { DRAMA_CAST_KIND_LABEL, dramaCastDisplayName } from "@/lib/drama/drama-format";
import type { DramaCast, DramaCastKind, DramaEpisode, DramaSegment, DramaShot, DramaTake } from "@/services/api/drama";
import { CanvasNodeType, type CanvasConnection, type CanvasDramaRef, type CanvasMediaVersion, type CanvasNodeData, type CanvasVideoEditOperation, type Position, type StoryboardColumn, type StoryboardRow } from "@/types/canvas";
import type { TimelineClip, TimelineProject } from "@/types/timeline";

// 同一作品的画布呈现：纯函数将业务对象排成节点、连线与时间线。
// dramaRef 负责定位，dramaBinding 记录领域编辑的对象、字段和修订。

const DRAMA_CAST_ASSET_CATEGORY: Record<DramaCastKind, "character" | "prop" | "environment"> = { character: "character", prop: "prop", scene: "environment" };

/** 投送时每个对象最多带入的历史版本数；更早的版本仍在制作台的版本记录里。 */
export const DRAMA_TAKE_PROJECTION_LIMIT = 6;

const REF_SIZE = 160;
const CAST_WIDTH = 240;
const SEGMENT_STACK_GAP = 120;

export type DramaProjectionMedia = {
    /** 资源对应的素材记录；画布媒体节点必须带 assetId 才能保存。 */
    assetIdOf: (resourceId: string) => string | undefined;
    /** 资源文件地址；节点实际展示时按 storageKey 换取授权地址。 */
    urlOf: (resourceId: string) => string;
};

export function dramaCastAssetCategory(kind: DramaCastKind) {
    return DRAMA_CAST_ASSET_CATEGORY[kind];
}

function parseRatio(ratio: string | undefined, fallback: [number, number]): [number, number] {
    const [width, height] = (ratio || "").split(":").map(Number);
    return width > 0 && height > 0 ? [width, height] : fallback;
}

/** 按画幅给出最长边为 longest 的尺寸。 */
export function dramaMediaSize(aspectRatio: string | undefined, longest: number) {
    const [w, h] = parseRatio(aspectRatio, [9, 16]);
    return w >= h ? { width: longest, height: Math.round((longest * h) / w) } : { width: Math.round((longest * w) / h), height: longest };
}

function resourceKey(resourceId: string) {
    return `resource:${resourceId}`;
}

function translate(nodes: CanvasNodeData[], dx: number, dy: number) {
    return nodes.map((node) => ({ ...node, position: { x: node.position.x + dx, y: node.position.y + dy } }));
}

function bounds(nodes: CanvasNodeData[]) {
    if (!nodes.length) return null;
    return {
        left: Math.min(...nodes.map((node) => node.position.x)),
        top: Math.min(...nodes.map((node) => node.position.y)),
        right: Math.max(...nodes.map((node) => node.position.x + node.width)),
        bottom: Math.max(...nodes.map((node) => node.position.y + node.height)),
    };
}

function edge(fromNodeId: string, toNodeId: string): CanvasConnection {
    return { id: `conn-${nanoid()}`, fromNodeId, toNodeId };
}

function mediaNode(type: CanvasNodeType.Image | CanvasNodeType.Video, title: string, resourceId: string | undefined, media: DramaProjectionMedia, extra: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    const node = createCanvasNode(
        type,
        { x: 0, y: 0 },
        {
            ...extra,
            ...(resourceId ? { content: media.urlOf(resourceId), storageKey: resourceKey(resourceId), assetId: media.assetIdOf(resourceId), status: "success" as const } : { status: "idle" as const }),
        },
    );
    node.title = title;
    return node;
}

/** 历史版本映射为节点媒体版本：同一资源只保留最新一条，版本号沿用短剧的版本号。 */
export function dramaTakeVersions(takes: DramaTake[] | undefined, currentResourceId: string | undefined, media: DramaProjectionMedia, kind: "image" | "video"): Pick<NonNullable<CanvasNodeData["metadata"]>, "mediaVersions" | "currentMediaVersionId"> {
    const seen = new Set<string>();
    const usable = (takes || [])
        .filter((take) => {
            if (!take.resourceId || seen.has(take.resourceId)) return false;
            seen.add(take.resourceId);
            return true;
        })
        .slice(0, DRAMA_TAKE_PROJECTION_LIMIT);
    if (usable.length < 2) return {};
    const versions: CanvasMediaVersion[] = usable
        .map((take) => ({
            id: `drama-take-${take.id}`,
            number: take.version,
            createdAt: take.createdAt,
            source: take.source === "upload" ? ("upload" as const) : ("generate" as const),
            media: {
                content: media.urlOf(take.resourceId),
                storageKey: resourceKey(take.resourceId),
                assetId: media.assetIdOf(take.resourceId),
                ...(kind === "video" && take.durationMs ? { durationMs: take.durationMs } : {}),
            },
            ...(take.prompt ? { generation: { prompt: take.prompt } } : {}),
        }))
        .sort((left, right) => left.number - right.number);
    const current = versions.find((version) => version.media.storageKey === (currentResourceId ? resourceKey(currentResourceId) : ""));
    return { mediaVersions: versions, currentMediaVersionId: current?.id };
}

/** 节点自身或所在剧情段框上的短剧绑定。 */
export function dramaRefOf(node: CanvasNodeData | undefined, nodes: CanvasNodeData[]): CanvasDramaRef | undefined {
    if (!node) return undefined;
    if (node.metadata?.dramaRef) return node.metadata.dramaRef;
    const parent = node.parentId ? nodes.find((item) => item.id === node.parentId) : undefined;
    return parent?.metadata?.dramaRef;
}

/** 资产身份不取决于是否放入背板；分镜参考副本没有可编辑资产绑定。 */
export function isDramaCastAssetNode(node: CanvasNodeData) {
    return node.metadata?.dramaRef?.kind === "cast" && ((node.metadata.dramaBinding?.kind === "cast" && node.metadata.dramaBinding.field === "imageResourceId") || !node.parentId);
}

/** 设定节点：优先返回业务资产卡，不把剧情段参考副本当作编辑入口。 */
export function findDramaCastNode(nodes: CanvasNodeData[], castId: string) {
    const matches = nodes.filter((node) => node.metadata?.dramaRef?.kind === "cast" && node.metadata.dramaRef.id === castId);
    return matches.find(isDramaCastAssetNode) || matches[0];
}

export function findDramaSegmentFrame(nodes: CanvasNodeData[], segmentId: string) {
    return nodes.find((node) => node.type === CanvasNodeType.Frame && node.metadata?.dramaRef?.kind === "segment" && node.metadata.dramaRef.id === segmentId);
}

export function findDramaSegmentVideoNode(nodes: CanvasNodeData[], segmentId: string) {
    return nodes.find((node) => node.type === CanvasNodeType.Video && node.metadata?.dramaRef?.kind === "segment" && node.metadata.dramaRef.id === segmentId);
}

export function findDramaFinalNode(nodes: CanvasNodeData[], episodeId: string) {
    return nodes.find((node) => node.metadata?.dramaRef?.kind === "final" && node.metadata.dramaRef.id === episodeId);
}

/** 投送一个设定需要登记素材的资源：当前参考图与最近的历史版本。 */
export function dramaCastResourceIds(cast: DramaCast, takes?: DramaTake[]) {
    return unique([cast.imageResourceId, ...(takes || []).slice(0, DRAMA_TAKE_PROJECTION_LIMIT).map((take) => take.resourceId)]);
}

/** 投送成片需要登记素材的资源：当前成片与最近的历史成片。 */
export function dramaFinalResourceIds(episode: Pick<DramaEpisode, "finalResourceId">, takes?: DramaTake[]) {
    return unique([episode.finalResourceId, ...(takes || []).slice(0, DRAMA_TAKE_PROJECTION_LIMIT).map((take) => take.resourceId)]);
}

/** 剧情段投送时必须可用的资源：参考图编号与首帧决定了画布上的生成输入，缺一张就不能照原样投送。 */
export function dramaSegmentRequiredResourceIds(segment: DramaSegment) {
    return unique([...segment.request.references.filter((reference) => reference.sent).map((reference) => reference.resourceId), segment.request.firstFrameResourceId, segment.videoResourceId]);
}

/** 投送一个剧情段需要登记素材的资源：实际发送的参考图、首帧、当前视频与最近的历史版本。 */
export function dramaSegmentResourceIds(segment: DramaSegment, takes?: DramaTake[]) {
    return unique([...dramaSegmentRequiredResourceIds(segment), ...(takes || []).slice(0, DRAMA_TAKE_PROJECTION_LIMIT).map((take) => take.resourceId)]);
}

function unique(values: Array<string | undefined>) {
    return [...new Set(values.filter((value): value is string => Boolean(value)))];
}

/** 新内容的落点：同一集已有剧情段时接在其下方，否则放在现有内容右侧；再避开已有节点。 */
export function dramaPlacement(nodes: CanvasNodeData[], size: { width: number; height: number }, anchor: { kind: "cast" | "segment" | "final"; episodeId?: string }): Position {
    const topLevel = nodes.filter((node) => !node.parentId);
    const area = bounds(topLevel);
    let preferred: Position = area ? { x: area.right + 240, y: area.top } : { x: 0, y: 0 };
    if (anchor.kind === "cast") {
        const casts = topLevel.filter((node) => node.metadata?.dramaRef?.kind === "cast");
        const lastCast = casts.sort((left, right) => left.position.y + left.height - (right.position.y + right.height)).at(-1);
        preferred = lastCast ? { x: lastCast.position.x, y: lastCast.position.y + lastCast.height + 48 } : area ? { x: area.left - size.width - 240, y: area.top } : { x: 0, y: 0 };
    } else if (anchor.episodeId) {
        const sameEpisode = topLevel.filter((node) => node.metadata?.dramaRef?.episodeId === anchor.episodeId || (anchor.kind === "final" && node.metadata?.dramaRef?.kind === "final" && node.metadata.dramaRef.id === anchor.episodeId));
        const last = sameEpisode.sort((left, right) => left.position.y + left.height - (right.position.y + right.height)).at(-1);
        if (last) preferred = { x: last.position.x, y: last.position.y + last.height + SEGMENT_STACK_GAP };
    }
    return findAvailableGenerationGroupPosition(nodes, preferred, size);
}

/** 设定参考图节点：带外观描述作提示词，历史参考图作为节点版本，可直接在画布上重新生成或编辑。 */
export function buildDramaCastNode(input: { projectId: string; cast: DramaCast; ratio?: string; takes?: DramaTake[]; media: DramaProjectionMedia; topLeft: Position }): CanvasNodeData {
    const { cast, media } = input;
    const size = dramaMediaSize(input.ratio || "16:9", CAST_WIDTH * 1.3);
    const prompt = cast.imagePrompt || cast.appearance;
    const node = mediaNode(CanvasNodeType.Image, `${DRAMA_CAST_KIND_LABEL[cast.kind]} · ${dramaCastDisplayName(cast)}`, cast.imageResourceId, media, {
        prompt,
        composerContent: prompt,
        assetCategory: DRAMA_CAST_ASSET_CATEGORY[cast.kind],
        dramaRef: { projectId: input.projectId, kind: "cast", id: cast.id, baseResourceId: cast.imageResourceId || undefined },
        dramaBinding: { projectId: input.projectId, kind: "cast", id: cast.id, field: "imageResourceId", revision: cast.revision, baseline: cast.imageResourceId || "" },
        ...dramaTakeVersions(input.takes, cast.imageResourceId, media, "image"),
    });
    const native =
        cast.kind === "character" && cast.assetId
            ? {
                  workflowKind: "character" as const,
                  characterAssetId: cast.assetId,
                  characterVersionId: cast.assetVersionId,
                  characterVersionPolicy: "current" as const,
                  characterName: dramaCastDisplayName(cast),
                  characterDefinition: cast.assetDefinition,
                  characterPrompt: [cast.description, cast.appearance, cast.imagePrompt].filter(Boolean).join("\n"),
                  characterCoverUrl: cast.imageResourceId ? `/api/resources/${cast.imageResourceId}/file` : undefined,
                  characterVisualStatus: cast.imageResourceId ? "ready" : "missing",
                  characterVoiceStatus: cast.voiceProfileId ? "ready" : "missing",
                  characterVoiceInstructions: cast.voiceInstructions,
              }
            : {};
    return {
        ...node,
        type: native.workflowKind ? CanvasNodeType.Text : CanvasNodeType.Image,
        position: input.topLeft,
        width: size.width,
        height: size.height,
        metadata: { ...node.metadata, ...native, ...(cast.kind !== "character" && cast.assetId ? { assetId: cast.assetId } : {}) },
    };
}

const SEGMENT_SCRIPT_COLUMNS: StoryboardColumn[] = ["shotNumber", "durationSeconds", "plotDescription", "dialogue", "shotSize", "camera", "videoMotionPrompt"];

export function dramaShotRow(shot: DramaShot, index: number, castById: Map<string, DramaCast>): StoryboardRow {
    const castIds = parseIds(shot.castIdsJson);
    return createStoryboardRow(index + 1, {
        id: `drama-shot:${shot.id}`,
        durationSeconds: Math.max(1, Math.round(shot.durationMs / 1000)),
        plotDescription: shot.action || shot.imagePrompt,
        dialogue: shot.dialogue ? `${shot.speaker || "旁白"}：${shot.dialogue}` : "",
        characters: castIds
            .map((id) => castById.get(id))
            .filter((cast): cast is DramaCast => Boolean(cast))
            .map((cast) => ({ characterName: cast.name })),
        shotSize: shot.shotSize,
        camera: shot.camera,
        imageGenerationPrompt: shot.imagePrompt,
        videoMotionPrompt: shot.videoPrompt,
    });
}

function parseIds(raw: string | undefined) {
    try {
        const value: unknown = JSON.parse(raw || "[]");
        return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];
    } catch {
        return [];
    }
}

const SEGMENT_OPERATION: Record<string, CanvasVideoEditOperation> = { image_to_video: "image_to_video", reference_to_video: "reference_to_video", text_to_video: "text_to_video" };

/** 剧情段的完整发送提示词：系统追加的参考图说明在前，正文在后。 */
export function dramaSegmentPrompt(segment: DramaSegment) {
    return [segment.request.header, segment.videoPrompt]
        .map((part) => part?.trim())
        .filter(Boolean)
        .join("\n\n");
}

/**
 * 剧情段框：参考图（按“参考图N”顺序连到视频）、首帧（上一段尾帧）、当前视频与历史版本、本段镜头表，
 * 以及只读的短剧提示词副本。视频节点自带完整提示词，可直接在画布上换首尾帧、延长或重新生成后采用回短剧。
 */
export function buildDramaSegmentGroup(input: {
    projectId: string;
    episode: Pick<DramaEpisode, "id" | "number"> & Partial<Pick<DramaEpisode, "revision">>;
    segment: DramaSegment;
    shots: DramaShot[];
    castById: Map<string, DramaCast>;
    aspectRatio: string;
    takes?: DramaTake[];
    media: DramaProjectionMedia;
}) {
    const { segment, media } = input;
    const ref: CanvasDramaRef = { projectId: input.projectId, kind: "segment", id: segment.id, episodeId: input.episode.id, segmentIndex: segment.index, baseResourceId: segment.videoResourceId || undefined };
    const segmentShots = input.shots.filter((shot) => shot.segmentIndex === segment.index);
    const children: CanvasNodeData[] = [];
    const connections: CanvasConnection[] = [];

    const promptNode = createCanvasNode(
        CanvasNodeType.Text,
        { x: 0, y: 0 },
        {
            content: segment.videoPrompt,
            status: "success",
            fontSize: 13,
            dramaBinding: { projectId: input.projectId, kind: "segment", id: segment.id, episodeId: input.episode.id, index: segment.index, field: "videoPrompt", revision: segment.revision, baseline: segment.videoPrompt },
        },
    );
    promptNode.title = `第 ${segment.index + 1} 段 · 视频提示词`;
    const references = segment.request.references;
    const referenceNodes = references.map((reference) => {
        const cast = input.castById.get(reference.castId);
        const node = mediaNode(CanvasNodeType.Image, `${reference.label} · ${reference.name}`, reference.resourceId, media, {
            ...(!reference.castId ? { dramaPresentationKey: `segment:${segment.id}:reference:${reference.label}` } : {}),
            assetCategory: reference.kind === "image" ? "material" : DRAMA_CAST_ASSET_CATEGORY[reference.kind],
            ...(reference.castId ? { dramaRef: { projectId: input.projectId, kind: "cast" as const, id: reference.castId, baseResourceId: cast?.imageResourceId || reference.resourceId } } : {}),
        });
        return { ...node, width: REF_SIZE, height: REF_SIZE };
    });
    children.push(...referenceNodes);

    let firstFrameNode: CanvasNodeData | undefined;
    if (segment.request.firstFrameResourceId) {
        const size = dramaMediaSize(input.aspectRatio, 288);
        const label = segment.request.tailFrameAsReference ? "开场参考" : "首帧";
        const node = mediaNode(CanvasNodeType.Image, `${label} · 第 ${segment.index} 段尾帧`, segment.request.firstFrameResourceId, media, { assetCategory: "material", dramaPresentationKey: `segment:${segment.id}:first-frame` });
        firstFrameNode = { ...node, width: size.width, height: size.height };
        children.push(firstFrameNode);
    }

    children.push(promptNode);
    const target = dramaMediaSize(input.aspectRatio, 480);
    const videoSize = fitNodeSize(target.width, target.height);
    const seconds = segment.request.seconds || segment.videoSeconds || Math.round(segment.durationMs / 1000);
    const videoNode = mediaNode(CanvasNodeType.Video, `第 ${segment.index + 1} 段 · 视频`, segment.videoResourceId, media, {
        prompt: segment.videoPrompt,
        composerContent: segment.videoPrompt,
        generationMode: "video",
        videoEditOperation: SEGMENT_OPERATION[segment.request.operation] || "text_to_video",
        videoStartFrameNodeId: !segment.request.tailFrameAsReference ? firstFrameNode?.id : undefined,
        seconds: seconds ? String(seconds) : undefined,
        ...(segment.videoResourceId && segment.videoSeconds ? { durationMs: segment.videoSeconds * 1000 } : {}),
        assetCategory: "material",
        dramaRef: ref,
        dramaBinding: { projectId: input.projectId, kind: "segment", id: segment.id, episodeId: input.episode.id, index: segment.index, field: "videoResourceId", revision: segment.revision, baseline: segment.videoResourceId || "" },
        ...dramaTakeVersions(input.takes, segment.videoResourceId, media, "video"),
    });
    children.push({ ...videoNode, width: videoSize.width, height: videoSize.height });

    // 开场参考在实际附件中排第一。专用首帧独立绑定，不参与参考图编号。
    if (firstFrameNode && segment.request.tailFrameAsReference) connections.push(edge(firstFrameNode.id, videoNode.id));
    referenceNodes.forEach((node, index) => {
        if (references[index].sent && references[index].resourceId) connections.push(edge(node.id, videoNode.id));
    });
    if (firstFrameNode && !segment.request.tailFrameAsReference) connections.push(edge(firstFrameNode.id, videoNode.id));

    if (segmentShots.length) {
        const script = createCanvasNode(
            CanvasNodeType.Script,
            { x: 0, y: 0 },
            {
                storyboard: { rows: segmentShots.map((shot, index) => dramaShotRow(shot, index, input.castById)), visibleColumns: SEGMENT_SCRIPT_COLUMNS, referenceNodeIds: [] },
                dramaBinding: {
                    projectId: input.projectId,
                    kind: "shots",
                    id: segment.id,
                    episodeId: input.episode.id,
                    index: segment.index,
                    field: "shots",
                    revision: input.episode.revision || 0,
                    baseline: JSON.stringify(segmentShots.map((shot, index) => dramaShotRow(shot, index, input.castById))),
                },
            },
        );
        script.title = `第 ${segment.index + 1} 段 · 镜头表`;
        children.push(script);
    }
    const frame = createCanvasNode(
        CanvasNodeType.Frame,
        { x: 0, y: 0 },
        {
            workflowTitle: "剧情段",
            dramaRef: ref,
        },
    );
    frame.title = `第 ${input.episode.number} 集 · 第 ${segment.index + 1} 段 · ${segment.title}`;
    const nodes = arrangeDramaSegment([frame, ...children.map((node) => ({ ...node, parentId: frame.id }))], frame.id, references);
    return {
        nodes,
        connections,
        frameId: frame.id,
        videoNodeId: videoNode.id,
        size: { width: nodes[0].width, height: nodes[0].height },
    };
}

/** 把在原点构建的一组节点平移到 topLeft。 */
export function placeDramaGroup(nodes: CanvasNodeData[], topLeft: Position) {
    const area = bounds(nodes);
    return area ? translate(nodes, topLeft.x - area.left, topLeft.y - area.top) : nodes;
}

/** 成片节点：成片视频与历史成片版本；剪辑在画布时间线里进行。 */
export function buildDramaFinalNode(input: {
    projectId: string;
    episode: Pick<DramaEpisode, "id" | "number" | "title" | "finalResourceId" | "durationMs">;
    aspectRatio: string;
    takes?: DramaTake[];
    media: DramaProjectionMedia;
    topLeft: Position;
}): CanvasNodeData {
    const size = dramaMediaSize(input.aspectRatio, 540);
    const node = mediaNode(CanvasNodeType.Video, `第 ${input.episode.number} 集成片 · ${input.episode.title}`, input.episode.finalResourceId, input.media, {
        assetCategory: "material",
        ...(input.episode.durationMs ? { durationMs: input.episode.durationMs } : {}),
        dramaRef: { projectId: input.projectId, kind: "final", id: input.episode.id, baseResourceId: input.episode.finalResourceId || undefined },
        ...dramaTakeVersions(input.takes, input.episode.finalResourceId, input.media, "video"),
    });
    return { ...node, position: input.topLeft, width: size.width, height: size.height };
}

/**
 * 一集的剪辑时间线：各剧情段当前视频按顺序首尾相接，时长与成片合成一致（videoSeconds）。
 * 没有视频的段跳过并返回段号，由调用方提示。
 */
export function buildDramaEpisodeTimeline(input: { episode: Pick<DramaEpisode, "number">; segments: DramaSegment[]; media: DramaProjectionMedia }): { timeline: TimelineProject; skipped: number[]; resourceIds: string[] } {
    const clips: TimelineClip[] = [];
    const skipped: number[] = [];
    const resourceIds: string[] = [];
    let cursor = 0;
    for (const segment of input.segments) {
        const resourceId = segment.videoResourceId;
        const assetId = resourceId ? input.media.assetIdOf(resourceId) : undefined;
        const durationMs = (segment.videoSeconds || segment.request.seconds || 0) * 1000;
        if (!resourceId || !assetId || durationMs <= 0 || (segment.videoStatus !== "ready" && segment.videoStatus !== "stale")) {
            skipped.push(segment.index + 1);
            continue;
        }
        resourceIds.push(resourceId);
        const title = `第 ${input.episode.number} 集 · 第 ${segment.index + 1} 段`;
        clips.push({
            id: `asset:${assetId}:${segment.index}`,
            kind: "video",
            nodeId: `asset:${assetId}`,
            trackId: DEFAULT_VIDEO_TRACK_ID,
            startMs: cursor,
            durationMs,
            sourceStartMs: 0,
            sourceDurationMs: durationMs,
            volume: 1,
            title,
            directMedia: { id: assetId, assetId, kind: "video", title, storageKey: resourceKey(resourceId), url: input.media.urlOf(resourceId), durationMs },
        });
        cursor += durationMs;
    }
    return { timeline: { version: 2, tracks: createDefaultTracks(), clips, durationMs: cursor, updatedAt: new Date().toISOString() }, skipped, resourceIds };
}

/** 画布上已有的短剧对象（设定按 castId、剧情段按 segmentId、成片按 episodeId）；值表示短剧侧是否已有更新的版本。 */
export type DramaCanvasPresence = {
    cast: ReadonlyMap<string, boolean>;
    segment: ReadonlyMap<string, boolean>;
    final: ReadonlyMap<string, boolean>;
};

export type DramaCurrentMedia = {
    castImage: (castId: string) => string | undefined | null;
    segmentVideo: (segmentId: string) => string | undefined | null;
    finalVideo: (episodeId: string) => string | undefined | null;
};

/**
 * 短剧侧是否已更新：短剧当前资源与投送时不同，且与节点正在显示的媒体也不同。
 * 未加载到短剧数据（null）时不判断，避免误报。
 */
export function isDramaNodeStale(node: CanvasNodeData, current: DramaCurrentMedia) {
    const ref = node.metadata?.dramaRef;
    if (!ref || node.type === CanvasNodeType.Frame) return false;
    const latest = ref.kind === "cast" ? current.castImage(ref.id) : ref.kind === "segment" ? current.segmentVideo(ref.id) : current.finalVideo(ref.id);
    if (latest === null || !latest) return false;
    const shown = node.metadata?.storageKey?.startsWith("resource:") ? node.metadata.storageKey.slice("resource:".length) : "";
    return latest !== (ref.baseResourceId || "") && latest !== shown;
}

export type DramaAdoptTarget = { kind: "cast"; castId: string } | { kind: "segment"; episodeId: string; segmentIndex: number; segmentId: string };

/** 节点默认的采用目标：图片按设定绑定，视频按所在剧情段；无绑定时返回 null，由用户选择。 */
export function defaultDramaAdoptTarget(node: CanvasNodeData, nodes: CanvasNodeData[]): DramaAdoptTarget | null {
    const ref = dramaRefOf(node, nodes);
    if (!ref) return null;
    if (node.type === CanvasNodeType.Image && ref.kind === "cast") return { kind: "cast", castId: ref.id };
    if (node.type === CanvasNodeType.Video && ref.kind === "segment" && ref.episodeId && ref.segmentIndex !== undefined) return { kind: "segment", episodeId: ref.episodeId, segmentIndex: ref.segmentIndex, segmentId: ref.id };
    return null;
}

/**
 * 画布分镜脚本 → 短剧自动制作的分镜原文：输出 {"shots":[...]} JSON，字段与服务端分镜导入一致，
 * 服务端直接转录，不经过文本模型；台词按“名字：台词”拆出说话人。
 */
export function canvasStoryboardToDramaSource(node: CanvasNodeData): { text: string; shotCount: number } | null {
    const rows = node.metadata?.storyboard?.rows || [];
    // 旧画布或 Agent 写入的行可能缺字段，统一按空串处理。
    const text = (value: unknown) => (typeof value === "string" ? value.trim() : "");
    const shots = rows
        .map((row) => {
            const dialogue = text(row.dialogue);
            const speakerMatch = dialogue.match(/^([^：:\n]{1,20})[：:]\s*([\s\S]+)$/);
            const characters = (row.characters || []).map((item) => text(item.characterName)).filter(Boolean);
            const shot: Record<string, unknown> = {
                action: text(row.plotDescription),
                imagePrompt: text(row.imageGenerationPrompt),
                videoPrompt: [row.videoMotionPrompt, row.motion].map(text).filter(Boolean).join("；"),
                shotSize: text(row.shotSize),
                camera: text(row.camera),
                durationSeconds: row.durationSeconds > 0 ? row.durationSeconds : undefined,
                characters: characters.length ? characters : undefined,
                speaker: speakerMatch ? speakerMatch[1].trim() : undefined,
                dialogue: speakerMatch ? speakerMatch[2].trim() : dialogue || undefined,
            };
            return Object.fromEntries(Object.entries(shot).filter(([, value]) => value !== undefined && value !== ""));
        })
        .filter((shot) => shot.action || shot.dialogue || shot.imagePrompt);
    if (!shots.length) return null;
    return { text: JSON.stringify({ shots }), shotCount: shots.length };
}
