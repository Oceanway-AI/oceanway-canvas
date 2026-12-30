import { MaterialUsageModal } from "@/components/assets/material-usage";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";
import { ProjectReferences } from "./project-references";
import { useDramaApp } from "./feedback-center";
import { DramaNativeAssetEditor } from "./native-asset-editor";
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Checkbox, Input, InputNumber, Select, Switch } from "antd";
import { BookCopy, Clapperboard, Film, Inbox, Lock, RefreshCw, Search, ScrollText, UserRound, UsersRound, Cpu, Play, Plus, Link2, Trash2 } from "lucide-react";
import { dramaSettingsImpact } from "@/lib/drama/settings-impact";
import { SettingsImpactObjects, useSavedSettingsImpact, type SettingsImpactLocation } from "./settings-impact";

import { useDramaEditParticipant, useDramaLocalTransition } from "./edit-guard";
import { useDramaLocalEdit } from "./local-edit-draft";
import { useDramaActionPreview } from "./action-preview";
import { readSavedDramaCastGeneration, savedDramaGenerationGuard } from "@/services/drama-generation-input";
import { CastBatchGenerate } from "./cast-batch-generate";
import { CastImpactList } from "./cast-impact-list";
import type { DramaCastImpact } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { setDramaCastImage, updateDramaCast, updateDramaCastLook, updateDramaSettings, deleteDramaCastLook } from "@/services/drama-asset-edit";
import { dramaChoiceKey, dramaResolutionAfterModelChange, dramaVideoRatioIssue, dramaVideoResolutionIssue } from "@/lib/drama/model-choice";
import { groupDramaCasts, indexDramaCastGroups } from "@/lib/drama/cast-groups";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import type { ThinkingRequest } from "@/lib/text-thinking";
import {
    getDramaCastImpact,
    listDramaCast,
    regenerateDramaCast,
    rebuildDramaCastImagePrompt,
    type DramaAssetSettings,
    type DramaCapability,
    type DramaCast,
    type DramaCastKind,
    type DramaEpisodeMode,
    type DramaSettings,
    type DramaSummary,
    type DramaMediaMode,
    type DramaModelChoice,
    type DramaProductionView,
    type DramaReviewMode,
    type DramaSkillRef,
    type DramaTextThinking,
    type DramaVideoContinuity,
} from "@/services/api/drama";

import { CAST_KIND_LABEL, EpisodeGroupField, formatCredits, MEDIA_MODE_LABEL, MediaThumb, mediaBusy, NovelDialogueField, parseList, REVIEW_LABEL, VIDEO_CONTINUITY_LABEL } from "../drama-shared";
import { AssetSchemePicker } from "../asset-scheme";
import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import { DramaAssetImageModels, DramaTextSteps, VideoResolutionField, type DramaAssetResolutionField, type DramaStepSkills } from "../step-settings";
import type { DramaSkillStep } from "../prompt-skill";
import { DramaSoundField, WorldNotesField } from "../drama-shared";
import { StoryboardRules } from "../storyboard-rules";
import { progressFillStyle } from "@/lib/progress-fill";
import { uploadResourceFile } from "@/services/api/resources";
import { useDramaLiveJobs } from "@/components/drama/live-content";
import { imagePhase } from "./asset-image";
import { AssetWorkspaceDetail, AssetWorkspaceGrid } from "./asset-workspace";
import { CastAppearanceComposer, type CastMetadataRequest, type CastMetadataSection } from "./cast-appearance-composer";
import { dramaSummaryQuery } from "@/lib/drama/drama-summary-query";
import { CastLibraryPicker } from "./cast-library-picker";
import { CastVoiceField } from "./cast-voice";
import { CastLooks, CastLookCreateDialog } from "./cast-looks";
import { CastImageFields, type CastImageFieldsValue } from "./cast-image-fields";
import { CastCreateDialog } from "./cast-create-dialog";
import { castCategories, CastCategoryInput } from "./cast-category";
import { CastProjectImport } from "./cast-project-import";
import { useDramaRunBudget } from "./run-budget";
import { DramaSettingsSchemes } from "./settings-schemes";
import type { DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";

// ===== 设定 =====

const CAST_KINDS: DramaCastKind[] = ["character", "prop", "scene"];
type CastFilter = "all" | "failed" | "queued" | "running" | "locked";
export type CastRatios = { character: string };

export function CastPanel({
    projectId,
    productionRevision,
    cast,
    ratios,
    focusId,
    assetsPending,
    releaseLabel,
    releasing,
    onFocus,
    onOpenAffected,
    onOpenInbox,
    onChanged,
    onReleaseAssets,
    onOpenCanvas,
    canvasOpening,
    detailTools,
    onOpenModelSettings,
}: {
    projectId: string;
    productionRevision?: number;
    cast: DramaCast[];
    ratios: CastRatios;
    focusId: string;
    assetsPending: boolean;
    releaseLabel?: string;
    releasing: boolean;
    onFocus: (id: string) => void;
    onOpenAffected?: (item: DramaCastImpact["items"][number]) => void;
    onOpenInbox: () => void;
    onChanged: () => void;
    onReleaseAssets: () => void;
    /** 把设定投送到精修画布（已投送则定位）。 */
    onOpenCanvas: (castId: string) => void;
    /** 正在打开画布的设定 ID。 */
    canvasOpening?: string;
    detailTools?: ReactNode;
    onOpenModelSettings?: () => void;
}) {
    const { message } = useDramaApp();
    const transition = useDramaLocalTransition();
    const [kind, setKind] = useState<DramaCastKind>("character");
    const [category, setCategory] = useState<string>();
    const [filter, setFilter] = useState<CastFilter>("all");
    const [search, setSearch] = useState("");
    const [showLooks, setShowLooks] = useState(true);
    const [creating, setCreating] = useState(false);
    const [importing, setImporting] = useState(false);
    const scope = useWorkspaceProjectScope();
    const [referencesOpen, setReferencesOpen] = useState(false);
    const [usage, setUsage] = useState<DramaCast>();
    const [creatingLook, setCreatingLook] = useState<DramaCast>();
    const [editorActions, setEditorActions] = useState<CastEditorActions>();
    const [metadataRequest, setMetadataRequest] = useState<CastMetadataRequest>();
    const [batchSelection, setBatchSelection] = useState<DramaCast[]>();
    const jobs = useDramaLiveJobs(projectId);
    const imageJobs = useMemo(() => {
        const byCast = new Map<string, (typeof jobs)[number]>();
        for (const job of jobs) {
            if (job.kind === "cast_image" && job.castId && !byCast.has(job.castId)) byCast.set(job.castId, job);
        }
        return byCast;
    }, [jobs]);
    const phaseOf = (row: DramaCast) => imagePhase(row, imageJobs.get(row.id));
    const groups = useMemo(() => groupDramaCasts(cast), [cast]);
    const groupsByMember = useMemo(() => indexDramaCastGroups(groups), [groups]);
    const focused = cast.find((item) => item.id === focusId);
    const activeKind = focused?.kind;
    useEffect(() => {
        if (activeKind) setKind(activeKind);
    }, [focusId, activeKind]);
    const bases = groups.map((group) => group.primary);
    const categories = castCategories(kind, bases);
    const failed = cast.filter((item) => phaseOf(item) === "failed").length;
    const ofKind = bases.filter((item) => item.kind === kind && (category === undefined || (item.category || "") === category));
    const group = (item: DramaCast) => groupsByMember.get(item.id)?.members || [item];
    const matchesStatus = (item: DramaCast, state: CastFilter) => state === "all" || (state === "locked" ? item.locked : phaseOf(item) === state);
    const countGroups = (state: CastFilter) => ofKind.filter((item) => group(item).some((row) => matchesStatus(row, state))).length;
    const filters: Array<[CastFilter, string, number]> = [
        ["all", "全部", ofKind.length],
        ["failed", "失败", countGroups("failed")],
        ["queued", "等待中", countGroups("queued")],
        ["running", "生成中", countGroups("running")],
        ["locked", "已锁定", countGroups("locked")],
    ];
    const query = search.trim().toLocaleLowerCase();
    const list = ofKind.filter((item) => group(item).some((row) => matchesStatus(row, filter)) && (!query || group(item).some((row) => [row.name, row.lookName, ...parseList(row.aliasesJson)].some((value) => value?.toLocaleLowerCase().includes(query)))));
    const focusedGroup = focused ? groupsByMember.get(focused.id) : undefined;
    const currentLocation = useRef("");
    currentLocation.current = JSON.stringify([projectId, focusedGroup?.id, focusId]);
    const addLookRequest = useRef(0);
    useEffect(
        () => () => {
            addLookRequest.current++;
        },
        [],
    );
    const select = (id: string) =>
        void transition(() => {
            setMetadataRequest(undefined);
            onFocus(id);
        });
    const editMetadata = (item: DramaCast, section: CastMetadataSection) => {
        const open = () => {
            onFocus(item.id);
            setMetadataRequest({ castId: item.id, section, sequence: Date.now() });
        };
        if (item.id === focusId) open();
        else void transition(open);
    };
    const selectKind = (next: DramaCastKind) =>
        void transition(() => {
            setMetadataRequest(undefined);
            setKind(next);
            setCategory(undefined);
            setFilter("all");
            setSearch("");
            onFocus(groups.find((item) => item.primary.kind === next)?.primary.id || "");
        });
    const addLook = () => {
        const parentId = focusedGroup?.primary.id;
        if (!parentId) return;
        const location = currentLocation.current;
        const request = ++addLookRequest.current;
        void transition(() => {
            void listDramaCast(projectId)
                .then(({ cast: latest }) => {
                    if (request !== addLookRequest.current || currentLocation.current !== location) return;
                    const parent = latest.find((item) => item.id === parentId && item.kind === "character" && !item.parentId);
                    if (!parent) throw new Error("当前角色已变化，请刷新资产");
                    setCreatingLook(parent);
                })
                .catch((error) => message.error(error instanceof Error ? error.message : "读取角色失败"));
        });
    };
    const generateSelection = (items: DramaCast[]) => {
        const ids = new Set(items.map((item) => item.id));
        const location = currentLocation.current;
        const request = ++addLookRequest.current;
        void transition(() => {
            void listDramaCast(projectId)
                .then(({ cast: latest }) => {
                    if (request !== addLookRequest.current || currentLocation.current !== location) return;
                    const selected = latest.filter((item) => ids.has(item.id));
                    if (selected.length !== ids.size) throw new Error("所选形象已变化，请重新选择");
                    setBatchSelection(selected);
                })
                .catch((error) => message.error(error instanceof Error ? error.message : "读取形象失败"));
        });
    };
    return (
        <div className={`drama-asset-workspace project-assets${focused && focusedGroup ? "" : " is-asset-list"}`}>
            {batchSelection && productionRevision !== undefined ? (
                <CastBatchGenerate projectId={projectId} productionRevision={productionRevision} cast={batchSelection} restyleSegments title="生成所选形象" onClose={() => setBatchSelection(undefined)} onChanged={onChanged} />
            ) : null}
            {focused && focusedGroup ? (
                <AssetWorkspaceDetail
                    key={focusedGroup.id}
                    imageJobs={imageJobs}
                    projectId={projectId}
                    cast={focused}
                    group={focusedGroup}
                    groups={groups}
                    onSelect={select}
                    onKind={selectKind}
                    onAddLook={focusedGroup.primary.kind === "character" && !focusedGroup.primary.parentId && cast.filter((item) => item.parentId === focusedGroup.primary.id).length < 6 ? addLook : undefined}
                    tools={
                        <>
                            {focused.assetId ? (
                                <Button size="small" type="text" onClick={() => setUsage(focused)}>
                                    使用位置
                                </Button>
                            ) : null}
                            {detailTools}
                        </>
                    }
                    busy={editorActions?.castId === focused.id && editorActions.busy}
                    actions={{
                        ...(editorActions?.castId === focused.id ? { replaceImage: editorActions.replaceImage, pickImage: editorActions.pickImage } : {}),
                        editAsset: () => editMetadata(focusedGroup.primary, "name"),
                        editAppearance: editMetadata,
                        openCanvas: (item) => onOpenCanvas(item.id),
                        generateAppearances: productionRevision !== undefined ? generateSelection : undefined,
                    }}
                    ratio={focused.kind === "character" ? ratios.character : "16:9"}
                    editor={
                        <CastEditor
                            key={focused.id}
                            projectId={projectId}
                            productionRevision={productionRevision}
                            onOpenAffected={onOpenAffected}
                            cast={focused}
                            categories={castCategories(focused.kind, bases)}
                            parent={focused.parentId ? cast.find((item) => item.id === focused.parentId) : undefined}
                            looks={cast.filter((item) => item.parentId === focused.id)}
                            onChanged={onChanged}
                            onOpenCanvas={() => onOpenCanvas(focused.id)}
                            canvasOpening={canvasOpening === focused.id}
                            metadataRequest={metadataRequest}
                            onRegisterActions={setEditorActions}
                            onOpenModelSettings={onOpenModelSettings ? () => void transition(onOpenModelSettings) : undefined}
                        />
                    }
                />
            ) : (
                <>
                    <header className="drama-asset-library-head">
                        <div className="asset-type-tabs" role="tablist" aria-label="设定类型">
                            {(["character", "scene", "prop"] as const).map((value) => (
                                <button
                                    key={value}
                                    type="button"
                                    role="tab"
                                    className={kind === value ? "active" : ""}
                                    aria-selected={kind === value}
                                    onClick={() => {
                                        setKind(value);
                                        setCategory(undefined);
                                        setFilter("all");
                                        setSearch("");
                                    }}
                                >
                                    {CAST_KIND_LABEL[value]}
                                    <span className="drama-tab-count">{bases.filter((item) => item.kind === value).length}</span>
                                </button>
                            ))}
                        </div>
                        <Input className="drama-asset-search" aria-label="搜索资产名称" placeholder="搜索资产名称" prefix={<Search className="size-4" />} value={search} onChange={(event) => setSearch(event.target.value)} allowClear />
                        <div className="drama-asset-library-actions">
                            <Button onClick={() => setReferencesOpen(true)}>项目素材</Button>
                            <Button icon={<Link2 className="size-4" />} onClick={() => setImporting(true)}>
                                关联素材
                            </Button>
                            <Button icon={<Plus className="size-4" />} onClick={() => setCreating(true)}>
                                新增{CAST_KIND_LABEL[kind]}
                            </Button>
                            {assetsPending ? (
                                <Button type="primary" icon={<Play className="size-4" />} loading={releasing} onClick={onReleaseAssets}>
                                    {releaseLabel || "补齐全剧必备素材"}
                                </Button>
                            ) : null}
                        </div>
                    </header>
                    <div className="drama-asset-library-filters">
                        <Select
                            aria-label="筛选创作分类"
                            showSearch
                            optionFilterProp="label"
                            className="drama-category-filter"
                            allowClear
                            placeholder="全部创作分类"
                            value={category}
                            onChange={setCategory}
                            options={[{ value: "", label: "未分类" }, ...categories.map((name) => ({ value: name, label: name }))]}
                        />
                        <div className="drama-filters" role="group" aria-label="筛选">
                            {filters.map(([key, label, count]) => (
                                <button key={key} type="button" className={`drama-filter ${key === "failed" && count ? "is-alert" : ""}`} aria-pressed={filter === key} onClick={() => setFilter(key)}>
                                    {label}
                                    <b>{count}</b>
                                </button>
                            ))}
                        </div>
                        {kind === "character" ? (
                            <label>
                                <Switch size="small" checked={showLooks} onChange={setShowLooks} aria-label="展开全部造型" />
                                展开造型
                            </label>
                        ) : null}
                        {failed ? (
                            <Button type="text" icon={<Inbox className="size-4" />} onClick={onOpenInbox}>
                                失败原因 · {failed}
                            </Button>
                        ) : null}
                    </div>
                    <div className="drama-asset-library-scroll thin-scrollbar">
                        {list.length ? (
                            <AssetWorkspaceGrid imageJobs={imageJobs} groups={list.map((item) => groupsByMember.get(item.id)!)} showLooks={showLooks} onSelect={select} />
                        ) : (
                            <div className="drama-empty">
                                <UserRound className="size-7" />
                                <span>{query || category !== undefined || filter !== "all" ? "没有符合筛选的设定" : `暂无${CAST_KIND_LABEL[kind]}`}</span>
                            </div>
                        )}
                    </div>
                </>
            )}
            {creating ? (
                <CastCreateDialog
                    projectId={projectId}
                    initialKind={kind}
                    initialCategory={category}
                    cast={cast}
                    onClose={() => setCreating(false)}
                    onCreated={(item) => {
                        setKind(item.kind);
                        setCategory(undefined);
                        setFilter("all");
                        setSearch("");
                        onFocus(item.id);
                        onChanged();
                    }}
                />
            ) : null}
            {referencesOpen ? <ProjectReferences key={scope + projectId} projectId={projectId} onClose={() => setReferencesOpen(false)} /> : null}
            {usage ? <MaterialUsageModal asset={{ id: usage.assetId, title: [usage.name, usage.lookName].filter(Boolean).join(" · ") }} onClose={() => setUsage(undefined)} /> : null}
            {importing ? <CastProjectImport key={scope + projectId} projectId={projectId} productionRevision={productionRevision} currentCast={cast} onClose={() => setImporting(false)} onImported={onChanged} /> : null}
            {creatingLook ? (
                <CastLookCreateDialog
                    projectId={projectId}
                    character={creatingLook}
                    onClose={() => setCreatingLook(undefined)}
                    onCreated={(look) => {
                        // 路由会同步检查未保存内容，先卸载已保存的造型表单。
                        flushSync(() => setCreatingLook(undefined));
                        onChanged();
                        onFocus(look.id);
                    }}
                />
            ) : null}
        </div>
    );
}

export type CastEditorActions = { castId: string; busy: boolean; replaceImage: () => void; pickImage: () => void };

export function CastEditor({
    projectId,
    productionRevision,
    onOpenAffected,
    cast,
    categories,
    parent,
    looks,
    onChanged,
    onOpenCanvas,
    canvasOpening,
    metadataRequest,
    onRegisterActions,
    onOpenModelSettings,
}: {
    projectId: string;
    productionRevision?: number;
    onOpenAffected?: (item: DramaCastImpact["items"][number]) => void;
    cast: DramaCast;
    categories: string[];
    parent?: DramaCast;
    looks: DramaCast[];
    onChanged: () => void;
    onOpenCanvas: () => void;
    canvasOpening: boolean;
    metadataRequest?: CastMetadataRequest;
    onRegisterActions: (actions: CastEditorActions | undefined) => void;
    onOpenModelSettings?: () => void;
}) {
    const { message, modal } = useDramaApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const [baseline, setBaseline] = useState(cast);
    const [nativeEditorOpen, setNativeEditorOpen] = useState(false);
    const nativeTransition = useDramaLocalTransition();
    const summary = useQuery({ ...dramaSummaryQuery(projectId), enabled: false }).data;
    const [name, setName] = useState(cast.lookName || cast.name);
    const [category, setCategory] = useState(cast.category || "");
    const [aliases, setAliases] = useState(parseList(cast.aliasesJson));
    const [appearance, setAppearance] = useState(cast.appearance);
    const [description, setDescription] = useState(cast.description);
    const [voiceInstructions, setVoiceInstructions] = useState(cast.voiceInstructions);
    const [imageFields, setImageFields] = useState<CastImageFieldsValue>({ imagePrompt: cast.imagePrompt || "", imageStyleId: cast.imageStyleId || "", imageStyleName: cast.imageStyleName || "", imageStylePrompt: cast.imageStylePrompt || "" });
    const [promptTouched, setPromptTouched] = useState(false);
    const [from, setFrom] = useState<number | null>(cast.lookFromChapter || null);
    const [to, setTo] = useState<number | null>(cast.lookToChapter || null);
    const [restyle, setRestyle] = useState(true);
    const isLook = Boolean(cast.parentId);
    const impactQuery = useQuery({ queryKey: dramaKeys.castImpact(projectId, cast.id), queryFn: ({ signal }) => getDramaCastImpact(projectId, cast.id, signal) });
    const imageDirty = (["imagePrompt", "imageStyleId", "imageStyleName", "imageStylePrompt"] as const).some((key) => (imageFields[key] || "") !== (baseline[key] || ""));
    const contentDirty =
        imageDirty ||
        name !== (baseline.lookName || baseline.name) ||
        appearance !== baseline.appearance ||
        (!isLook && description !== baseline.description) ||
        voiceInstructions !== baseline.voiceInstructions ||
        aliases.join("|") !== parseList(baseline.aliasesJson).join("|") ||
        (isLook && ((from || 0) !== (baseline.lookFromChapter || 0) || (to || 0) !== (baseline.lookToChapter || 0)));
    const categoryDirty = !isLook && category.trim() !== (baseline.category || "");
    const dirty = contentDirty || categoryDirty;
    const stale = dirty && cast.revision > baseline.revision;
    const editKey = JSON.stringify({ projectId, castId: cast.id, name, category, aliases, appearance, description, voiceInstructions, imageFields, from, to, restyle });
    const currentEditKey = useRef(editKey);
    currentEditKey.current = editKey;
    const localDraft = useDramaLocalEdit(
        projectId,
        `cast:${cast.id}`,
        baseline,
        { ...baseline, ...(isLook ? { lookName: name } : { name, category, description }), appearance, aliasesJson: JSON.stringify(aliases), voiceInstructions, ...imageFields, lookFromChapter: from || 0, lookToChapter: to || 0 },
        dirty,
        (saved) => {
            if (saved.value.id !== cast.id || saved.baseline.id !== cast.id || typeof saved.value.appearance !== "string" || typeof saved.value.name !== "string" || typeof saved.baseline.revision !== "number") throw new Error("invalid draft");
            adoptFields(saved.value);
            setBaseline(saved.baseline);
        },
        { autoRestore: true },
    );
    const adoptFields = (value: DramaCast) => {
        setBaseline(value);
        setName(value.lookName || value.name);
        setCategory(value.category || "");
        setAliases(parseList(value.aliasesJson));
        setAppearance(value.appearance);
        setDescription(value.description);
        setVoiceInstructions(value.voiceInstructions);
        setImageFields({ imagePrompt: value.imagePrompt || "", imageStyleId: value.imageStyleId || "", imageStyleName: value.imageStyleName || "", imageStylePrompt: value.imageStylePrompt || "" });
        setPromptTouched(false);
        setFrom(value.lookFromChapter || null);
        setTo(value.lookToChapter || null);
    };
    const pendingFieldsSave = useRef<Promise<DramaCast> | null>(null);
    useEffect(() => {
        if (!dirty && !pendingFieldsSave.current && cast.revision >= baseline.revision) adoptFields(cast);
    }, [cast]);
    const fields = {
        ...(name !== (baseline.lookName || baseline.name) ? { name } : {}),
        ...(aliases.join("|") !== parseList(baseline.aliasesJson).join("|") ? { aliases } : {}),
        ...(appearance !== baseline.appearance ? { appearance } : {}),
        ...(!isLook && description !== baseline.description ? { description } : {}),
        ...(voiceInstructions !== baseline.voiceInstructions ? { voiceInstructions } : {}),
        ...Object.fromEntries((["imagePrompt", "imageStyleId", "imageStyleName", "imageStylePrompt"] as const).filter((key) => (imageFields[key] || "") !== (baseline[key] || "")).map((key) => [key, imageFields[key] || ""])),
        ...(categoryDirty ? { category: category.trim() } : {}),
    };
    const saveFields = () => {
        if (pendingFieldsSave.current) return pendingFieldsSave.current;
        if (stale) return Promise.reject(new Error("该设定已有新版本，已保留你的修改，请先核对"));
        if (!name.trim() || (appearance !== baseline.appearance && !appearance.trim())) return Promise.reject(new Error("名称和外观描述不能为空"));
        const savedKey = currentEditKey.current;
        const request = isLook
            ? updateDramaCastLook(projectId, cast.id, { lookName: name, appearance, ...imageFields, fromChapter: from || 0, toChapter: to || 0, restyleSegments: restyle, expectedRevision: baseline.revision }).then((result) => result.look)
            : updateDramaCast(projectId, cast.id, { ...fields, expectedRevision: baseline.revision }).then((result) => result.cast);
        const operation = request
            .then((value) => {
                if (currentEditKey.current !== savedKey) throw new Error("编辑内容已变化，本次未提交生成，当前修改仍保留");
                // 切换资产前提交服务端版本，避免离开检查再次拦截同一次保存。
                flushSync(() => adoptFields(value));
                void localDraft.clear().catch(() => {});
                return value;
            })
            .finally(() => {
                pendingFieldsSave.current = null;
            });
        pendingFieldsSave.current = operation;
        return operation;
    };
    const save = useMutation({
        mutationFn: async () => {
            await saveFields();
        },
        onSuccess: () => {
            message.success("设定已保存");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });
    useDramaEditParticipant(`cast:${projectId}:${cast.id}`, {
        changed: () => dirty || Boolean(pendingFieldsSave.current),
        save: async () => {
            await saveFields();
        },
        discard: () => {
            adoptFields(cast);
            void localDraft.clear().catch(() => {});
        },
        preserve: localDraft.preserve,
    });
    const lock = useMutation({ mutationFn: (locked: boolean) => updateDramaCast(projectId, cast.id, { locked, expectedRevision: cast.revision }), onSuccess: onChanged });
    const regenerate = useMutation({
        mutationFn: async () => {
            if (dirty) await saveFields();
            return regenerateDramaCast(projectId, cast.id, restyle);
        },
        onSuccess: (result) => {
            message.success(result.affectedSegments ? `正在重新生成参考图；${result.affectedSegments} 个剧情段的视频需重新生成` : "正在重新生成参考图");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "操作失败"),
    });
    // 上传或从素材库选的形象图直接成为参考图并锁定：不会被重新生成覆盖，剧情段视频按这张图生成。
    const fileRef = useRef<HTMLInputElement>(null);
    const [libraryOpen, setLibraryOpen] = useState(false);
    const libraryRevision = useRef(cast.revision);
    const imageAdopted = (result: Awaited<ReturnType<typeof setDramaCastImage>>) => {
        if (result.unchanged) message.info("已在使用这张图");
        else message.success(result.affectedSegments ? `已替换并锁定形象；${result.affectedSegments} 个剧情段的视频需重新生成` : "已替换并锁定形象，之后的剧情段视频按这张图生成");
        onChanged();
    };
    const upload = useMutation({
        mutationFn: async (file: File) => {
            const expectedRevision = cast.revision;
            const resource = await uploadResourceFile(file, "image", { fileName: file.name });
            return setDramaCastImage(projectId, cast.id, resource.id, restyle, undefined, { expectedRevision });
        },
        onSuccess: imageAdopted,
        onError: (error) => message.error(error instanceof Error ? error.message : "上传失败"),
    });
    // 素材库选图的失败由选择弹窗内联显示，这里只处理成功。
    const adoptLibraryImage = async (resourceId: string) => imageAdopted(await setDramaCastImage(projectId, cast.id, resourceId, restyle, undefined, { expectedRevision: libraryRevision.current }));
    const impact = impactQuery.data;
    const isCharacter = cast.kind === "character" && !isLook;
    const kindLabel = isLook ? "造型" : CAST_KIND_LABEL[cast.kind];
    const busy = save.isPending || regenerate.isPending || upload.isPending || mediaBusy(cast.imageStatus);
    const changingAsset = save.isPending || regenerate.isPending || upload.isPending;
    useEffect(() => {
        onRegisterActions({
            castId: cast.id,
            busy: changingAsset,
            replaceImage: () => fileRef.current?.click(),
            pickImage: () => {
                libraryRevision.current = cast.revision;
                setLibraryOpen(true);
            },
        });
        return () => onRegisterActions(undefined);
    }, [cast.id, cast.revision, changingAsset, onRegisterActions]);
    const promptPreview = useQuery({
        queryKey: ["drama-cast-image-prompt", projectId, cast.id, cast.revision, appearance, imageFields.imageStyleId, imageFields.imageStyleName, imageFields.imageStylePrompt],
        queryFn: () =>
            rebuildDramaCastImagePrompt(projectId, cast.id, {
                ...(appearance.trim() && appearance !== cast.appearance ? { appearance } : {}),
                imageStyleId: imageFields.imageStyleId || "",
                imageStyleName: imageFields.imageStyleName || "",
                imageStylePrompt: imageFields.imageStylePrompt || "",
            }),
        enabled: !imageFields.imagePrompt?.trim(),
        staleTime: Infinity,
        retry: false,
    });
    const visiblePrompt = imageFields.imagePrompt || (!promptTouched ? promptPreview.data?.imagePrompt : "") || "";
    const modelOverride = summary?.production.settings.models[cast.kind === "character" ? "characterImage" : cast.kind === "scene" ? "sceneImage" : "propImage"];
    const imageModel = dramaChoiceKey(modelOverride) ? modelOverride : summary?.production.settings.models.image;
    const imageRatio = cast.kind === "character" ? summary?.production.settings.assets?.characterRatio || "16:9" : "16:9";
    const imageResolution = summary?.production.settings.assets?.[cast.kind === "character" ? "resolution" : cast.kind === "scene" ? "sceneResolution" : "propResolution"];
    const parentReady = !isLook || (parent?.imageStatus === "ready" && Boolean(parent.imageResourceId));
    const action = useDramaActionPreview(
        projectId,
        `cast:${cast.id}`,
        platformIdentity && productionRevision !== undefined && !dirty && !cast.locked && parentReady
            ? { operation: "cast.regenerate", target: { castId: cast.id }, input: { onlySelected: true, restyleSegments: restyle }, expectedProductionRevision: productionRevision, expectedRevision: cast.revision, dispatchPolicy: "selected_only" }
            : null,
        onChanged,
    );
    const generate = async () => {
        try {
            if (platformIdentity) {
                if (dirty || pendingFieldsSave.current) {
                    const { assertCurrent, acceptSaved } = savedDramaGenerationGuard(() => currentEditKey.current);
                    await action.execute({
                        assertCurrent,
                        prepare: async () => {
                            const saved = await saveFields();
                            acceptSaved(
                                JSON.stringify({
                                    projectId,
                                    castId: cast.id,
                                    name: saved.lookName || saved.name,
                                    category: saved.category || "",
                                    aliases: parseList(saved.aliasesJson),
                                    appearance: saved.appearance,
                                    description: saved.description,
                                    voiceInstructions: saved.voiceInstructions,
                                    imageFields: { imagePrompt: saved.imagePrompt || "", imageStyleId: saved.imageStyleId || "", imageStyleName: saved.imageStyleName || "", imageStylePrompt: saved.imageStylePrompt || "" },
                                    from: saved.lookFromChapter || null,
                                    to: saved.lookToChapter || null,
                                    restyle,
                                }),
                            );
                            onChanged();
                            return readSavedDramaCastGeneration(projectId, saved.id, saved.revision, restyle, assertCurrent);
                        },
                    });
                } else await action.execute();
                message.success("本资产参考图已受理");
            } else regenerate.mutate();
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "提交失败");
        }
    };
    return (
        <>
            <CastAppearanceComposer
                castId={cast.id}
                prompt={visiblePrompt}
                onPromptChange={(value) => {
                    setPromptTouched(true);
                    setImageFields((current) => ({ ...current, imagePrompt: value }));
                }}
                disabled={busy}
                metadataRequest={metadataRequest}
                reference={
                    parent?.imageResourceId ? (
                        <span className="drama-composer-reference">
                            <span>主形象</span>
                            <MediaThumb resourceId={parent.imageResourceId} alt={parent.name} />
                        </span>
                    ) : undefined
                }
                modelLabel={imageModel?.label || imageModel?.modelKey || imageModel?.logicalModelId || "图片模型"}
                ratio={imageRatio}
                resolution={imageResolution}
                onModelSettings={onOpenModelSettings}
                onSave={() => save.mutate()}
                canSave={dirty && !stale && !busy && Boolean(name.trim()) && (appearance === baseline.appearance || Boolean(appearance.trim()))}
                saving={save.isPending}
                onGenerate={() => void generate()}
                canGenerate={!cast.locked && !stale && !busy && parentReady && Boolean(name.trim()) && Boolean(visiblePrompt.trim() || appearance.trim() || cast.description.trim()) && (!platformIdentity || (dirty ? action.canPrepare : action.canExecute))}
                generating={regenerate.isPending || action.busy}
                generateLabel={cast.imageResourceId ? "重新生成" : "生成参考图"}
                generateReason={!parentReady ? "请先生成或上传角色本体图" : cast.locked ? "形象已锁定，可在形象资料中解除" : undefined}
                onOpenCanvas={onOpenCanvas}
                canvasOpening={canvasOpening}
                notice={
                    <>
                        {localDraft.notice}
                        {stale ? (
                            <div role="alert" className="drama-sg-note is-error">
                                <p>该设定已有新版本，当前输入尚未覆盖。</p>
                                <Button size="small" onClick={() => setBaseline(cast)}>
                                    保留修改，基于当前版本核对
                                </Button>
                                <Button size="small" onClick={() => adoptFields(cast)}>
                                    载入当前版本
                                </Button>
                            </div>
                        ) : null}
                        {platformIdentity ? action.notice : null}
                    </>
                }
                metadata={
                    <>
                        <div className="drama-editor-row">
                            <span className="drama-eyebrow">{kindLabel}设定</span>
                            <label className="drama-switch-label">
                                <Lock className="size-3.5" />
                                锁定形象
                                <Switch size="small" checked={cast.locked} loading={lock.isPending} onChange={(checked) => lock.mutate(checked)} />
                            </label>
                        </div>
                        {isLook ? <p className="drama-editor-note">所属角色：{parent?.name || cast.name}</p> : null}
                        <Button onClick={() => void nativeTransition(() => setNativeEditorOpen(true))}>编辑资产资料与素材</Button>
                        <section className="drama-asset-advanced">
                            <h4>当前资产高级设置{imageDirty || voiceInstructions !== baseline.voiceInstructions ? " · 有修改" : ""}</h4>
                            <div className="drama-asset-advanced-fields">
                                {isLook ? (
                                    parent?.category && <p className="drama-editor-note">创作分类 · {parent.category}（随角色）</p>
                                ) : (
                                    <Field label="创作分类">
                                        <CastCategoryInput values={categories} value={category} disabled={busy} onChange={setCategory} />
                                    </Field>
                                )}
                                {isCharacter ? (
                                    <Field label="别名与称呼" hint="剧本里这些称呼都会归到此角色">
                                        <Select mode="tags" className="w-full" value={aliases} onChange={setAliases} tokenSeparators={[",", "，", "、"]} placeholder="输入后回车" open={false} suffixIcon={null} aria-label="别名与称呼" />
                                    </Field>
                                ) : null}
                                <div className="drama-editor-impact">
                                    <Checkbox checked={restyle} onChange={(event) => setRestyle(event.target.checked)}>
                                        将引用它的已有视频标记为待更新
                                    </Checkbox>
                                    {impact ? (
                                        <span>
                                            {impact.episodes} 集 · {impact.segments} 段
                                        </span>
                                    ) : null}
                                </div>
                                <CastImpactList projectId={projectId} castId={cast.id} onOpen={onOpenAffected} />

                                <CastImageFields hidePrompt projectId={projectId} castId={cast.id} appearance={appearance} value={imageFields} disabled={busy} onChange={(patch) => setImageFields((current) => ({ ...current, ...patch }))} />
                                {isLook ? (
                                    <Field label="默认适用章节" hint="留空表示不限，按本季原著章节设置">
                                        <div className="drama-look-form-range">
                                            <InputNumber aria-label="造型起始章" min={0} precision={0} value={from} placeholder="起始章" disabled={busy} onChange={setFrom} />
                                            <span>至</span>
                                            <InputNumber aria-label="造型结束章" min={0} precision={0} value={to} placeholder="结束章" disabled={busy} onChange={setTo} />
                                        </div>
                                    </Field>
                                ) : null}
                                {isCharacter ? (
                                    <Field label="声线" hint="写进视频提示词，由视频模型生成对白">
                                        <Input value={voiceInstructions} placeholder="少年音，坚毅，语速偏快" onChange={(event) => setVoiceInstructions(event.target.value)} aria-label="声线" />
                                    </Field>
                                ) : null}
                                {isCharacter ? (
                                    <Field label="声音样本" hint="支持参考音频的视频模型会在该角色开口的剧情段带上这段声音">
                                        <CastVoiceField projectId={projectId} cast={cast} restyle={restyle} onChanged={onChanged} />
                                    </Field>
                                ) : null}
                                {isCharacter ? <CastLooks projectId={projectId} productionRevision={productionRevision} character={cast} looks={looks} restyle={restyle} onChanged={onChanged} /> : null}
                            </div>
                        </section>
                        {isLook ? (
                            <Button
                                danger
                                className="drama-editor-wide"
                                icon={<Trash2 className="size-4" />}
                                disabled={busy}
                                onClick={() =>
                                    modal.confirm({
                                        title: `删除造型「${cast.lookName}」？`,
                                        content: "引用这套造型的镜头将回到角色基础造型。",
                                        okText: "删除造型",
                                        cancelText: "取消",
                                        onOk: async () => {
                                            await deleteDramaCastLook(projectId, cast.id, restyle, { expectedRevision: cast.revision, parentRevision: parent?.revision });
                                            onChanged();
                                        },
                                    })
                                }
                            >
                                删除造型
                            </Button>
                        ) : null}
                    </>
                }
            />
            {nativeEditorOpen ? <DramaNativeAssetEditor cast={cast} allCast={[...(parent ? [parent] : []), cast, ...looks]} onClose={() => setNativeEditorOpen(false)} onChanged={onChanged} /> : null}
            {libraryOpen ? <CastLibraryPicker projectId={projectId} open={libraryOpen} cast={cast} onClose={() => setLibraryOpen(false)} onPick={adoptLibraryImage} /> : null}
            <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                className="hidden"
                aria-label={`上传${cast.name}的形象图`}
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = "";
                    if (!file) return;
                    if (!file.type.startsWith("image/")) {
                        message.warning("请选择 PNG、JPG 或 WebP 图片");
                        return;
                    }
                    if (file.size > 20 * 1024 * 1024) {
                        message.warning("图片不超过 20MB");
                        return;
                    }
                    upload.mutate(file);
                }}
            />
        </>
    );
}

const APPEARANCE_LABEL: Record<DramaCastKind, string> = { character: "外貌描述", prop: "外形描述", scene: "环境描述" };

function Field({ label, hint, children, className = "" }: { label: string; hint?: string; children: ReactNode; className?: string }) {
    return (
        <div className={`drama-field ${className}`}>
            <div className="drama-field-label">
                <span>{label}</span>
                {hint ? <small>{hint}</small> : null}
            </div>
            {children}
        </div>
    );
}

// ===== 制作设置 =====

const CAPABILITY_META: Record<DramaCapability, { label: string; hint: string }> = {
    text: { label: "默认文本", hint: "分集规划，及没有单独指定模型的文字步骤" },
    image: { label: "默认图片", hint: "没有单独指定模型的参考图" },
    video: { label: "剧情段视频", hint: "每段一个带对白与音效的视频，可按段换模型" },
};
const CONCURRENCY = [2, 4, 6, 8, 12, 16];
const DEFAULT_TEXT_THINKING: DramaTextThinking = {};
type SettingsDraft = DramaSettingsSnapshot & { revision: number };
type SettingsUpdate = Partial<DramaSettings> | ((settings: DramaSettings) => Partial<DramaSettings>);

export const SettingsPanel = memo(function SettingsPanel({
    projectId,
    production,
    novel,
    episodeCount,
    awaitingMediaCount,
    cast,
    onChanged,
    section = "models",
    onSectionChange,
    onOpenAssets,
    episodes = [],
    onLocate,
}: {
    projectId: string;
    production: DramaProductionView;
    novel: boolean;
    episodeCount: number;
    awaitingMediaCount: number;
    cast: DramaCast[];
    onChanged: () => void;
    section?: "models" | "storyboard" | "consistency" | "execution" | "tools";
    onSectionChange?: (section: "models" | "storyboard" | "consistency" | "execution" | "tools") => void;
    onOpenAssets?: () => void;
    episodes?: DramaSummary["episodes"];
    onLocate?: (target: SettingsImpactLocation) => void;
}) {
    const { message } = useDramaApp();
    const queryClient = useQueryClient();
    const { settings: current, revision: currentRevision, budgetMicrocredits } = production;
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const cap = production.runBudgetMaxPoints;
    const balance = useDramaRunBudget(projectId, cap);
    const [draft, setDraft] = useState<SettingsDraft | null>(null);
    const [schemesOpen, setSchemesOpen] = useState(false);
    const schemesTrigger = useRef<HTMLButtonElement>(null);
    const source = useMemo(() => ({ revision: currentRevision, settings: current, budgetMicrocredits }), [currentRevision, current, budgetMicrocredits]);
    const settingsRead = useRef(source);
    const currentSettingsJson = useMemo(() => JSON.stringify(current), [current]);
    const { settings, budgetMicrocredits: budgetMicro, revision } = draft || source;
    const savedImpact = useSavedSettingsImpact(projectId, current);
    const impactBefore = savedImpact.before || source.settings;
    const impacts = dramaSettingsImpact(impactBefore, settings);
    const changeDraft = useCallback(
        (update: (base: SettingsDraft) => Partial<SettingsDraft>) => {
            setDraft((previous) => {
                if (!previous) settingsRead.current = source;
                const base = previous || source;
                const next = { ...base, ...update(base) };
                return next.budgetMicrocredits === source.budgetMicrocredits && (next.settings === source.settings || JSON.stringify(next.settings) === currentSettingsJson) ? null : next;
            });
        },
        [source, currentSettingsJson],
    );
    const setSettings = useCallback((update: SettingsUpdate) => changeDraft(({ settings }) => ({ settings: { ...settings, ...(typeof update === "function" ? update(settings) : update) } })), [changeDraft]);
    const setBudget = (credits: number) => changeDraft(() => ({ budgetMicrocredits: Math.max(0, Math.round(credits * 1_000_000)) }));
    const dirty = draft !== null;
    const stale = dirty && revision !== source.revision;
    const localDraft = useDramaLocalEdit(projectId, "settings", draft ? settingsRead.current : source, draft || source, dirty, (saved) => {
        if (!saved.value.settings?.models || typeof saved.value.revision !== "number" || saved.value.revision !== saved.baseline.revision) throw new Error("invalid settings draft");
        settingsRead.current = saved.baseline;
        setDraft(saved.value);
    });
    const pendingSettingsSave = useRef<Promise<DramaSummary> | null>(null);
    const save = useMutation({
        mutationFn: () => {
            const pending = updateDramaSettings(projectId, { settings, budgetMicrocredits: cap || platformIdentity ? undefined : budgetMicro, expectedRevision: revision });
            pendingSettingsSave.current = pending;
            return pending;
        },
        onSuccess: async (result) => {
            try {
                await savedImpact.remember(source.settings, result.production.settings);
            } catch {
                message.warning("设置已保存，但本机影响摘要未能保留；请在对应内容核对新配置。");
            }
            queryClient.setQueryData(dramaKeys.summary(projectId), result);
            setDraft(null);
            void localDraft.clear().catch(() => {});
            message.success("设置已保存，新任务会使用新配置");
            onChanged();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
        onSettled: () => {
            pendingSettingsSave.current = null;
        },
    });
    useDramaEditParticipant(`settings:${projectId}`, {
        changed: () => dirty || save.isPending,
        save: async () => {
            if (pendingSettingsSave.current) {
                await pendingSettingsSave.current;
                return;
            }
            if (stale) throw new Error("作品设置已有更新，请先核对当前版本");
            if (dirty) await save.mutateAsync();
        },
        discard: () => {
            setDraft(null);
            void localDraft.clear().catch(() => {});
        },
        preserve: localDraft.preserve,
    });
    const contentRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        contentRef.current?.scrollTo({ top: 0 });
    }, [section]);
    const catalog = useDramaModelCatalog(true, "video").data;
    const videoOptions = catalog?.options.video;
    const videoOptionFor = useCallback(
        (choice?: DramaModelChoice) => {
            const key = dramaChoiceKey(choice);
            return videoOptions?.find((option) => dramaChoiceKey(option.choice) === key);
        },
        [videoOptions],
    );
    const videoOption = useMemo(() => videoOptionFor(settings.models.video), [videoOptionFor, settings.models.video]);
    // 角色参考图用单独指定的模型，没有就用默认图片模型；参考图方案按它检查角色画幅。
    const characterImageKey = dramaChoiceKey(settings.models.characterImage) || dramaChoiceKey(settings.models.image);
    const imageOptions = catalog?.options.image;
    const imageOption = useMemo(() => imageOptions?.find((option) => dramaChoiceKey(option.choice) === characterImageKey), [imageOptions, characterImageKey]);
    const videoRatioProblem = dramaVideoRatioIssue(videoOption, current.aspectRatio);
    const videoResolutionProblem = dramaVideoResolutionIssue(videoOption, settings.videoResolution);
    const setModels = useCallback((patch: Partial<DramaSettings["models"]>) => setSettings((settings) => ({ models: { ...settings.models, ...patch } })), [setSettings]);
    const setModelChoice = (capability: DramaCapability, choice: DramaModelChoice) => {
        if (capability !== "video") {
            setModels({ [capability]: choice });
            return;
        }
        // 视频模型与分辨率一起更新：新模型支持就保留，不支持就清空，按新模型默认档出片。
        const next = videoOptionFor(choice);
        setSettings((settings) => ({ models: { ...settings.models, video: choice }, videoResolution: dramaResolutionAfterModelChange(next, settings.videoResolution) }));
    };
    const setStoryboard = useCallback((storyboard: DramaSettings["storyboard"]) => setSettings({ storyboard }), [setSettings]);
    const setEpisodeSeconds = useCallback((episodeSeconds: number) => setSettings({ episodeSeconds }), [setSettings]);
    const setSkill = useCallback((step: DramaSkillStep, value?: DramaSkillRef) => setSettings({ [`${step}Skill`]: value }), [setSettings]);
    const setDirectorPreset = useCallback((preset: DramaStepSkills) => setSettings({ bibleSkill: preset.bible, planSkill: preset.plan, scriptSkill: preset.script, promptSkill: preset.prompt }), [setSettings]);
    const setThinking = useCallback((step: keyof DramaTextThinking, level: ThinkingRequest) => setSettings((settings) => ({ textThinking: { ...settings.textThinking, [step]: level === "auto" ? undefined : level } })), [setSettings]);
    const setAssets = useCallback((assets: DramaAssetSettings) => setSettings({ assets }), [setSettings]);
    const setAssetResolution = useCallback((field: DramaAssetResolutionField, value?: string) => setSettings((settings) => ({ assets: { ...settings.assets, [field]: value } })), [setSettings]);
    const setWorldNotes = useCallback((worldNotes: string) => setSettings({ worldNotes }), [setSettings]);
    const { bibleSkill, planSkill, scriptSkill, promptSkill, assets, stylePrompt } = settings;
    const skills = useMemo(() => ({ bible: bibleSkill, plan: planSkill, script: scriptSkill, prompt: promptSkill }), [bibleSkill, planSkill, scriptSkill, promptSkill]);
    const { resolution, propResolution, sceneResolution } = assets || {};
    const hasAssets = Boolean(assets);
    const assetResolutions = useMemo(() => (hasAssets ? { resolution, propResolution, sceneResolution } : undefined), [hasAssets, resolution, propResolution, sceneResolution]);
    const continuity: DramaVideoContinuity = settings.videoContinuity || "tail_frame";
    const samples = useMemo(() => {
        const samples: Partial<Record<DramaCastKind, DramaCast>> = {};
        for (const item of cast) {
            if (!samples[item.kind] && item.appearance) samples[item.kind] = item;
        }
        return samples;
    }, [cast]);
    const previewSample = useMemo(
        () => ({
            style: stylePrompt,
            characterName: samples.character?.name,
            characterAppearance: samples.character?.appearance,
            sceneName: samples.scene?.name,
            sceneAppearance: samples.scene?.appearance,
            propName: samples.prop?.name,
            propAppearance: samples.prop?.appearance,
        }),
        [samples, stylePrompt],
    );
    const spent = production.spentMicrocredits;
    const held = production.heldMicrocredits || 0;
    const schemeSnapshot = useMemo(() => ({ settings, budgetMicrocredits: budgetMicro }), [settings, budgetMicro]);
    const applyScheme = (snapshot: DramaSettingsSnapshot) => {
        changeDraft(() => snapshot);
    };
    // 预算占用与后端判断同一口径：已扣费加冻结中的订单。
    return (
        <div className="drama-view drama-settings-page">
            <section className="drama-view-main">
                {localDraft.notice}
                <div className="drama-view-head">
                    <h2 className="drama-view-title">制作设置</h2>
                    <span className="drama-view-sub" role="status">
                        {stale ? "作品设置已有更新。已保留你的输入，可对照后载入最新设置。" : dirty ? "有未保存的修改" : "修改只影响之后新开始的任务"}
                    </span>
                    <div className="ml-auto flex gap-2">
                        <Button disabled={!dirty} onClick={() => setDraft(null)}>
                            {stale ? "载入最新设置" : "还原"}
                        </Button>
                        <Button ref={schemesTrigger} icon={<BookCopy className="size-4" />} aria-haspopup="dialog" aria-expanded={schemesOpen} disabled={save.isPending} onClick={() => setSchemesOpen(true)}>
                            设置方案
                        </Button>
                        <Button type="primary" disabled={!dirty || stale} loading={save.isPending} onClick={() => save.mutate()}>
                            保存设置
                        </Button>
                    </div>
                </div>
                <div className="drama-settings-body">
                    <aside className="drama-settings-sidebar thin-scrollbar">
                        <nav className="drama-settings-sections" aria-label="制作设置分类">
                            {(
                                [
                                    ["models", "模型与技能"],
                                    ["storyboard", "分镜规则"],
                                    ["consistency", "参考与一致性"],
                                    ["execution", "执行与重试"],
                                ] as const
                            ).map(([key, label]) => (
                                <button key={key} type="button" aria-pressed={(section === "tools" ? "models" : section) === key} onClick={() => onSectionChange?.(key)}>
                                    {label}
                                </button>
                            ))}
                        </nav>
                        <section className="drama-settings-summary" aria-label="作品与预算">
                            <strong>作品</strong>
                            <dl className="drama-cfg-kv">
                                <div>
                                    <dt>画幅</dt>
                                    <dd>{current.aspectRatio}</dd>
                                </div>
                                <div>
                                    <dt>风格</dt>
                                    <dd title={current.styleName}>{current.styleName || "—"}</dd>
                                </div>
                                <div>
                                    <dt>对白</dt>
                                    <dd>{current.language}</dd>
                                </div>
                            </dl>
                            <strong>整剧预算</strong>
                            {cap ? (
                                <>
                                    <span>{cap} 积分</span>
                                    <div className="drama-settings-budget">{balance}</div>
                                </>
                            ) : platformIdentity ? (
                                <p>未绑定整剧预算，已有内容仍可编辑。</p>
                            ) : (
                                <>
                                    <InputNumber className="!w-full" min={0} value={budgetMicro / 1_000_000} onChange={(value) => setBudget(value || 0)} suffix="积分" aria-label="预算上限" />
                                    <p>
                                        已用 {formatCredits(spent)} · 冻结 {formatCredits(held)}
                                    </p>
                                </>
                            )}
                        </section>
                    </aside>
                    <DramaSettingsSchemes
                        open={schemesOpen}
                        onClose={() => setSchemesOpen(false)}
                        afterClose={() => schemesTrigger.current?.focus({ preventScroll: true })}
                        current={schemeSnapshot}
                        canEditGrouping={novel && !production.planDone}
                        onApply={applyScheme}
                    />
                    <div ref={contentRef} className="drama-view-scroll thin-scrollbar drama-settings-content" data-section={section === "tools" ? "models" : section}>
                        {production.status !== "draft" && (
                            <section className="drama-settings-impact" role="status" aria-label="设置变更影响">
                                <strong>{impacts.length ? (dirty ? "应用新配置，需要重做哪些内容" : "设置已保存，已有结果保持") : "已有制作内容不会自动改变"}</strong>
                                {impacts.length ? (
                                    <ul>
                                        {impacts.map((text) => (
                                            <li key={text}>{text}</li>
                                        ))}
                                    </ul>
                                ) : (
                                    <p>修改模型、分镜规则或参考图方案后，如需用于已有内容，请在对应资产、分集或剧情段重新生成。保存设置只更新后续任务的配置。</p>
                                )}
                                {impacts.length > 0 && <p>保存不会启动生成、覆盖旧结果或增加预算；正在执行的任务继续使用原配置。</p>}
                                {impacts.length > 0 && <SettingsImpactObjects projectId={projectId} before={impactBefore} after={settings} cast={cast} episodes={episodes} onLocate={onLocate} />}
                            </section>
                        )}
                        <div className="drama-cfg">
                            <div className="drama-cfg-main">
                                <div data-settings-section="execution">
                                    <EpisodeModeCard production={production} settings={settings} novel={novel} episodeCount={episodeCount} onChange={setSettings} />
                                </div>
                                <section className="drama-cfg-card" data-settings-section="storyboard">
                                    <SettingsTitle title="分镜规则" detail="对之后改编的集生效；已改编的集可在剧本页“重新改编”" icon={<Clapperboard className="size-4" />} />
                                    <NovelDialogueField value={settings.novelDialogueMode} onChange={(novelDialogueMode) => setSettings({ novelDialogueMode })} />
                                    <StoryboardRules
                                        value={settings.storyboard}
                                        onChange={setStoryboard}
                                        episodeSeconds={settings.episodeSeconds}
                                        onEpisodeSecondsChange={setEpisodeSeconds}
                                        maxVideoSeconds={videoOption?.maxVideoSeconds}
                                        videoDuration={videoOption?.videoDuration}
                                        videoModelLabel={settings.models.video?.label}
                                        bare
                                    />
                                </section>
                                <section className="drama-cfg-card" data-settings-section="models">
                                    <SettingsTitle title="文字步骤" detail="每一步可以单独设置思考意图、文本模型和写作技能；思考等级按实际使用模型的能力归一化，对之后执行的步骤生效" icon={<ScrollText className="size-4" />} />
                                    <DramaTextSteps
                                        models={settings.models}
                                        onModelsChange={setModels}
                                        skills={skills}
                                        onSkillChange={setSkill}
                                        onDirectorPreset={setDirectorPreset}
                                        textThinking={settings.textThinking || DEFAULT_TEXT_THINKING}
                                        onThinkingChange={setThinking}
                                    />
                                </section>
                                <section className="drama-cfg-card" data-settings-section="consistency">
                                    <SettingsTitle title="参考图" detail="参考图随剧情段视频请求一起发送，是人物与道具保持一致的锚点；角色、道具、场景可以用不同的图片模型与分辨率，修改只影响之后生成的参考图" icon={<UsersRound className="size-4" />} />
                                    <DramaAssetImageModels models={settings.models} onModelsChange={setModels} resolutions={assetResolutions} onResolutionChange={setAssetResolution} />
                                    <AssetSchemePicker value={assets} onChange={setAssets} sample={previewSample} imageModel={imageOption} />
                                    <div className="drama-settings-regen">
                                        <div>
                                            <strong>已有参考图保持不变</strong>
                                            <span>保存设置后，在作品资产选择具体资产重新生成；已有结果和锁定素材保留。</span>
                                        </div>
                                        {onOpenAssets && <Button onClick={onOpenAssets}>查看资产</Button>}
                                    </div>
                                </section>
                                <section className="drama-cfg-card" data-settings-section="models">
                                    <SettingsTitle title="制作模型" detail="只列出平台可无人值守执行的模型" icon={<Cpu className="size-4" />} />
                                    <div className="drama-cfg-models">
                                        {(Object.keys(CAPABILITY_META) as DramaCapability[]).map((capability) => (
                                            <div key={capability} className="drama-cfg-model">
                                                <div className="drama-cfg-model-label">
                                                    <strong>{CAPABILITY_META[capability].label}</strong>
                                                    <small>{CAPABILITY_META[capability].hint}</small>
                                                </div>
                                                <DramaModelPicker
                                                    capability={capability}
                                                    value={settings.models[capability]}
                                                    aspectRatio={current.aspectRatio}
                                                    placeholder={`选择${CAPABILITY_META[capability].label}模型`}
                                                    onChange={(choice) => setModelChoice(capability, choice)}
                                                />
                                            </div>
                                        ))}
                                        <div className="drama-cfg-model">
                                            <div className="drama-cfg-model-label">
                                                <strong>视频分辨率</strong>
                                                <small>对之后提交的剧情段视频生效</small>
                                            </div>
                                            <VideoResolutionField option={videoOption} value={settings.videoResolution} onChange={(videoResolution) => setSettings({ videoResolution })} />
                                        </div>
                                    </div>
                                    {videoRatioProblem ? <p className="drama-cfg-note">当前视频模型{videoRatioProblem}，剧情段视频无法提交，请换模型。</p> : null}
                                    {videoResolutionProblem ? (
                                        <p className="drama-cfg-note">
                                            当前视频模型{videoResolutionProblem}，实际按模型默认{videoOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(videoOption.defaultVideoResolution)}` : ""}出片。
                                        </p>
                                    ) : null}
                                    {videoOption?.generateAudio === false ? <p className="drama-cfg-note">当前视频模型不同步生成声音，剧情段视频没有对白与音效。</p> : null}
                                </section>
                            </div>
                            <aside className="drama-cfg-side">
                                <section className="drama-cfg-card" data-settings-section="execution">
                                    <SettingsTitle title="制作方式" detail={current.mediaMode === "manual" ? "分步制作" : "全自动制作"} />
                                    <p className="drama-cfg-note">在分集卡片或制片台执行当前阶段，也可从“更多”启动本集自动制作，从“全剧操作”启动全剧。自动推进至视频片段，成片在剪辑区整理。保存设置不会启动任务。</p>
                                </section>
                                <section className="drama-cfg-card" data-settings-section="consistency">
                                    <WorldNotesField value={settings.worldNotes || ""} extracted={production.extractedWorld} onChange={setWorldNotes} />
                                    <DramaSoundField value={settings.soundMode || "as_written"} supported={videoOption?.generateAudio} onChange={(soundMode) => setSettings({ soundMode })} />
                                </section>
                                <section className="drama-cfg-card" data-settings-section="consistency">
                                    <SettingsTitle title="段落衔接" detail="决定同一集的剧情段能否同时生成" />
                                    <CompactRadios
                                        label="段落衔接"
                                        value={continuity}
                                        options={(Object.keys(VIDEO_CONTINUITY_LABEL) as DramaVideoContinuity[]).map((mode) => ({ value: mode, ...VIDEO_CONTINUITY_LABEL[mode] }))}
                                        onChange={(videoContinuity) => setSettings({ videoContinuity })}
                                    />
                                    {continuity !== "parallel" && videoOption && !videoOption.tailFrameChain ? <p className="drama-cfg-note">当前模型无法使用上段尾帧，请改用并行出片或更换模型。</p> : null}
                                    {continuity !== (current.videoContinuity || "tail_frame") ? <p className="drama-cfg-note">已写好的段视频提示词按原方式撰写，切换后可在剧情段里重新撰写；已提交的视频会做完。</p> : null}
                                </section>
                                <section className="drama-cfg-card" data-settings-section="execution">
                                    <SettingsTitle title="失败自动重试" detail="参考图与视频；新派发的任务使用此配置" icon={<RefreshCw className="size-4" />} />
                                    <Select
                                        aria-label="自动重试次数"
                                        className="!w-full"
                                        value={settings.mediaRetries ?? 3}
                                        options={[0, 1, 2, 3, 4, 5].map((value) => ({ value, label: value === 0 ? "关闭自动重试" : `最多重试 ${value} 次${value === 3 ? "（推荐）" : ""}` }))}
                                        onChange={(mediaRetries) => setSettings({ mediaRetries })}
                                    />
                                    <p className="drama-cfg-note">明确失败后依次等待 5、15、30 秒再试，之后每次等待 30 秒；始终使用原预算。次数用尽后进入顶部“需处理”，可修正原因后继续。</p>
                                    <p className="drama-cfg-note">超时但结果未明时继续查询原任务；已有结果只恢复保存，不重复生成。额度不足、参数或权限错误需要先处理。保存不会重试历史失败任务。</p>
                                </section>
                                <section className="drama-cfg-card" data-settings-section="execution">
                                    <SettingsTitle title="同时生成数" detail="文字、参考图、段视频分别计算，受账号并发上限约束" />
                                    <div className="drama-tabs drama-cfg-seg" role="radiogroup" aria-label="同时生成数">
                                        {[...new Set([...CONCURRENCY, settings.concurrency])]
                                            .sort((left, right) => left - right)
                                            .map((value) => (
                                                <button key={value} type="button" role="radio" className="drama-tab" aria-checked={settings.concurrency === value} onClick={() => setSettings({ concurrency: value })}>
                                                    {value}
                                                </button>
                                            ))}
                                    </div>
                                </section>
                                <section className="drama-cfg-card" data-settings-section="consistency">
                                    <SettingsTitle title="每段最多参考图" detail="自动取参考图时的上限，人物优先；0 为按视频模型上限" />
                                    <InputNumber className="!w-full" min={0} max={20} precision={0} value={settings.referenceLimit || 0} onChange={(value) => setSettings({ referenceLimit: value || 0 })} suffix="张" aria-label="每段最多参考图" />
                                    <p className="drama-cfg-note">超出的设定按文字描述生成，不附图。个别段需要更多参考图时，在剧情段弹窗里手动指定，只受模型上限约束。</p>
                                </section>
                            </aside>
                        </div>
                    </div>
                </div>
            </section>
        </div>
    );
});

const EPISODE_MODE_OPTIONS: Array<{ value: DramaEpisodeMode; title: string; detail: string }> = [
    { value: "chapter", title: "按章分集", detail: "按章节顺序固定分集，每 N 章一集" },
    { value: "auto", title: "模型自动分集", detail: "按剧情把章节规划成集，可合并或拆分章节" },
];

/**
 * 分集方式：只影响还没分集的章节。分集完成后已有的集可能写好了剧本，不再重新分组，
 * 之后用“逐集追加”继续；剧本与分镜作品总是每章一集。
 */
function EpisodeModeCard({
    production,
    settings,
    novel,
    episodeCount,
    onChange,
}: {
    production: Pick<DramaProductionView, "planDone" | "planCursor" | "chapterCount">;
    settings: DramaSettings;
    novel: boolean;
    episodeCount: number;
    onChange: (patch: Pick<DramaSettings, "episodeMode" | "chaptersPerEpisode">) => void;
}) {
    const editable = novel && !production.planDone;
    const mode = settings.episodeMode || (production.planDone ? undefined : "auto");
    const perEpisode = settings.chaptersPerEpisode || 1;
    const current = !novel ? "每章一集（剧本与分镜按标题分集）" : settings.episodeMode === "chapter" ? (perEpisode > 1 ? `按章分集 · 每 ${perEpisode} 章一集` : "按章分集 · 每章一集") : settings.episodeMode === "auto" ? "模型自动分集" : "已分集";
    return (
        <section className="drama-cfg-card">
            <SettingsTitle title="分集方式" detail={editable ? "只影响还没分集的章节，保存后下一轮调度生效" : "分集已完成，不能再调整；之后可在制作台逐集追加新的一集"} icon={<Film className="size-4" />} />
            {editable ? (
                <div className="grid gap-3">
                    <CompactRadios label="分集方式" value={mode || "auto"} options={EPISODE_MODE_OPTIONS} onChange={(value) => onChange({ episodeMode: value, chaptersPerEpisode: value === "chapter" ? perEpisode : undefined })} />
                    {mode === "chapter" ? <EpisodeGroupField value={perEpisode} onChange={(value) => onChange({ episodeMode: "chapter", chaptersPerEpisode: value })} chapterCount={Math.max(0, production.chapterCount - production.planCursor)} /> : null}
                    {production.planCursor > 0 ? (
                        <p className="drama-cfg-note">
                            前 {production.planCursor} 章已分成 {episodeCount} 集，保持不变。
                        </p>
                    ) : null}
                </div>
            ) : (
                <p className="drama-cfg-note">
                    {current} · 共 {production.chapterCount} 章 {episodeCount} 集
                </p>
            )}
        </section>
    );
}

/** 侧栏里的紧凑单选列表：一行标题，说明作为次要文字，选中态只改边框和底色。 */
function CompactRadios<V extends string>({ label, value, options, onChange }: { label: string; value: V; options: Array<{ value: V; title: string; detail: string }>; onChange: (value: V) => void }) {
    return (
        <div className="drama-cfg-radios" role="radiogroup" aria-label={label}>
            {options.map((option) => (
                <button key={option.value} type="button" role="radio" aria-checked={value === option.value} className="drama-cfg-radio" onClick={() => onChange(option.value)}>
                    <span className="drama-radio" aria-hidden />
                    <span className="min-w-0">
                        <strong>{option.title}</strong>
                        <small>{option.detail}</small>
                    </span>
                </button>
            ))}
        </div>
    );
}

function SettingsTitle({ title, detail, icon }: { title: string; detail?: string; icon?: ReactNode }) {
    return (
        <div className="drama-settings-title">
            <h3>
                {icon}
                {title}
            </h3>
            {detail ? <span>{detail}</span> : null}
        </div>
    );
}
