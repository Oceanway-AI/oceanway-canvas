import { http } from "./request";
import type { CreateTaskInput, GenerationTask } from "./task-center";

export type ResourceRef = { resourceId: string; assetId: string; versionId: string };
export type VersionRef = { id: string; version: string };
export type RecreationMode = "motion_transfer" | "object_swap";
export type Crop = { x: number; y: number; width: number; height: number };
export type RecreationMedia = ResourceRef & { kind: string; name: string; mimeType: string; sha256: string; bytes: number; width: number; height: number; durationMs?: number; hasAudio?: boolean; url?: string };
export type RecreationInput = {
    fullVideo?: boolean;
    imageModel?: string;
    planId?: string;
    schemaVersion: 1;
    commandId: string;
    source: "page" | "canvas_skill";
    template?: VersionRef;
    referenceVideo: ResourceRef & { trimStartMs: number; trimEndMs: number; crop?: Crop };
    referenceImages: Array<ResourceRef & { refId: string; order: number; role: "person" | "object" | "reference_image" }>;
    mode: RecreationMode;
    promptEnabled: boolean;
    prompt: string;
    style?: VersionRef;
    model: string;
    variantId: string;
    parameters: Record<string, unknown>;
    destination?: { canvasId: string; targetNodeId?: string };
};
export type ModeDraft = Pick<RecreationInput, "prompt" | "promptEnabled" | "style">;
export type RecreationDraft = { input: RecreationInput; modes: Partial<Record<RecreationMode, ModeDraft>>; activeTab: "templates" | "styles" | "runs"; draftRevision: number; plan?: { id: string; signature: string } };
export type RecreationFilmPlan = { version: number; durationMs: number; summary: string; segments: Array<{ id: string; startMs: number; endMs: number; generationMs: number; prompt: string }> };
export type RecreationSegment = { id: string; label?: string; startMs: number; endMs: number; state: string; taskId?: string; stage?: string; error?: string; media?: RecreationMedia };
export type RecreationExample = { id: string; title: string; video: RecreationMedia; cover?: RecreationMedia; images: RecreationMedia[]; prompt: string; sourcePrompt?: string; parameters: Record<string, unknown>; mode: RecreationMode };
export type RecreationTemplate = {
    id: string;
    version: string;
    title: string;
    originalTitle: string;
    sourcePrompt?: string;
    category: string;
    tags: string[];
    mode: RecreationMode;
    prompt: string;
    parameters: Record<string, unknown>;
    video: RecreationMedia;
    preview?: RecreationMedia;
    cover: RecreationMedia;
    images: RecreationMedia[];
    examples: RecreationExample[];
    style?: VersionRef;
    weight: number;
    published: boolean;
    favorite: boolean;
    remixes: number;
    likes: number;
    sourceUrl: string;
    sourceBatch: string;
    sourceCapturedAt: string;
    publishedAt: string;
};
export type RecreationStyle = { id: string; version: string; name: string; description: string; images: RecreationMedia[]; preview?: RecreationMedia; preset: boolean; published: boolean; weight: number };
export type RecreationIssue = { field: string; code: string; message: string };
export type RecreationPlatform = NonNullable<CreateTaskInput["platform"]>;
export type RecreationRequest = { input: RecreationInput; platform?: RecreationPlatform; analysisPlanId?: string };
export type RecreationProposal = { commandId: string; canvasId: string; source: string; identity: string; referenceImageIds?: string[]; images?: string[]; mode: RecreationMode; prompt: string; image: string; video: string; resolution: string };
export function proposalImages(p: RecreationProposal) {
    const refs = p.referenceImageIds ?? [p.identity, ...(p.images ?? [])];
    return Array.isArray(refs) && refs.length > 0 && refs.length <= 9 && refs[0] === p.identity && refs.every((id) => typeof id === "string" && id && id !== p.source) && new Set(refs).size === refs.length ? refs : [];
}
export type RecreationPrepared = {
    needsAnalysis?: boolean;
    plan?: RecreationFilmPlan;
    input: RecreationInput;
    compiledPrompt: string;
    images: RecreationInput["referenceImages"];
    compilerVersion: number;
    fingerprint: string;
    issues: RecreationIssue[];
    preparedReferenceVideo: RecreationMedia;
    style?: RecreationStyle;
    platform?: RecreationPlatform;
};
export type RecreationEstimate = { prepared: RecreationPrepared; segments?: RecreationSegment[]; price?: { state: string; points?: string; priceVersion: string; variantId: string }; preview?: { walletPoints: string } };
export type RecreationBuildStep = {
    id: string;
    label: string;
    producer: string;
    state: string;
    dependsOn: string[];
    inputs: Array<{ resourceId: string; role?: string }>;
    outputs: Array<{ resourceId: string; role?: string }>;
    taskId?: string;
    requestId?: string;
    providerRequestId?: string;
    model?: string;
    variantId?: string;
    prompt?: string;
    parameters?: Record<string, unknown>;
    error?: string;
    billing?: GenerationTask["platformBilling"];
};
export type RecreationBuild = { id: string; source: string; state: string; final: boolean; steps: RecreationBuildStep[] };
export type RecreationRun = {
    issues?: { segment: string; segmentFromMs?: number; segmentUntilMs?: number; fromMs: number; untilMs: number; message: string }[];
    reviewIncomplete?: boolean;
    pairedReview?: boolean;
    quietReference?: boolean;
    detail?: string;
    parent?: string;
    executionModel?: Pick<RecreationInput, "model" | "variantId" | "parameters">;
    builds?: RecreationBuild[];
    authorEngine?: string;
    canResume?: boolean;
    retryWithoutAudioTaskIds?: string[];
    retryVideoTaskIds?: string[];
    productionAssets?: Array<{ id: string; state: string; media?: RecreationMedia }>;
    reviews?: Array<{ startMs: number; endMs: number; summary: string; issues: string[] }>;
    billing?: GenerationTask["platformBilling"];
    analysisBilling?: GenerationTask["platformBilling"];
    segments?: RecreationSegment[];
    taskId: string;
    commandId: string;
    inputSnapshot: RecreationInput;
    preparedReferenceVideo: RecreationMedia;
    style?: RecreationStyle;
    compiledPrompt: string;
    state: string;
    stage: string;
    progress: number;
    task?: GenerationTask;
    finalOutput?: RecreationMedia;
    comparisonOutput?: RecreationMedia;
    outputState: string;
    comparisonState: string;
    error?: string;
    comparisonError?: string;
    favorite: boolean;
    downloaded: boolean;
    createdAt: string;
};
export type RecreationPage<T> = { items: T[]; total: number; offset: number };
export type CatalogQuery = { query?: string; category?: string; tag?: string; sort?: string; personal?: boolean; favorites?: boolean; limit?: number; offset?: number };
export type RecreationRunQuery = { model?: string; mode?: string; state?: string; from?: string; favorites?: boolean; downloaded?: boolean; limit?: number; offset?: number };
const root = "/viral-recreations";
const id = encodeURIComponent;

import { newRecreationDraft, missingRecreationMentions } from "@/lib/viral-recreation/draft";
import { scopedLocalStorage, getActiveUserScope } from "@/lib/user-scope";
import { getResource, resolveResourceAccessURL, uploadResourceFile } from "./resources";

type WorkerInput = { source: string; identity: string; images?: string[]; prompt: string; video: string; image: string; ratio: string; resolution: string; snapshot?: RecreationInput };
type WorkerRun = Pick<RecreationRun, "issues" | "reviewIncomplete" | "parent" | "stage" | "detail"> & {
    id: string;
    status: string;
    resourceId?: string;
    suggestion?: string;
    input: WorkerInput;
    created: string;
    updated: string;
    retryAudio?: string[];
    videoFailed?: string[];
    videoRetries?: Array<{ model: string; tasks: string[] }>;
};
export const recreationVideoModel = /^seedance-2\.0(?:-mini)?(?:-ch[0-9]{2})?$/;
const marks = (kind: string, key: string): { favorite?: boolean; downloaded?: boolean } => JSON.parse(scopedLocalStorage.getItem(`viral:${kind}:${key}`) || "{}");
const personalStyles = (): RecreationStyle[] => JSON.parse(scopedLocalStorage.getItem("viral:styles") || "[]");
function page<T>(items: T[], query: CatalogQuery): RecreationPage<T> {
    const offset = query.offset ?? 0;
    return { items: items.slice(offset, offset + (query.limit ?? 20)), total: items.length, offset };
}
async function media(key: string): Promise<RecreationMedia> {
    const res = await getResource(key);
    return {
        resourceId: key,
        assetId: res.material?.asset_id || key,
        versionId: res.material?.current_version_id || key,
        kind: res.kind,
        name: res.material?.title || key,
        mimeType: res.mimeType,
        sha256: res.etag || "",
        bytes: res.size,
        width: res.width ?? 0,
        height: res.height ?? 0,
        durationMs: res.durationMs,
    };
}
export async function uploadRecreationFile(file: File, kind: "image" | "video", onProgress?: (n: number, total: number) => void) {
    const url = URL.createObjectURL(file);
    try {
        const info = await new Promise<{ width: number; height: number; durationMs?: number }>((resolve, reject) => {
            const el = kind === "video" ? document.createElement("video") : new Image();
            el.onerror = () => reject(new Error("无法读取素材，请检查格式"));
            if (el instanceof HTMLVideoElement) {
                el.preload = "metadata";
                el.onloadedmetadata = () => resolve({ width: el.videoWidth, height: el.videoHeight, durationMs: Math.round(el.duration * 1000) });
            } else el.onload = () => resolve({ width: el.naturalWidth, height: el.naturalHeight });
            el.src = url;
        });
        return await uploadResourceFile(file, kind, { fileName: file.name, ...info, expectedUserId: getActiveUserScope() }, onProgress);
    } finally {
        URL.revokeObjectURL(url);
    }
}
async function adopt(m: RecreationMedia) {
    if (m.resourceId) return m;
    if (!m.url?.startsWith(root + "/library/")) throw Error("模板素材不可用");
    const response = await fetch(resolveResourceAccessURL(m.url), { credentials: "same-origin" });
    if (!response.ok) throw Error("模板素材加载失败");
    const blob = await response.blob();
    const digest = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer())), (b) => b.toString(16).padStart(2, "0")).join("");
    if (digest !== m.sha256) throw Error("模板素材版本已变更");
    const res = await uploadRecreationFile(new File([blob], m.name, { type: m.mimeType }), m.kind === "video" ? "video" : "image");
    return media(res.id);
}
function card(r: WorkerRun): RecreationRun {
    const i = r.input;
    const base = newRecreationDraft(i.video).input;
    const inputSnapshot = i.snapshot ?? {
        ...base,
        commandId: r.id,
        prompt: i.prompt,
        promptEnabled: true,
        imageModel: i.image,
        parameters: { "/ratio": i.ratio, "/resolution": i.resolution },
        referenceVideo: { ...base.referenceVideo, resourceId: i.source },
        referenceImages: [i.identity, ...(i.images ?? [])].map((resourceId, order) => ({ resourceId, assetId: resourceId, versionId: resourceId, refId: `image-${order + 1}`, order, role: "reference_image" as const })),
    };
    const preview = (key: string): RecreationMedia => ({ resourceId: key, assetId: key, versionId: key, kind: "video", name: key, mimeType: "video/mp4", bytes: 0, sha256: "", width: 0, height: 0, durationMs: inputSnapshot.referenceVideo.trimEndMs });
    const failed = ["failed", "interrupted"].includes(r.status);
    const route = r.videoRetries?.at(-1)?.model;
    const executionModel = route ? { model: route, variantId: "", parameters: { "/ratio": i.ratio, "/resolution": i.resolution } } : undefined;
    const message = r.detail?.startsWith("生成未完成 ") ? (r.videoFailed?.length ? "原渠道未受理，可更换视频模型继续。" : "部分素材未生成。已保存完成的部分，可以继续制作。") : r.detail;
    // Older checks could put a native audio mode flag into every segment.
    // Keep the work playable and offer a review, not a paid remake for a diagnostic.
    const issues = r.issues?.filter((i) => !i.message.includes("originalAudioRestored"));
    const reviewIncomplete = r.reviewIncomplete || issues?.length !== r.issues?.length;
    return {
        ...r,
        issues,
        reviewIncomplete,
        commandId: r.id,
        taskId: r.id,
        stage: r.stage,
        state: r.status,
        canResume: failed,
        retryWithoutAudioTaskIds: r.retryAudio,
        retryVideoTaskIds: r.videoFailed,
        executionModel,
        error: failed ? message || "制作已中断，点击继续" : undefined,
        inputSnapshot,
        compiledPrompt: i.prompt,
        preparedReferenceVideo: preview(i.source),
        progress: r.resourceId ? 100 : 0,
        outputState: r.resourceId ? "ready" : "pending",
        finalOutput: r.resourceId ? preview(r.resourceId) : undefined,
        comparisonState: "",
        favorite: false,
        downloaded: false,
        createdAt: r.created || r.updated,
        ...marks("runs", r.id),
    };
}
const read = async (key: string, signal?: AbortSignal) => http.get<WorkerRun>(`${root}/runs/${id(key)}`, { signal });
async function run(key: string, signal?: AbortSignal) {
    const result = card(await read(key, signal));
    if (result.finalOutput) result.finalOutput = await media(result.finalOutput.resourceId);
    if (!result.preparedReferenceVideo.durationMs) {
        result.preparedReferenceVideo = await media(result.preparedReferenceVideo.resourceId);
        result.inputSnapshot.referenceVideo.trimEndMs = result.preparedReferenceVideo.durationMs ?? 0;
    }
    return result;
}
let templatesCache: Promise<RecreationTemplate[]> | undefined;
function templates() {
    return (templatesCache ??= http.get<RecreationTemplate[]>(`${root}/templates`).catch((err) => {
        templatesCache = undefined;
        throw err;
    }));
}
async function styles() {
    return [...personalStyles(), ...(await http.get<RecreationStyle[]>(`${root}/styles`))];
}
async function style(key: string, version: string) {
    const entry = (await styles()).find((x) => x.id === key && x.version === version);
    if (!entry) throw Error("风格版本不存在，请重新选择");
    return entry;
}
async function prepare({ input }: RecreationRequest, optimize = false) {
    const selectedStyle = input.style ? await style(input.style.id, input.style.version) : undefined;
    const images = input.referenceImages.map((i) => i.resourceId);
    const styleImages: string[] = [];
    for (const item of selectedStyle?.images ?? []) {
        const { resourceId } = await adopt(item);
        if (!images.includes(resourceId) && !styleImages.includes(resourceId)) styleImages.push(resourceId);
    }
    if (images.length + styleImages.length > 9) throw Error("主体图和风格图合计最多九张，请减少图片");
    const v = input.referenceVideo;
    const src = await media(v.resourceId);
    const fallback = input.mode === "motion_transfer" ? "让图片中的主体复刻参考视频中的动作与镜头，保持外观一致。" : "按图片替换视频中的主体，其余场景和动作保持原样。";
    const ratio = input.parameters["/ratio"];
    return {
        commandId: optimize ? crypto.randomUUID() : input.commandId,
        source: v.resourceId,
        identity: images[0],
        images: images.slice(1),
        styleImages,
        mode: input.mode,
        prompt: input.promptEnabled && input.prompt.trim() ? input.prompt : fallback,
        style: selectedStyle ? `${selectedStyle.name}：${selectedStyle.description}` : undefined,
        image: input.imageModel || "gpt-image-2.6-flare",
        video: input.model,
        ratio: ratio && ratio !== "adaptive" ? ratio : src.width > src.height ? "16:9" : src.width === src.height ? "1:1" : "9:16",
        resolution: input.parameters["/resolution"] || "720p",
        snapshot: input,
        optimize,
    };
}
export const viralRecreations = {
    fromAssistant: async (p: RecreationProposal) => {
        const refs = proposalImages(p);
        if (!p.source || !refs.length) throw Error("请重新选择原片和人物或物体图");
        const v = await media(p.source);
        const input: RecreationInput = {
            ...newRecreationDraft(p.video).input,
            source: "canvas_skill",
            mode: p.mode,
            imageModel: p.image,
            prompt: p.prompt,
            promptEnabled: true,
            commandId: p.commandId,
            parameters: { "/resolution": p.resolution },
            destination: { canvasId: p.canvasId },
            referenceVideo: { resourceId: v.resourceId, assetId: v.assetId, versionId: v.versionId, trimStartMs: 0, trimEndMs: v.durationMs ?? 0 },
            referenceImages: refs.map((resourceId, order) => ({ resourceId, assetId: resourceId, versionId: resourceId, order, refId: `image-${order + 1}`, role: "reference_image" })),
        };
        return card(await http.post<WorkerRun>(`${root}/runs`, await prepare({ input })));
    },
    templates: async (q: CatalogQuery, _signal?: AbortSignal) => {
        const items = (await templates())
            .map((t) => ({ ...t, ...marks("templates", t.id) }))
            .filter((t) => (!q.favorites || t.favorite) && (!q.category || t.category === q.category) && (!q.tag || t.tags.includes(q.tag)) && (!q.query || [t.title, t.originalTitle, ...t.tags].join(" ").toLowerCase().includes(q.query.toLowerCase())));
        items.sort((a, b) => (q.sort === "latest" ? b.publishedAt.localeCompare(a.publishedAt) : b.weight - a.weight || b.remixes - a.remixes));
        return page(items, q);
    },
    adoptTemplate: async (key: string, version: string, exampleId?: string) => {
        const t = (await templates()).find((t) => t.id === key && t.version === version);
        if (!t) throw Error("模板已更新，请重新选择");
        const e = t.examples?.find((e) => e.id === exampleId);
        const video = await adopt(e?.video ?? t.video);
        const images = [];
        for (const ref of e?.images ?? t.images) images.push(await adopt(ref));
        return { ...t, video, images, prompt: e?.prompt ?? t.prompt, mode: e?.mode ?? t.mode, parameters: e?.parameters ?? t.parameters };
    },
    styles: async (q: CatalogQuery, _signal?: AbortSignal) => page(q.personal ? personalStyles() : await styles(), q),
    style,
    saveStyle: async (s: RecreationStyle, version: string) => {
        if (!s.name.trim() || !s.images.length) throw Error("请添加风格名称和参考图");
        const items = personalStyles();
        if (s.id && !items.some((i) => i.id === s.id && i.version === version)) throw Error("风格版本已变更");
        const entry = { ...s, id: s.id || crypto.randomUUID(), version: crypto.randomUUID(), preset: false };
        scopedLocalStorage.setItem("viral:styles", JSON.stringify([entry, ...items.filter((x) => x.id !== s.id)]));
        return entry;
    },
    deleteStyle: async (key: string, version: string) => scopedLocalStorage.setItem("viral:styles", JSON.stringify(personalStyles().filter((x) => x.id !== key || x.version !== version))),
    draft: async () => (await http.get<{ draft: RecreationDraft | null }>(`${root}/drafts/page`)).draft ?? newRecreationDraft("seedance-2.0-ch04"),
    saveDraft: async (draft: RecreationDraft) => (await http.put<{ draft: RecreationDraft }>(`${root}/drafts/page`, draft)).draft,
    media,
    previewVideo: async (v: RecreationInput["referenceVideo"], _signal?: AbortSignal) => media(v.resourceId),
    estimate: async ({ input, platform }: RecreationRequest, _signal?: AbortSignal): Promise<RecreationEstimate> => {
        const issues: RecreationIssue[] = [];
        if (!input.referenceImages.length) issues.push({ field: "image", code: "required", message: "请添加要替换的人物或物体图片" });
        if (missingRecreationMentions(input).length) issues.push({ field: "prompt", code: "reference", message: "请更新提示词中的素材引用" });
        if (!recreationVideoModel.test(input.model)) issues.push({ field: "model", code: "model", message: "请选择支持视频参考的 Seedance 2.0 或 Mini 渠道" });
        return { prepared: { input, platform, issues, images: input.referenceImages, preparedReferenceVideo: await media(input.referenceVideo.resourceId), compiledPrompt: input.prompt, compilerVersion: 1, fingerprint: input.commandId } };
    },
    create: async (req: RecreationRequest) => card(await http.post<WorkerRun>(`${root}/runs`, await prepare(req), { timeout: 600000 })),
    optimize: async (req: RecreationRequest) => {
        let r = await http.post<WorkerRun>(`${root}/runs`, await prepare(req, true));
        while (r.status === "running") {
            await new Promise((resolve) => setTimeout(resolve, 3000));
            r = await read(r.id);
        }
        if (!r.suggestion) throw Error(r.detail || "优化未完成");
        return r.suggestion;
    },
    runs: async (q: RecreationRunQuery, signal?: AbortSignal) =>
        page(
            (await http.get<WorkerRun[]>(`${root}/runs`, { signal }))
                .map(card)
                .filter(
                    (r) =>
                        (!q.mode || q.mode === r.inputSnapshot.mode) &&
                        (!q.model || q.model === (r.executionModel?.model ?? r.inputSnapshot.model)) &&
                        (!q.state || q.state === r.state) &&
                        (!q.from || Date.parse(q.from) <= Date.parse(r.createdAt)) &&
                        (!q.favorites || r.favorite) &&
                        (!q.downloaded || r.downloaded),
                ),
            q,
        ),
    run,
    resume: async (key: string, req?: { retryWithoutAudioTaskIds: string[] } | { video: string; retryVideoTaskIds: string[] }) => card(await http.post<WorkerRun>(`${root}/runs/${id(key)}/resume`, req ?? {})),
    redo: async (parent: string, redo: string, commandId: string, redoFromMs?: number, redoUntilMs?: number) => card(await http.post<WorkerRun>(`${root}/runs`, { commandId, parent, redo, redoFromMs, redoUntilMs })),
    mark: async (kind: "templates" | "runs", key: string, patch: { favorite?: boolean; downloaded?: boolean }) => scopedLocalStorage.setItem(`viral:${kind}:${key}`, JSON.stringify({ ...marks(kind, key), ...patch })),
};
