import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Segmented, Select, Slider, Spin, Switch, Tag } from "antd";
import { Bot, Check, Clapperboard, Scissors, FolderOpen, Heart, History, ImagePlus, Plus, Search, Settings2, Sparkles, Undo2, WandSparkles, X } from "lucide-react";
import { ModelPicker } from "@/components/model-picker";
import { RecreationVideo } from "@/components/recreation-video";
import { PlatformMaterialPicker } from "@/components/assets/platform-material-picker";
import type { InsertAssetPayload } from "@/components/canvas/asset-picker-modal";
import { nativeCreationSettings, nativeMediaVariant, videoRequestConfig } from "@/lib/platform-native-media";
import { applyRecreationTemplate, changeRecreationMode, missingRecreationMentions, reorderRecreationImages } from "@/lib/viral-recreation/draft";
import { recreationReferenceParameters } from "@/lib/viral-recreation/parameters";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope, scopedLocalStorage } from "@/lib/user-scope";
import { modelOptionName, resolveModelChannel, useConfigStore, useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { uploadRecreationFile, viralRecreations as api, type RecreationDraft, type RecreationInput, type RecreationMedia, type RecreationRequest, type RecreationRun, type RecreationStyle, type RecreationTemplate } from "@/services/api/viral-recreations";
import { useRecreationDraft } from "./use-recreation-draft";
import { mediaURL, PreviewCard, ReferenceVideoCard, VideoSelectionEditor } from "./media";
import { ReferenceImages } from "./reference-images";
import { ReferencePrompt } from "./reference-prompt";
import { RecreationSettings } from "./recreation-settings";
import { categories, modeLabels, stateLabels, formatPoints } from "./options";
import { TemplateDetail } from "./template-detail";
import { StyleEditor } from "./style-editor";
import { RunDetail } from "./run-detail";

import "./viral-recreation.css";

export default function ViralRecreationPage() {
    const user = useUserStore((s) => s.user);
    return user ? <RecreationWorkspace key={user.id} owner={user.id} /> : null;
}

function RecreationWorkspace({ owner }: { owner: string }) {
    const { message } = App.useApp();
    const report = (error: unknown) => {
        void message.error(error instanceof Error ? error.message : String(error));
    };
    const { draft, setDraft, ready, saveState, saveError, resolveSave } = useRecreationDraft(owner);
    const effective = useEffectiveConfig();
    const queryClient = useQueryClient();
    const input = draft.input;
    const [mobilePanel, setMobilePanel] = useState("browse");
    const [query, setQuery] = useState("");
    const [category, setCategory] = useState("");
    const [tag, setTag] = useState("");
    const [sort, setSort] = useState("popular");
    const [favorites, setFavorites] = useState(false);
    const [personalStyles, setPersonalStyles] = useState(false);
    const [detail, setDetail] = useState<RecreationTemplate>();
    const [searchParams, setSearchParams] = useSearchParams();
    const runDetailId = searchParams.get("task") || undefined;
    const setRunDetail = (run?: RecreationRun) => {
        if (run) queryClient.setQueryData(["recreation", owner, "run-detail", run.taskId], run);
        setSearchParams(
            (previous) => {
                const next = new URLSearchParams(previous);
                if (run) next.set("task", run.taskId);
                else next.delete("task");
                return next;
            },
            { replace: true },
        );
    };
    const [styleEditor, setStyleEditor] = useState<RecreationStyle>();

    const [undo, setUndo] = useState<RecreationDraft>();
    const [promptUndo, setPromptUndo] = useState<{ mode: RecreationInput["mode"]; prompt: string }>();
    const [notice, setNotice] = useState("");
    const [picker, setPicker] = useState<"video" | "images">();
    const [trim, setTrim] = useState(false);
    const [busy, setBusy] = useState("");
    const [applyingTemplate, setApplyingTemplate] = useState("");
    const [uploadPercent, setUploadPercent] = useState(0);
    const [pending, setPending] = useState<RecreationRequest>();
    const [runFilter, setRunFilter] = useState("");
    const [runModel, setRunModel] = useState("");
    const [runMode, setRunMode] = useState("");
    const [dateFrom, setDateFrom] = useState("");
    const [downloaded, setDownloaded] = useState(false);
    const [display, setDisplay] = useState(() => {
        try {
            return JSON.parse(scopedLocalStorage.getItem("viral-recreation:display") || "null") ?? { layout: "masonry", size: 240, fit: "contain" };
        } catch {
            return { layout: "masonry", size: 240, fit: "contain" };
        }
    });
    const fileInput = useRef<HTMLInputElement>(null);
    const uploadKind = useRef<"video" | "images">("images");
    const replaceImageRef = useRef<string | undefined>(undefined);
    const sentinel = useRef<HTMLDivElement>(null);
    const browserPanel = useRef<HTMLDivElement>(null);
    const draftRef = useRef(draft);
    draftRef.current = draft;
    const setInput = (patch: Partial<RecreationInput>) => setDraft((d) => ({ ...d, input: { ...d.input, ...patch } }));
    const assertOwner = () => {
        if (getActiveUserScope() !== owner) throw new DOMException("账号已切换", "AbortError");
    };

    useEffect(() => {
        if (ready && !input.model && effective.videoModel) setInput({ model: modelOptionName(effective.videoModel) });
    }, [ready, input.model, effective.videoModel]);
    useEffect(() => {
        void Promise.resolve(localForageStorageForScope(owner).getItem("viral-recreation:pending:v2"))
            .then((raw) => {
                if (raw) setPending(JSON.parse(raw));
            })
            .catch(report);
    }, [owner]);
    useEffect(() => {
        scopedLocalStorage.setItem("viral-recreation:display", JSON.stringify(display));
    }, [display]);

    const modelLabel = (model: string) => {
        const option = effective.videoModels.find((value) => modelOptionName(value) === model) ?? model;
        return resolveModelChannel(effective, option).modelDetails?.find((item) => item.model === model)?.displayName || model;
    };
    const selectedModel = effective.videoModels.find((v) => modelOptionName(v) === input.model) || input.model;
    const styleQuery = useInfiniteQuery({
        queryKey: ["recreation", owner, "styles", personalStyles],
        initialPageParam: 0,
        queryFn: ({ signal, pageParam }) => api.styles({ personal: personalStyles, limit: 20, offset: pageParam }, signal),
        getNextPageParam: (page) => (page.offset + page.items.length < page.total ? page.offset + page.items.length : undefined),
        enabled: ready,
    });
    const styles = styleQuery.data?.pages.flatMap((page) => page.items) ?? [];
    const selectedStyle = useQuery({ queryKey: ["recreation", owner, "style", input.style?.id, input.style?.version], queryFn: () => api.style(input.style!.id, input.style!.version), enabled: Boolean(input.style) });
    const currentStyle = selectedStyle.data ?? styles.find((style) => style.id === input.style?.id && style.version === input.style?.version);
    const inputVideo = useQuery({ queryKey: ["recreation", owner, "media", input.referenceVideo.resourceId], queryFn: () => api.media(input.referenceVideo.resourceId), enabled: Boolean(input.referenceVideo.resourceId) });
    const selectedVideo = useQuery({
        queryKey: ["recreation", owner, "reference-video", input.referenceVideo],
        queryFn: ({ signal }) => api.previewVideo(input.referenceVideo, signal),
        enabled: ready && Boolean(input.referenceVideo.resourceId && input.referenceVideo.trimEndMs > input.referenceVideo.trimStartMs),
        retry: false,
        staleTime: Infinity,
    });
    const counts = { reference_video: input.referenceVideo.resourceId ? 1 : 0, reference_image: input.referenceImages.length + (currentStyle?.images.length ?? 0) };
    const config = useMemo(() => {
        const base: AiConfig = { ...effective, model: selectedModel, nativeVariantId: input.variantId, nativeParameters: JSON.stringify(input.parameters), count: "1" };
        const source = selectedVideo.data;
        base.nativeParameters = JSON.stringify(recreationReferenceParameters(input.parameters, nativeMediaVariant(base), source));
        if (!input.variantId) {
            const defaults = nativeCreationSettings(base, selectedModel, { nativeParameters: base.nativeParameters }, { ...counts, reference_video: 1, reference_image: Math.max(1, counts.reference_image) });
            Object.assign(base, defaults.settings);
        }
        try {
            return videoRequestConfig(base, counts);
        } catch {
            return base;
        }
    }, [effective, selectedModel, input.variantId, input.parameters, counts.reference_image, counts.reference_video, selectedVideo.data]);
    const platform = resolveModelChannel(config, config.model).modelDetails?.find((m) => m.model === input.model)?.platform;
    const plannedInput = { ...input, fullVideo: true, planId: undefined, variantId: nativeMediaVariant(config)?.id ?? input.variantId, parameters: JSON.parse(config.nativeParameters || "{}") };
    const request: RecreationRequest = {
        input: plannedInput,
        platform: platform?.price.version ? { expectedUserId: owner, expectedPriceVersion: platform.price.version, expectedCapabilityRevision: platform.capability_revision, expectedConnectionRevision: platform.connection_revision } : undefined,
    };
    const requestJSON = JSON.stringify(request);
    const [quoteRequest, setQuoteRequest] = useState("");
    useEffect(() => {
        const timer = setTimeout(() => setQuoteRequest(requestJSON), 700);
        return () => clearTimeout(timer);
    }, [requestJSON]);
    const estimate = useQuery({
        queryKey: ["recreation", owner, "estimate", quoteRequest],
        queryFn: ({ signal }) => api.estimate(JSON.parse(quoteRequest), signal),
        enabled: ready && Boolean(input.model && selectedVideo.data && input.referenceVideo.resourceId && quoteRequest === requestJSON),
        retry: false,
        staleTime: 25_000,
    });
    const quoteCurrent = quoteRequest === requestJSON;
    const issues = quoteCurrent ? (estimate.data?.prepared.issues ?? []) : [];
    const points = estimate.data?.price?.points ?? estimate.data?.preview?.walletPoints;
    const templates = useInfiniteQuery({
        queryKey: ["recreation", owner, "templates", query, category, tag, sort, favorites],
        initialPageParam: 0,
        queryFn: ({ pageParam, signal }) => api.templates({ query, category, tag, sort, favorites, offset: pageParam, limit: 20 }, signal),
        getNextPageParam: (last) => (last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined),
        enabled: ready,
    });
    const templateItems = [...new Map((templates.data?.pages.flatMap((p) => p.items) ?? []).map((t) => [t.id, t])).values()];
    const runs = useInfiniteQuery({
        queryKey: ["recreation", owner, "runs", runFilter, runModel, runMode, dateFrom, favorites, downloaded],
        initialPageParam: 0,
        queryFn: ({ pageParam, signal }) => api.runs({ offset: pageParam, limit: 50, state: runFilter, model: runModel, mode: runMode, from: dateFrom ? new Date(`${dateFrom}T00:00:00`).toISOString() : undefined, favorites, downloaded }, signal),
        getNextPageParam: (last) => (last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined),
        enabled: ready,
        refetchInterval: (q) => (!runDetailId && draft.activeTab === "runs" && q.state.data?.pages.some((p) => p.items.some((r) => ["submitting", "queued", "running"].includes(r.state))) ? 5000 : false),
    });
    const allRuns = runs.data?.pages.flatMap((p) => p.items) ?? [];
    const filteredRuns = allRuns;
    const detailQuery = useQuery({
        queryKey: ["recreation", owner, "run-detail", runDetailId],
        queryFn: ({ signal }) => api.run(runDetailId!, signal),
        enabled: Boolean(runDetailId),
        refetchInterval: (query) => {
            if (!runDetailId) return false;
            const run = query.state.data;
            if (!run || ["submitting", "queued", "running"].includes(run.state) || ["queued", "processing"].includes(run.comparisonState)) return 3000;
            return run.billing && !run.billing.stateAvailable ? 30_000 : false;
        },
    });
    const freshRun = runDetailId && (detailQuery.data ?? allRuns.find((r) => r.taskId === runDetailId));
    const activeCatalog = draft.activeTab === "templates" ? templates : draft.activeTab === "styles" ? styleQuery : runs;
    useEffect(() => {
        if (!sentinel.current) return;
        const observer = new IntersectionObserver(
            ([entry]) => {
                if (entry.isIntersecting && activeCatalog.hasNextPage && !activeCatalog.isFetchingNextPage) void activeCatalog.fetchNextPage();
            },
            { root: browserPanel.current, rootMargin: "350px" },
        );
        observer.observe(sentinel.current);
        return () => observer.disconnect();
    }, [activeCatalog.hasNextPage, activeCatalog.isFetchingNextPage, draft.activeTab, templateItems.length, allRuns.length, styles.length]);

    const insertMedia = (media: RecreationMedia[], kind: "video" | "images", replace?: string) => {
        assertOwner();
        if (kind === "video") {
            const video = media[0];
            setInput({ referenceVideo: { resourceId: video.resourceId, assetId: video.assetId, versionId: video.versionId, trimStartMs: 0, trimEndMs: video.durationMs ?? 0 } });
        } else {
            if (replace && media[0] && draftRef.current.input.referenceImages.some((ref) => ref.refId !== replace && ref.assetId === media[0].assetId && ref.versionId === media[0].versionId)) throw new Error("这张图片已在参考列表中");
            setDraft((d) => {
                if (replace && media[0]) {
                    const next = media[0];
                    return { ...d, input: { ...d.input, referenceImages: d.input.referenceImages.map((ref) => (ref.refId === replace ? { ...ref, resourceId: next.resourceId, assetId: next.assetId, versionId: next.versionId } : ref)) } };
                }
                const existing = new Set(d.input.referenceImages.map((r) => `${r.assetId}/${r.versionId}`));
                const added = media
                    .filter((m) => !existing.has(`${m.assetId}/${m.versionId}`))
                    .map((m, n) => ({ resourceId: m.resourceId, assetId: m.assetId, versionId: m.versionId, refId: `image-${crypto.randomUUID().slice(0, 8)}`, order: d.input.referenceImages.length + n, role: "reference_image" as const }));
                return { ...d, input: { ...d.input, referenceImages: [...d.input.referenceImages, ...added] } };
            });
        }
    };
    const insertPicked = async (items: InsertAssetPayload[]) => {
        const media = [];
        for (const item of items) {
            if (!("storageKey" in item)) continue;
            const id = resourceIdFromStorageKey(item.storageKey);
            if (!id) throw new Error("素材还未保存");
            media.push(await api.media(id));
        }
        if (media.length && picker) insertMedia(media, picker);
    };
    const uploadFiles = async (files: FileList | File[], kind: "video" | "images", replace?: string) => {
        if (!files.length) return;
        setUploadPercent(0);
        setBusy("正在上传素材");
        try {
            const media = [];
            for (const file of Array.from(files)) {
                assertOwner();
                if (!(kind === "video" ? file.type.startsWith("video/") : file.type.startsWith("image/"))) throw new Error(kind === "video" ? "请选择视频文件" : "请选择图片文件");
                const resource = await uploadRecreationFile(file, kind === "video" ? "video" : "image", (n, total) => setUploadPercent(Math.round((n / total) * 100)));
                media.push(await api.media(resource.id));
                if (kind === "video") break;
            }
            insertMedia(media, kind, replace);
        } catch (e) {
            report(e);
        } finally {
            setBusy("");
        }
    };
    const openUpload = (kind: "video" | "images", replace?: string) => {
        uploadKind.current = kind;
        replaceImageRef.current = replace;
        if (fileInput.current) {
            fileInput.current.accept = kind === "video" ? "video/*" : "image/*";
            fileInput.current.multiple = kind === "images" && !replace;
            fileInput.current.click();
        }
    };
    const applyTemplate = async (item: RecreationTemplate, exampleId?: string) => {
        setApplyingTemplate(item.id);
        setBusy("正在采用模板素材");
        try {
            const adopted = await api.adoptTemplate(item.id, item.version, exampleId);
            assertOwner();
            const before = draftRef.current;
            const properties = nativeMediaVariant(config)?.specifications_schema.properties ?? {};
            const parameters: Record<string, unknown> = {};
            const unmapped: string[] = [];
            for (const [key, value] of Object.entries(adopted.parameters ?? {})) {
                if (key === "width" || key === "height" || (key === "scene_mode" && value === "off")) continue;
                const pointer = key.startsWith("/") ? key : `/${key}`;
                const field = properties[pointer];
                if (field && (!field.enum || field.enum.some((entry) => JSON.stringify(entry) === JSON.stringify(value)))) parameters[pointer] = value;
                else unmapped.push(key);
            }
            setUndo(before);
            setDraft(applyRecreationTemplate(before, adopted, parameters));
            setNotice(unmapped.length ? "已应用模板，参数已匹配当前模型" : "已应用模板，可替换图片后生成");
            setDetail(undefined);
            setMobilePanel("configure");
        } catch (e) {
            report(e);
        } finally {
            setApplyingTemplate("");
            setBusy("");
        }
    };
    const submit = async (recover?: RecreationRequest) => {
        setBusy(recover ? "正在查询并继续原提交" : "正在提交生成");
        try {
            const p = estimate.data?.prepared;
            const submission = recover ?? (p && { input: p.input, platform: p.platform });
            if (!submission || (!recover && (!quoteCurrent || p?.issues.length))) throw new Error("请等待当前参数准备完成");
            assertOwner();
            setPending(submission);
            await localForageStorageForScope(owner).setItem("viral-recreation:pending:v2", JSON.stringify(submission));
            const run = await api.create(submission);
            assertOwner();
            await localForageStorageForScope(owner).removeItem("viral-recreation:pending:v2");
            setPending(undefined);
            setDraft((d) => ({ ...d, activeTab: "runs", input: { ...d.input, commandId: crypto.randomUUID() } }));
            setRunDetail(run);
            void queryClient.invalidateQueries({ queryKey: ["recreation", owner, "runs"] });
            setMobilePanel("browse");
        } catch (e) {
            report(e);
        } finally {
            setBusy("");
        }
    };
    const restoreRun = (run: RecreationRun, historicalModel = false) => {
        const before = draftRef.current;
        setUndo(before);
        setDraft({
            ...before,
            activeTab: "runs",
            input: {
                ...run.inputSnapshot,
                source: "page",
                commandId: crypto.randomUUID(),
                destination: undefined,
                promptEnabled: Boolean(run.inputSnapshot.prompt),
                ...(historicalModel || !before.input.model ? {} : { model: before.input.model, variantId: before.input.variantId, parameters: before.input.parameters }),
            },
        });
        setRunDetail(undefined);
        setMobilePanel("configure");
        setNotice("已恢复完整输入，可编辑后生成");
    };

    if (!ready)
        return (
            <div className="vr-loading">
                <Spin />
                <p>正在恢复创作空间</p>
            </div>
        );
    return (
        <div className="vr-workspace" data-mobile-panel={mobilePanel}>
            <div className="vr-mobile-tabs">
                <Segmented
                    value={mobilePanel}
                    onChange={setMobilePanel}
                    options={[
                        { value: "configure", label: "创作设置" },
                        { value: "browse", label: "模板与作品" },
                    ]}
                />
                <button className="vr-mobile-agent" aria-label="打开 Agent 助手" title="Agent 助手" onClick={() => useGlobalAgentStore.getState().openAgent()}>
                    <Bot size={19} />
                </button>
            </div>
            <aside className="vr-composer" aria-label="复刻设置">
                <header className="vr-composer-heading">
                    <span>
                        <Clapperboard size={19} /> 爆款视频复刻
                    </span>
                    <span className="vr-save-state">
                        <Check size={12} />
                        {saveState}
                    </span>
                </header>
                <div className="vr-composer-scroll">
                    {notice && (
                        <Alert
                            title={notice}
                            type="info"
                            closable
                            onClose={() => setNotice("")}
                            action={
                                undo ? (
                                    <Button
                                        size="small"
                                        icon={<Undo2 size={12} />}
                                        onClick={() => {
                                            setDraft(undo);
                                            setUndo(undefined);
                                            setNotice("已撤销本次更改");
                                        }}
                                    >
                                        撤销
                                    </Button>
                                ) : undefined
                            }
                        />
                    )}
                    {saveError && (
                        <Alert
                            title={saveError}
                            type="warning"
                            action={
                                <div>
                                    <Button size="small" onClick={() => void resolveSave(false).catch(report)}>
                                        载入云端
                                    </Button>
                                    <Button size="small" onClick={() => void resolveSave(true).catch(report)}>
                                        保存当前编辑
                                    </Button>
                                </div>
                            }
                        />
                    )}
                    {input.mode === "motion_transfer" && (
                        <div className="vr-style-summary">
                            <button
                                className="vr-style-select"
                                onClick={() => {
                                    setDraft((d) => ({ ...d, activeTab: "styles" }));
                                    setMobilePanel("browse");
                                }}
                            >
                                {currentStyle?.images[0] ? <img src={mediaURL(currentStyle.images[0])} alt="" /> : <WandSparkles size={22} />}
                                <span>
                                    <strong>{currentStyle?.name ?? (input.style ? "已选风格" : "画面风格")}</strong>
                                    <small>{input.style ? "保持动作，重塑视觉风格" : "可选 · 真人、动画等"}</small>
                                </span>
                            </button>
                            {input.style && (
                                <button className="vr-style-remove" aria-label="移除当前风格" onClick={() => setInput({ style: undefined })}>
                                    <X size={16} />
                                </button>
                            )}
                        </div>
                    )}
                    <div className="vr-section vr-model-section">
                        <label className="vr-section-title">视频模型</label>
                        <ModelPicker
                            config={config}
                            value={selectedModel}
                            capability="video"
                            fullWidth
                            showSelectedPrice={false}
                            showOptionPrices
                            onChange={(value) => {
                                setInput({ model: modelOptionName(value), variantId: "", parameters: {} });
                                useConfigStore.getState().updateConfig("videoModel", value);
                            }}
                        />
                    </div>
                    <div className="vr-section vr-model-section">
                        <label className="vr-section-title">图片模型</label>
                        <ModelPicker
                            config={effective}
                            value={effective.imageModels.find((m) => modelOptionName(m) === (input.imageModel || "gpt-image-2.6-flare")) ?? input.imageModel ?? "gpt-image-2.6-flare"}
                            capability="image"
                            fullWidth
                            showSelectedPrice={false}
                            showOptionPrices
                            onChange={(value) => setInput({ imageModel: modelOptionName(value) })}
                        />
                    </div>
                    <Segmented
                        block
                        value={input.mode}
                        options={[
                            { value: "motion_transfer", label: "动作迁移" },
                            { value: "object_swap", label: "对象替换" },
                        ]}
                        onChange={(mode) => setDraft((d) => changeRecreationMode(d, mode as RecreationInput["mode"]))}
                    />
                    <p className="vr-input-help vr-mode-help">{input.mode === "object_swap" ? "替换指定人物或物体，保留原场景。" : "跟随参考动作与镜头，换成你的人物。"}</p>
                    <section
                        className="vr-section vr-reference"
                        onDragOver={(e) => e.preventDefault()}
                        onDrop={(e) => {
                            e.preventDefault();
                            void uploadFiles(e.dataTransfer.files, "video");
                        }}
                    >
                        <div className="vr-section-title">
                            <span>参考视频</span>
                            {input.referenceVideo.resourceId && <button onClick={() => setInput({ referenceVideo: { resourceId: "", assetId: "", versionId: "", trimStartMs: 0, trimEndMs: 0 } })}>重置</button>}
                        </div>

                        {input.referenceVideo.resourceId ? (
                            <>
                                {selectedVideo.data ? (
                                    <ReferenceVideoCard key={selectedVideo.data.resourceId} media={selectedVideo.data} onEdit={() => setTrim(true)} />
                                ) : selectedVideo.isError ? (
                                    <Alert
                                        type="warning"
                                        title={selectedVideo.error.message}
                                        action={
                                            <Button size="small" onClick={() => void selectedVideo.refetch()}>
                                                重新准备预览
                                            </Button>
                                        }
                                    />
                                ) : (
                                    <div className="vr-reference-loading" role="status">
                                        <Spin size="small" />
                                        正在准备选段预览…
                                    </div>
                                )}
                                <div className="vr-inline vr-reference-actions">
                                    <span className="vr-muted">{((input.referenceVideo.trimEndMs - input.referenceVideo.trimStartMs) / 1000).toFixed(1)} 秒</span>
                                    <Button size="small" icon={<Scissors size={13} />} onClick={() => setTrim(true)}>
                                        调整片段
                                    </Button>
                                </div>
                            </>
                        ) : (
                            <button className="vr-upload-zone" onClick={() => openUpload("video")}>
                                <Plus size={24} />
                                <strong>添加参考视频</strong>
                                <small>拖入或上传视频，也可以选择模板</small>
                            </button>
                        )}
                        <div className="vr-inline">
                            <Button size="small" type="text" icon={<FolderOpen size={13} />} onClick={() => setPicker("video")}>
                                素材库
                            </Button>
                            {input.referenceVideo.resourceId && (
                                <Button size="small" type="text" onClick={() => openUpload("video")}>
                                    更换视频
                                </Button>
                            )}
                        </div>
                    </section>
                    <ReferenceImages
                        images={input.referenceImages}
                        onAdd={() => openUpload("images")}
                        onLibrary={() => setPicker("images")}
                        onReplace={(id) => openUpload("images", id)}
                        onRemove={(id) => setInput({ referenceImages: input.referenceImages.filter((r) => r.refId !== id).map((r, order) => ({ ...r, order })) })}
                        onReset={() => setInput({ referenceImages: [] })}
                        onReorder={(from, to) => setInput(reorderRecreationImages(input, from, to))}
                        onUpload={(files) => void uploadFiles(files, "images")}
                    />
                    <section className="vr-section">
                        <div className="vr-section-title">
                            <label htmlFor="vr-prompt-toggle">提示词</label>
                            <Switch
                                id="vr-prompt-toggle"
                                size="small"
                                checked={input.promptEnabled}
                                onChange={(enabled) => {
                                    if (!enabled) setPromptUndo({ mode: input.mode, prompt: input.prompt });
                                    setInput({ promptEnabled: enabled, prompt: enabled ? input.prompt : "" });
                                }}
                            />
                        </div>
                        <Button
                            type="link"
                            size="small"
                            icon={<WandSparkles size={14} />}
                            disabled={Boolean(busy) || !selectedVideo.data || !input.referenceImages.length}
                            onClick={async () => {
                                setBusy("正在对照原片和图片优化要求");
                                try {
                                    const text = await api.optimize(request);
                                    assertOwner();
                                    if (draftRef.current.input.commandId !== input.commandId) {
                                        setNotice("输入已改变，已保留当前编辑");
                                        return;
                                    }
                                    setUndo(draftRef.current);
                                    setInput({ prompt: text, promptEnabled: true });
                                    setNotice("已根据参考视频和图片优化，可继续修改");
                                } catch (e) {
                                    report(e);
                                } finally {
                                    setBusy("");
                                }
                            }}
                        >
                            AI 优化提示词
                        </Button>
                        {input.promptEnabled && (
                            <>
                                <ReferencePrompt input={input} video={selectedVideo.data} onChange={(prompt) => setInput({ prompt })} />
                                {missingRecreationMentions(input).length > 0 && (
                                    <p role="alert" className="vr-error">
                                        引用的图片已移除：{missingRecreationMentions(input).join("、")}
                                    </p>
                                )}
                            </>
                        )}
                        {!input.promptEnabled && promptUndo?.mode === input.mode && promptUndo.prompt && (
                            <Button
                                type="link"
                                size="small"
                                onClick={() => {
                                    setInput({ promptEnabled: true, prompt: promptUndo.prompt });
                                    setPromptUndo(undefined);
                                }}
                            >
                                恢复提示词
                            </Button>
                        )}
                    </section>
                    <RecreationSettings config={config} references={counts} explicit={input.parameters} onChange={(parameters) => setInput({ parameters })} />
                    {issues.map((issue) => (
                        <p className="vr-error" role="alert" key={`${issue.field}:${issue.code}`}>
                            {issue.message}
                        </p>
                    ))}
                    {estimate.isError && (
                        <Alert
                            type="warning"
                            title={estimate.error.message}
                            action={
                                <Button size="small" onClick={() => void estimate.refetch()}>
                                    重试
                                </Button>
                            }
                        />
                    )}
                </div>
                <footer className="vr-generate">
                    <span className="vr-generate-summary" role="status">
                        {busy
                            ? `${busy}${busy.includes("上传") ? ` ${uploadPercent}%` : ""}`
                            : !input.referenceVideo.resourceId
                              ? "添加素材，开始复刻"
                              : !quoteCurrent || estimate.isFetching
                                ? "正在核对素材…"
                                : points
                                  ? `预计 ${formatPoints(points)} 积分 · 1 个视频`
                                  : "一键生成完整作品 · 分析与生成按实际用量计费"}
                    </span>
                    {pending ? (
                        <Button block type="primary" loading={Boolean(busy)} onClick={() => void submit(pending)}>
                            继续原提交
                        </Button>
                    ) : (
                        <Button
                            block
                            type="primary"
                            size="large"
                            icon={<Sparkles size={17} />}
                            loading={Boolean(busy)}
                            disabled={!quoteCurrent || !estimate.data || estimate.isFetching || !selectedVideo.data || issues.length > 0 || Boolean(busy)}
                            onClick={() => void submit()}
                        >
                            生成复刻视频
                        </Button>
                    )}
                </footer>
            </aside>
            <main className="vr-browser" ref={browserPanel} aria-label="模板、风格与我的生成">
                <header className="vr-browser-nav">
                    <div className="vr-tabs">
                        {(
                            [
                                ["runs", "我的生成", History],
                                ["templates", "爆款模板", Clapperboard],
                                ["styles", "风格库", WandSparkles],
                            ] as const
                        ).map(([key, label, Icon]) => (
                            <button key={key} aria-pressed={draft.activeTab === key} onClick={() => setDraft((d) => ({ ...d, activeTab: key }))}>
                                <Icon size={16} />
                                {label}
                            </button>
                        ))}
                    </div>
                </header>
                {draft.activeTab === "templates" && (
                    <>
                        <div className="vr-intro">
                            <h1>一个爆款，无限种你的版本</h1>
                            <p>选一个视频，换上你的人物。动作、场景与灵感，从这里开始。</p>
                        </div>
                        <nav className="vr-categories" aria-label="模板分类">
                            {categories.map(([id, label]) => (
                                <button key={id} aria-pressed={category === id} onClick={() => setCategory(id)}>
                                    {label}
                                </button>
                            ))}
                        </nav>
                        <div className="vr-toolbar">
                            <Input prefix={<Search size={15} />} placeholder="搜索模板、动作或主题" value={query} onChange={(e) => setQuery(e.target.value)} allowClear />
                            <div className="vr-inline">
                                {["舞蹈", "群像"].map((t) => (
                                    <button className="vr-chip" aria-pressed={tag === t} key={t} onClick={() => setTag(tag === t ? "" : t)}>
                                        {t}
                                    </button>
                                ))}
                                <Select
                                    aria-label="模板排序"
                                    value={sort}
                                    onChange={setSort}
                                    options={[
                                        { label: "热门", value: "popular" },
                                        { label: "最新", value: "latest" },
                                    ]}
                                />
                                <Button icon={<Heart size={14} />} aria-pressed={favorites} onClick={() => setFavorites(!favorites)}>
                                    收藏
                                </Button>
                            </div>
                        </div>
                        <p className="vr-count">{templates.isLoading ? "正在加载模板…" : `${templates.data?.pages[0]?.total ?? 0} 套模板`}</p>
                        <div className="vr-masonry">
                            {templateItems.map((item) => (
                                <PreviewCard
                                    key={item.id}
                                    video={item.preview ?? item.examples[0]?.video ?? item.video}
                                    cover={item.examples[0]?.cover ?? item.cover}
                                    title={item.title}
                                    remixes={item.remixes}
                                    favorite={item.favorite}
                                    busy={Boolean(busy)}
                                    applying={applyingTemplate === item.id}
                                    onOpen={() => setDetail(item)}
                                    onApply={() => void applyTemplate(item)}
                                    onFavorite={() =>
                                        void api
                                            .mark("templates", item.id, { favorite: !item.favorite })
                                            .then(() => queryClient.invalidateQueries({ queryKey: ["recreation", owner, "templates"] }))
                                            .catch(report)
                                    }
                                />
                            ))}
                        </div>
                    </>
                )}
                {draft.activeTab === "styles" && (
                    <>
                        <div className="vr-section-header">
                            <div>
                                <h1>风格库</h1>
                                <p>保留动作节奏，换一种视觉语言。</p>
                            </div>
                            <Button type="primary" icon={<Plus size={16} />} onClick={() => setStyleEditor({ id: "", version: "", name: "", description: "", images: [], preset: false, published: true, weight: 0 })}>
                                创建个人风格
                            </Button>
                        </div>
                        <Segmented
                            options={[
                                { value: false, label: "全部风格" },
                                { value: true, label: "我的风格" },
                            ]}
                            value={personalStyles}
                            onChange={setPersonalStyles}
                        />
                        <div className="vr-style-grid">
                            {styles.map((style) => (
                                <article className="vr-style-card" key={style.id}>
                                    <button
                                        aria-pressed={input.style?.id === style.id}
                                        onClick={() => {
                                            setDraft((d) => ({ ...changeRecreationMode(d, "motion_transfer"), input: { ...changeRecreationMode(d, "motion_transfer").input, style: { id: style.id, version: style.version } } }));
                                            setNotice(`已选择 ${style.name}`);
                                            setMobilePanel("configure");
                                        }}
                                    >
                                        <img src={mediaURL(style.images[0])} alt={style.name} />
                                        <strong>{style.name}</strong>
                                        {input.style?.id === style.id && <Check size={17} />}
                                    </button>
                                    <p>{style.description}</p>
                                    {!style.preset && (
                                        <div className="vr-inline">
                                            <Button size="small" onClick={() => setStyleEditor(style)}>
                                                编辑
                                            </Button>
                                            <Button
                                                size="small"
                                                danger
                                                onClick={() =>
                                                    void api
                                                        .deleteStyle(style.id, style.version)
                                                        .then(() => {
                                                            if (input.style?.id === style.id) {
                                                                setInput({ style: undefined });
                                                                setNotice("已删除风格，当前草稿已解除选择");
                                                            }
                                                            void styleQuery.refetch();
                                                        })
                                                        .catch(report)
                                                }
                                            >
                                                删除
                                            </Button>
                                        </div>
                                    )}
                                </article>
                            ))}
                        </div>
                        {styleQuery.isError && <Alert type="error" title={styleQuery.error.message} action={<Button onClick={() => void styleQuery.refetch()}>重试</Button>} />}
                    </>
                )}
                {draft.activeTab === "runs" && (
                    <>
                        <div className="vr-section-header">
                            <div>
                                <h1>我的生成</h1>
                                <p>作品默认仅自己可见。继续编辑或把成品带到画布。</p>
                            </div>
                            <Segmented
                                value={display.layout}
                                onChange={(layout) => setDisplay({ ...display, layout })}
                                options={[
                                    { value: "masonry", label: "瀑布流" },
                                    { value: "grid", label: "网格" },
                                    { value: "list", label: "列表" },
                                ]}
                            />
                        </div>
                        <div className="vr-toolbar vr-run-filters">
                            <Select value={runFilter} onChange={setRunFilter} options={[{ value: "", label: "全部状态" }, ...Object.entries(stateLabels).map(([value, label]) => ({ value, label }))]} />
                            <Select
                                value={runModel}
                                onChange={setRunModel}
                                options={[{ value: "", label: "全部模型" }, ...[...new Set(allRuns.map((r) => r.executionModel?.model ?? r.inputSnapshot.model))].map((value) => ({ value, label: modelLabel(value) }))]}
                            />
                            <Select value={runMode} onChange={setRunMode} options={[{ value: "", label: "全部模式" }, ...Object.entries(modeLabels).map(([value, label]) => ({ value, label }))]} />
                            <input type="date" aria-label="起始日期" value={dateFrom} onChange={(e) => setDateFrom(e.target.value)} />
                            <Button aria-pressed={favorites} onClick={() => setFavorites(!favorites)}>
                                收藏
                            </Button>
                            <Button aria-pressed={downloaded} onClick={() => setDownloaded(!downloaded)}>
                                已下载
                            </Button>
                            <Select
                                value={display.fit}
                                onChange={(fit) => setDisplay({ ...display, fit })}
                                options={[
                                    { value: "cover", label: "填充" },
                                    { value: "contain", label: "完整预览" },
                                ]}
                            />
                            <label className="vr-card-size">
                                卡片大小
                                <Slider min={180} max={360} value={display.size} onChange={(size) => setDisplay({ ...display, size })} />
                            </label>
                        </div>
                        <div className={`vr-results vr-results-${display.layout}`} style={{ "--vr-card-size": `${display.size}px`, "--vr-preview-fit": display.fit } as React.CSSProperties}>
                            {filteredRuns.map((run) => (
                                <article key={run.taskId} className="vr-result-card">
                                    {run.finalOutput ? (
                                        <button className="vr-result-preview" aria-label="查看复刻成品" onClick={() => setRunDetail(run)}>
                                            <RecreationVideo media={run.finalOutput} preload="metadata" muted playsInline />
                                        </button>
                                    ) : (
                                        <button className="vr-result-progress" onClick={() => setRunDetail(run)}>
                                            {run.state === "running" ? <Spin /> : <Clapperboard size={24} />}
                                            <strong>{run.stage}</strong>
                                            {run.state === "running" && run.detail && <small>{run.detail}</small>}
                                            {run.error && <small>{run.error}</small>}
                                        </button>
                                    )}
                                    <div className="vr-result-info">
                                        <strong>{modeLabels[run.inputSnapshot.mode]}</strong>
                                        <span>{modelLabel(run.executionModel?.model ?? run.inputSnapshot.model)}</span>
                                        <span>{new Date(run.createdAt).toLocaleString("zh-CN")}</span>
                                        <div className="vr-inline">
                                            <Tag>{stateLabels[run.state] ?? run.state}</Tag>
                                            <button
                                                aria-label="收藏作品"
                                                aria-pressed={run.favorite}
                                                onClick={() =>
                                                    void api
                                                        .mark("runs", run.taskId, { favorite: !run.favorite })
                                                        .then(() => runs.refetch())
                                                        .catch(report)
                                                }
                                            >
                                                <Heart size={15} fill={run.favorite ? "currentColor" : "none"} />
                                            </button>
                                            <Button size="small" onClick={() => restoreRun(run)}>
                                                继续编辑
                                            </Button>
                                        </div>
                                    </div>
                                </article>
                            ))}
                        </div>
                        {!allRuns.length && !runs.isFetching && (
                            <div className="vr-empty">
                                <Clapperboard size={32} />
                                <h3>开始你的第一次复刻</h3>
                                <p>从模板挑选灵感，或上传自己的参考视频。</p>
                                <Button onClick={() => setDraft((d) => ({ ...d, activeTab: "templates" }))}>浏览爆款模板</Button>
                            </div>
                        )}
                    </>
                )}
                {
                    <div ref={sentinel} className="vr-load-more">
                        {activeCatalog.isFetching ? (
                            <Spin />
                        ) : activeCatalog.isError ? (
                            <Button onClick={() => void activeCatalog.refetch()}>加载失败，重试</Button>
                        ) : activeCatalog.hasNextPage ? (
                            <Button onClick={() => void activeCatalog.fetchNextPage()}>加载更多</Button>
                        ) : draft.activeTab === "templates" && !templateItems.length ? (
                            <p>没有找到匹配模板，试试其他关键词。</p>
                        ) : null}
                    </div>
                }
            </main>
            <input
                type="file"
                ref={fileInput}
                hidden
                onChange={(e) => {
                    if (e.target.files) void uploadFiles(e.target.files, uploadKind.current, replaceImageRef.current);
                    replaceImageRef.current = undefined;
                    e.target.value = "";
                }}
            />
            {picker && (
                <PlatformMaterialPicker
                    open
                    multiple={picker === "images"}
                    imageReferences={picker === "images"}
                    title={picker === "video" ? "选择参考视频" : "选择人物与对象图片"}
                    disabledReason={(kind) => (kind === (picker === "video" ? "video" : "image") ? undefined : "素材类型不适用于当前输入")}
                    onClose={() => setPicker(undefined)}
                    onInsert={insertPicked}
                />
            )}
            {trim && inputVideo.data && (
                <VideoSelectionEditor
                    key={input.referenceVideo.resourceId}
                    media={inputVideo.data}
                    value={input.referenceVideo}
                    onClose={() => setTrim(false)}
                    onSave={(referenceVideo) => {
                        setInput({ referenceVideo });
                        setTrim(false);
                    }}
                />
            )}
            {detail && <TemplateDetail template={detail} onClose={() => setDetail(undefined)} onApply={(exampleId) => void applyTemplate(detail, exampleId)} busy={Boolean(busy)} report={report} />}
            {styleEditor && (
                <StyleEditor
                    value={styleEditor}
                    onClose={() => setStyleEditor(undefined)}
                    onSave={(style) => {
                        setStyleEditor(undefined);
                        setDraft((d) => {
                            const next = changeRecreationMode(d, "motion_transfer");
                            return { ...next, input: { ...next.input, style: { id: style.id, version: style.version } } };
                        });
                        void styleQuery.refetch();
                    }}
                    report={report}
                />
            )}
            {freshRun && (
                <RunDetail
                    key={freshRun.taskId}
                    run={freshRun}
                    onRevision={(newRun) => {
                        setRunDetail(newRun);
                        void runs.refetch();
                    }}
                    currentModel={input.model}
                    modelLabel={modelLabel(freshRun.executionModel?.model ?? freshRun.inputSnapshot.model)}
                    onClose={() => {
                        setRunDetail(undefined);
                        void runs.refetch();
                    }}
                    onEdit={(historical) => restoreRun(freshRun, historical)}
                    onRefresh={() => {
                        void runs.refetch();
                        void detailQuery.refetch();
                    }}
                    report={report}
                />
            )}
            {runDetailId && detailQuery.isError && <Alert type="error" showIcon message="作品详情读取失败" description={detailQuery.error.message} closable onClose={() => setRunDetail(undefined)} />}
        </div>
    );
}
