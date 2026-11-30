import { useRef, useState, type ReactNode } from "react";
import { App, Button, Dropdown, Input, Popover } from "antd";
import { ArrowDown, ArrowUp, Box, Check, ChevronDown, ImageIcon, Layers, LayoutGrid, Library, List, ListFilter, PanelLeftClose, Pencil, Plus, RotateCcw, Search, Settings2, Trash2, Upload, Users, ZoomIn } from "lucide-react";

import { CanvasImagePreview } from "@/components/canvas/canvas-image-preview";
import type { DramaCast, DramaSegment, DramaSegmentReferencePatch, DramaShot } from "@/services/api/drama";
import { uploadResourceFile } from "@/services/api/resources";
import { MediaThumb, parseList } from "../drama-shared";
import { CastLibraryPicker } from "./cast-library-picker";
import { CastVoicePreview } from "./cast-voice";
import { referenceMissingReason } from "./segment-parts";

const ASSET_KINDS = ["character", "scene", "prop"] as const;
const KIND_LABEL = { character: "人物", scene: "场景", prop: "道具", image: "附加图片" };
const COMPACT_KIND_LABEL = { character: "角色", scene: "场景", prop: "道具", image: "素材" };
const KIND_ICON = { character: Users, scene: Layers, prop: Box, image: ImageIcon };
type AssetKind = keyof typeof KIND_LABEL;
type Reference = DramaSegment["request"]["references"][number];

function moved<T>(items: T[], from: number, to: number) {
    const result = [...items];
    const [item] = result.splice(from, 1);
    result.splice(to, 0, item);
    return result;
}

function castName(cast: DramaCast) {
    return `${cast.name}${cast.lookName ? ` · ${cast.lookName}` : ""}`;
}

/** 分组只改变展示；保存的 ID 顺序仍是提示词编号和模型发送顺序。 */
export function ReferenceBoard({
    segment,
    shots,
    castById,
    busy: saving,
    onSave,
    onOpenCast,
    compact = false,
    onCollapse,
}: {
    segment: DramaSegment;
    shots: DramaShot[];
    castById: Map<string, DramaCast>;
    busy: boolean;
    onSave: (patch: DramaSegmentReferencePatch) => Promise<unknown>;
    onOpenCast: (id: string) => void;
    compact?: boolean;
    onCollapse?: () => void;
}) {
    const { message } = App.useApp();
    const [menuOpen, setMenuOpen] = useState(false);
    const [advanced, setAdvanced] = useState(false);
    const [kindFilter, setKindFilter] = useState<AssetKind | "all">("all");
    const [scope, setScope] = useState<"current" | "all">("current");
    const [searchOpen, setSearchOpen] = useState(false);
    const [query, setQuery] = useState("");
    const [grid, setGrid] = useState(false);
    const [closedGroups, setClosedGroups] = useState<Set<AssetKind>>(() => new Set());
    const [libraryOpen, setLibraryOpen] = useState(false);
    const [uploading, setUploading] = useState(false);
    const [voiceDraft, setVoiceDraft] = useState<string[] | null>(null);
    const [preview, setPreview] = useState<{ resourceId: string; name: string }>();
    const fileRef = useRef<HTMLInputElement>(null);
    const busy = saving || uploading;
    const openPreview = (image: { resourceId: string; name: string }) => {
        setMenuOpen(false);
        setPreview(image);
    };
    const { request } = segment;
    const ids = request.references.filter((ref) => ref.castId).map((ref) => ref.castId);
    const images = request.references.filter((ref) => !ref.castId && ref.resourceId).map((ref) => ({ resourceId: ref.resourceId!, name: ref.name }));
    const refsById = new Map(request.references.filter((ref) => ref.castId).map((ref) => [ref.castId, ref]));
    const selectedVoices = voiceDraft ?? (request.audioReferences || []).map((voice) => voice.castId);
    const audioLimit = request.modelMaxAudios || 0;
    const save = (patch: DramaSegmentReferencePatch) => {
        // 父层 mutation 显示错误；失败后保留服务端选择和本地尚未保存的音色。
        void onSave(patch).catch(() => {});
    };
    const saveIDs = (next: string[]) => save({ referenceCastIds: next });
    const toggleCast = (cast: DramaCast) => {
        if (ids.includes(cast.id)) saveIDs(ids.filter((id) => id !== cast.id));
        else {
            const last = ids.findLastIndex((id) => castById.get(id)?.kind === cast.kind);
            const next = [...ids];
            next.splice(last < 0 ? next.length : last + 1, 0, cast.id);
            saveIDs(next);
        }
    };
    const addImage = async (resourceId: string, name: string) => {
        if (request.references.some((ref) => ref.resourceId === resourceId)) {
            message.info("本段已添加这张参考图");
            return;
        }
        await onSave({ referenceImages: [...images, { resourceId, name }] });
    };
    const upload = async (file: File) => {
        if (!file.type.startsWith("image/") || file.size > 20 * 1024 * 1024) {
            message.error("请选择不超过 20 MB 的图片");
            return;
        }
        setUploading(true);
        try {
            const resource = await uploadResourceFile(file, "image", { fileName: file.name });
            await addImage(resource.id, file.name.replace(/\.[^.]+$/, ""));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "添加参考图失败");
        } finally {
            setUploading(false);
        }
    };

    const activeKinds = [...new Set(ids.map((id) => castById.get(id)?.kind).filter((kind): kind is DramaCast["kind"] => Boolean(kind)))];
    const groupOrder = [...activeKinds, ...ASSET_KINDS.filter((kind) => !activeKinds.includes(kind))];
    const groupedIDs = (kind: DramaCast["kind"]) => ids.filter((id) => castById.get(id)?.kind === kind);
    const moveGroup = (kind: DramaCast["kind"], direction: number) => {
        const index = activeKinds.indexOf(kind);
        saveIDs(moved(activeKinds, index, index + direction).flatMap(groupedIDs));
    };
    const moveCast = (cast: DramaCast, direction: number) => {
        const group = groupedIDs(cast.kind);
        const reordered = moved(group, group.indexOf(cast.id), group.indexOf(cast.id) + direction);
        saveIDs(activeKinds.flatMap((kind) => (kind === cast.kind ? reordered : groupedIDs(kind))));
    };

    const visible = new Set(ids);
    for (const shot of shots) {
        for (const id of [...parseList(shot.castIdsJson), ...parseList(shot.lookCastIdsJson), ...parseList(shot.propIdsJson), shot.sceneCastId || ""]) {
            if (id) visible.add(id);
        }
    }
    // 没选参考图的说话人仍需保留人物卡，让音色可以独立关闭。
    for (const id of new Set([...selectedVoices, ...(request.audioReferences || []).map((voice) => voice.castId)])) {
        if (!ids.some((castId) => (castById.get(castId)?.parentId || castId) === id)) visible.add(id);
    }
    for (const id of visible) {
        const parentId = castById.get(id)?.parentId;
        if (parentId && !ids.includes(parentId)) visible.delete(parentId);
    }
    const voiceControls = (cast: DramaCast) => {
        const character = cast.parentId ? castById.get(cast.parentId) : cast;
        if (!character || character.kind !== "character") return null;
        const selected = selectedVoices.includes(character.id);
        const audio = request.audioReferences?.find((voice) => voice.castId === character.id);
        return (
            <div className="drama-sdx-asset-voice" aria-label={`${character.name}音色`}>
                <button
                    type="button"
                    aria-pressed={selected}
                    aria-label={`${selected ? "关闭" : "开启"}${character.name}的音色`}
                    disabled={busy || (!selected && (!character.voiceSampleResourceId || selectedVoices.length >= audioLimit))}
                    onClick={() => setVoiceDraft(selected ? selectedVoices.filter((id) => id !== character.id) : [...selectedVoices, character.id])}
                >
                    {selected ? <Check className="size-3.5" /> : <Plus className="size-3.5" />}音色{selected ? "已开启" : "已关闭"}
                </button>
                <CastVoicePreview resourceId={character.voiceSampleResourceId} name={character.name} />
                <small>{voiceDraft !== null ? "音色调整未保存" : audio ? (audio.sent ? `${audio.label} · 已选用` : audio.note) : !character.voiceSampleResourceId ? "请在角色设定中添加音色" : cast.parentId ? "沿用角色音色" : ""}</small>
            </div>
        );
    };
    const renderCast = (cast: DramaCast) => {
        const ref = refsById.get(cast.id);
        const group = groupedIDs(cast.kind);
        const index = group.indexOf(cast.id);
        return (
            <AssetCard
                key={cast.id}
                name={castName(cast)}
                kind={KIND_LABEL[cast.kind]}
                resourceId={ref?.resourceId || cast.imageResourceId}
                badge={ref?.label}
                checked={Boolean(ref)}
                disabled={busy}
                note={ref ? (ref.sent ? "已选用" : `未附图：${referenceMissingReason(segment, cast, ref.resourceId)}`) : "未选用参考图"}
                onToggle={() => toggleCast(cast)}
                onOpen={() => onOpenCast(cast.id)}
                onPreview={openPreview}
                onRaise={index > 0 ? () => moveCast(cast, -1) : undefined}
                onLower={index >= 0 && index < group.length - 1 ? () => moveCast(cast, 1) : undefined}
            >
                {voiceControls(cast)}
            </AssetCard>
        );
    };
    const renderImage = (ref: Reference) => {
        const index = images.findIndex((image) => image.resourceId === ref.resourceId);
        return (
            <AssetCard
                key={ref.resourceId}
                name={ref.name}
                kind={KIND_LABEL.image}
                resourceId={ref.resourceId}
                badge={ref.label}
                checked
                disabled={busy}
                note={ref.sent ? "已选用" : `未附图：${referenceMissingReason(segment, undefined, ref.resourceId)}`}
                onToggle={() => save({ referenceImages: images.filter((image) => image.resourceId !== ref.resourceId) })}
                onPreview={openPreview}
                onRaise={index > 0 ? () => save({ referenceImages: moved(images, index, index - 1) }) : undefined}
                onLower={index < images.length - 1 ? () => save({ referenceImages: moved(images, index, index + 1) }) : undefined}
            />
        );
    };
    const first = segment.index === 0 && !request.firstFrameResourceId && !request.firstFramePending;
    const voiceActions = (
        <>
            {segment.audioReferenceMode === "custom" ? (
                <Button size="small" type="text" disabled={busy || voiceDraft !== null} onClick={() => save({ autoAudioReferences: true })}>
                    恢复自动音色
                </Button>
            ) : null}
            {voiceDraft !== null ? (
                <>
                    <Button
                        size="small"
                        disabled={busy || selectedVoices.length > audioLimit}
                        onClick={() => {
                            void onSave({ audioCastIds: selectedVoices })
                                .then(() => setVoiceDraft(null))
                                .catch(() => {});
                        }}
                    >
                        保存音色选择
                    </Button>
                    <Button size="small" type="text" disabled={busy} onClick={() => setVoiceDraft(null)}>
                        取消调整
                    </Button>
                </>
            ) : null}
        </>
    );
    const needle = query.trim().toLocaleLowerCase();
    const matches = (value: string) => !compact || value.toLocaleLowerCase().includes(needle);
    const toggleGroup = (kind: AssetKind) =>
        setClosedGroups((previous) => {
            const next = new Set(previous);
            if (next.has(kind)) next.delete(kind);
            else next.add(kind);
            return next;
        });
    const compactGroupHead = (kind: AssetKind, count: number) => {
        const Icon = KIND_ICON[kind];
        return (
            <button type="button" className="drama-asset-group-toggle" aria-expanded={!closedGroups.has(kind)} onClick={() => toggleGroup(kind)}>
                <ChevronDown className="size-3" />
                <Icon className="size-3.5" />
                <strong>{COMPACT_KIND_LABEL[kind]}</strong>
                <span>({count})</span>
            </button>
        );
    };
    return (
        <section className={`drama-sdx-section ${compact ? "is-compact-references" : ""} ${compact && !advanced ? "is-simple-references" : ""} ${compact && grid ? "is-reference-grid" : ""}`} aria-label="本段参考资产">
            {compact ? (
                <>
                    <header className="drama-reference-heading">
                        <strong>资产库</strong>
                        <button type="button" aria-label="收起资产栏" aria-expanded onClick={onCollapse}>
                            <PanelLeftClose className="size-4" />
                        </button>
                    </header>
                    <div className="drama-reference-filters">
                        <Dropdown
                            trigger={["click"]}
                            menu={{
                                selectable: true,
                                selectedKeys: [kindFilter],
                                items: (["all", ...ASSET_KINDS, "image"] as const).map((kind) => ({ key: kind, label: kind === "all" ? "全部" : COMPACT_KIND_LABEL[kind], onClick: () => setKindFilter(kind) })),
                            }}
                        >
                            <button type="button" aria-label="资产类型">
                                {kindFilter === "all" ? "全部" : COMPACT_KIND_LABEL[kindFilter]}
                                <ChevronDown className="size-3" />
                            </button>
                        </Dropdown>
                        <Dropdown
                            trigger={["click"]}
                            menu={{
                                selectable: true,
                                selectedKeys: [scope],
                                items: [
                                    { key: "current", label: "当前片段", onClick: () => setScope("current") },
                                    { key: "all", label: "全部资产", onClick: () => setScope("all") },
                                ],
                            }}
                        >
                            <button type="button" aria-label={`资产范围：${scope === "current" ? "当前片段" : "全部资产"}`} title={scope === "current" ? "当前片段" : "全部资产"}>
                                <ListFilter className="size-3.5" />
                                <ChevronDown className="size-3" />
                            </button>
                        </Dropdown>
                        <button
                            type="button"
                            aria-label="搜索资产"
                            aria-expanded={searchOpen}
                            onClick={() => {
                                setSearchOpen(!searchOpen);
                                if (searchOpen) setQuery("");
                            }}
                        >
                            <Search className="size-3.5" />
                        </button>
                        <button type="button" aria-label={grid ? "切换资产列表" : "切换资产网格"} aria-pressed={grid} onClick={() => setGrid(!grid)}>
                            {grid ? <LayoutGrid className="size-3.5" /> : <List className="size-3.5" />}
                        </button>
                    </div>
                    {searchOpen ? (
                        <Input
                            autoFocus
                            allowClear
                            className="drama-reference-search"
                            aria-label="搜索本栏资产"
                            placeholder="搜索名称、别名…"
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                            onKeyDown={(event) => {
                                if (event.key === "Escape") {
                                    setQuery("");
                                    setSearchOpen(false);
                                }
                            }}
                        />
                    ) : null}
                </>
            ) : null}
            <div className="drama-sdx-section-head">
                <span className="drama-sdx-count">
                    本段参考 {request.references.filter((ref) => ref.sent).length}/{request.references.length}
                </span>
                <small>
                    {segment.referenceMode === "custom" ? "手动选择" : "自动匹配"} · 最多 {request.referenceCapacity} 张{request.modelMaxImages ? ` · 含首帧最多 ${request.modelMaxImages} 张` : ""}
                </small>
                {segment.referenceMode === "custom" ? (
                    <Button size="small" type="text" disabled={busy} icon={<RotateCcw className="size-3.5" />} onClick={() => save({ autoReferences: true })}>
                        恢复自动参考
                    </Button>
                ) : null}
            </div>
            <div className="drama-sdx-assets-foot">
                <Popover
                    classNames={{ root: `drama-root drama-asset-popover ${compact ? "is-compact-asset-popover" : ""}` }}
                    trigger="click"
                    placement="bottomLeft"
                    destroyOnHidden
                    open={menuOpen}
                    onOpenChange={setMenuOpen}
                    content={
                        <AssetMenu
                            casts={[...castById.values()]}
                            images={request.references.filter((ref) => !ref.castId)}
                            ids={ids}
                            busy={busy}
                            renderCast={renderCast}
                            renderImage={renderImage}
                            voiceActions={
                                voiceDraft !== null ? (
                                    <>
                                        <small>
                                            音色 {selectedVoices.length}/{audioLimit}
                                        </small>
                                        {voiceActions}
                                    </>
                                ) : null
                            }
                            onLibrary={() => {
                                setMenuOpen(false);
                                setLibraryOpen(true);
                            }}
                            onUpload={() => fileRef.current?.click()}
                        />
                    }
                >
                    <Button size="small" type={compact ? "text" : "default"} icon={compact ? <Plus className="size-3.5" /> : <Search className="size-3.5" />} aria-label="管理参考资产" aria-expanded={menuOpen}>
                        {compact ? "添加资产" : "管理参考资产"}
                    </Button>
                </Popover>
                <Button size="small" icon={<Library className="size-3.5" />} disabled={busy} onClick={() => setLibraryOpen(true)}>
                    素材库
                </Button>
                <Button size="small" icon={<Upload className="size-3.5" />} loading={uploading} disabled={busy} onClick={() => fileRef.current?.click()}>
                    上传参考图
                </Button>
                <small>分类和卡片均可调整顺序；移除只取消本段引用。</small>
            </div>
            <div className="drama-sdx-frame-note">
                {request.firstFrameResourceId ? (
                    <button type="button" aria-label="预览上一段尾帧" onClick={() => setPreview({ resourceId: request.firstFrameResourceId!, name: "上一段尾帧" })}>
                        <MediaThumb resourceId={request.firstFrameResourceId} alt="上一段尾帧" />
                    </button>
                ) : null}
                <span>{first ? "开场段：无首帧，按提示词与参考图生成" : request.firstFrameResourceId ? `首帧：第 ${segment.index} 段尾帧` : `首帧：等待第 ${segment.index} 段视频生成`}</span>
            </div>
            {(compact ? ASSET_KINDS : groupOrder)
                .filter((kind) => !compact || kindFilter === "all" || kindFilter === kind)
                .map((kind) => {
                    const group = [
                        ...ids.map((id) => castById.get(id)).filter((cast): cast is DramaCast => Boolean(cast)),
                        ...[...castById.values()].filter((cast) => ((compact && scope === "all") || visible.has(cast.id)) && !ids.includes(cast.id)),
                    ].filter((cast) => cast.kind === kind && matches(`${castName(cast)} ${parseList(cast.aliasesJson).join(" ")}`));
                    const index = activeKinds.indexOf(kind);
                    return (
                        <section className="drama-sdx-asset-group" aria-label={`${KIND_LABEL[kind]}参考`} key={kind}>
                            {compact ? compactGroupHead(kind, group.length) : null}
                            <div className="drama-sdx-group-head" hidden={compact && !advanced}>
                                <strong>{KIND_LABEL[kind]}</strong>
                                <small>{groupedIDs(kind).length} 个参考</small>
                                <Button size="small" type="text" disabled={busy || index <= 0} aria-label={`提前${KIND_LABEL[kind]}分组`} icon={<ArrowUp className="size-3.5" />} onClick={() => moveGroup(kind, -1)} />
                                <Button size="small" type="text" disabled={busy || index < 0 || index === activeKinds.length - 1} aria-label={`后移${KIND_LABEL[kind]}分组`} icon={<ArrowDown className="size-3.5" />} onClick={() => moveGroup(kind, 1)} />
                            </div>
                            {kind === "character" && (!compact || !closedGroups.has(kind)) ? (
                                <div className="drama-sdx-assets-foot">
                                    <small>
                                        音色 {selectedVoices.length}/{audioLimit} · {segment.audioReferenceMode === "custom" ? "手动选择" : "按对白自动开启"} · {audioLimit ? `当前模型音色不可多于 ${audioLimit} 个` : "当前模型不支持参考音色"}
                                    </small>
                                    {voiceActions}
                                </div>
                            ) : null}
                            {kind === "character" && selectedVoices.length > audioLimit ? <p className="drama-sdx-hint is-error">已选音色超过模型上限，请在人物卡片下关闭部分音色后保存。</p> : null}
                            {!compact || !closedGroups.has(kind) ? (
                                group.length ? (
                                    <div className="drama-sdx-assets">{group.map(renderCast)}</div>
                                ) : (
                                    <p className="drama-sdx-hint">{needle ? "没有匹配的资产" : `暂无${compact ? COMPACT_KIND_LABEL[kind] : KIND_LABEL[kind]}`}</p>
                                )
                            ) : null}
                        </section>
                    );
                })}
            {(compact && (kindFilter === "all" || kindFilter === "image")) || (!compact && images.length) ? (
                <section className="drama-sdx-asset-group" aria-label="附加图片参考">
                    {compact ? compactGroupHead("image", images.filter((image) => matches(image.name)).length) : null}
                    <div className="drama-sdx-group-head" hidden={compact && !advanced}>
                        <strong>附加图片</strong>
                        <small>排在设定参考之后</small>
                    </div>
                    {!compact || !closedGroups.has("image") ? (
                        images.some((image) => matches(image.name)) ? (
                            <div className="drama-sdx-assets">{request.references.filter((ref) => !ref.castId && matches(ref.name)).map(renderImage)}</div>
                        ) : (
                            <p className="drama-sdx-hint">{needle ? "没有匹配的素材" : "暂无素材"}</p>
                        )
                    ) : null}
                </section>
            ) : null}
            <small className="drama-sdx-hint">调整顺序后，请同步更新提示词中的参考图。</small>
            {compact ? (
                <button type="button" className="drama-reference-settings" aria-expanded={advanced} onClick={() => setAdvanced(!advanced)}>
                    <Settings2 className="size-3.5" />
                    {advanced ? "收起参考设置" : "更多参考设置"}
                </button>
            ) : null}
            <input
                ref={fileRef}
                type="file"
                accept="image/*"
                hidden
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = "";
                    if (file) void upload(file);
                }}
            />
            <CastLibraryPicker open={libraryOpen} cast={{ kind: "character", name: segment.title }} segment onClose={() => setLibraryOpen(false)} onPick={addImage} />
            {preview ? <CanvasImagePreview storageKey={`resource:${preview.resourceId}`} alt={preview.name} onClose={() => setPreview(undefined)} /> : null}
        </section>
    );
}

/** 二级资产菜单保留已选项；搜索角色名、别名或造型名后可直接添加或移除。 */
function AssetMenu({
    casts,
    images,
    ids,
    busy,
    renderCast,
    renderImage,
    voiceActions,
    onLibrary,
    onUpload,
}: {
    casts: DramaCast[];
    images: Reference[];
    ids: string[];
    busy: boolean;
    renderCast: (cast: DramaCast) => ReactNode;
    renderImage: (ref: Reference) => ReactNode;
    voiceActions: ReactNode;
    onLibrary: () => void;
    onUpload: () => void;
}) {
    const [kind, setKind] = useState<AssetKind | "all">("all");
    const [query, setQuery] = useState("");
    const needle = query.trim().toLocaleLowerCase();
    const matches = (text: string) => text.toLocaleLowerCase().includes(needle);
    const filteredCasts = casts.filter((cast) => (kind === "all" || cast.kind === kind) && matches(`${castName(cast)} ${parseList(cast.aliasesJson).join(" ")}`));
    const filteredImages = kind === "all" || kind === "image" ? images.filter((ref) => matches(ref.name)) : [];
    return (
        <div className="drama-root drama-sdx-asset-menu" aria-label="搜索参考资产">
            <Input allowClear value={query} prefix={<Search className="size-3.5" />} placeholder="搜索人物、别名、造型、场景或道具" aria-label="搜索资产" onChange={(event) => setQuery(event.target.value)} />
            <nav className="drama-sdx-asset-menu-kinds" aria-label="资产分类">
                {(["all", ...ASSET_KINDS, "image"] as const).map((value) => (
                    <button key={value} type="button" aria-pressed={kind === value} onClick={() => setKind(value)}>
                        {value === "all" ? "全部" : KIND_LABEL[value]}
                    </button>
                ))}
            </nav>
            <div className="drama-sdx-asset-menu-results">
                {filteredCasts.map(renderCast)}
                {filteredImages.map(renderImage)}
                {!filteredCasts.length && !filteredImages.length ? <p className="drama-sdx-hint">没有匹配的资产，请更换关键词或从素材库添加。</p> : null}
            </div>
            <div className="drama-sdx-assets-foot">
                <small>已添加 {ids.length + images.length} 项 · 点击卡片按钮添加或移除</small>
                <Button size="small" disabled={busy} onClick={onLibrary}>
                    素材库
                </Button>
                <Button size="small" disabled={busy} onClick={onUpload}>
                    上传参考图
                </Button>
            </div>
            {voiceActions ? <div className="drama-sdx-assets-foot">{voiceActions}</div> : null}
        </div>
    );
}

function AssetCard({
    name,
    kind,
    resourceId,
    badge,
    checked,
    disabled,
    note,
    onToggle,
    onOpen,
    onPreview,
    onRaise,
    onLower,
    children,
}: {
    name: string;
    kind: string;
    resourceId?: string;
    badge?: string;
    checked: boolean;
    disabled: boolean;
    note: string;
    onToggle: () => void;
    onOpen?: () => void;
    onPreview: (image: { resourceId: string; name: string }) => void;
    onRaise?: () => void;
    onLower?: () => void;
    children?: ReactNode;
}) {
    return (
        <article className={`drama-sdx-asset ${checked ? "is-checked" : ""}`} aria-label={`${name}资产`}>
            <button
                type="button"
                className="drama-sdx-asset-thumb"
                disabled={!resourceId}
                aria-label={`放大预览${name}`}
                onClick={() => {
                    if (resourceId) onPreview({ resourceId, name });
                }}
            >
                {resourceId ? <MediaThumb resourceId={resourceId} alt={name} /> : <span>暂无{kind}图片</span>}
                {badge ? <em>{badge}</em> : null}
                {resourceId ? <ZoomIn className="drama-sdx-asset-zoom size-4" /> : null}
            </button>
            {onOpen ? (
                <button type="button" className="drama-sdx-asset-text" onClick={onOpen} aria-label={`查看${name}设定`}>
                    <b>{name}</b>
                </button>
            ) : (
                <strong className="drama-sdx-asset-text">{name}</strong>
            )}
            <small className={`drama-sdx-asset-note ${note === "已选用" ? "is-selected" : ""}`}>{note}</small>
            <div className="drama-sdx-asset-actions">
                {onOpen ? <Button size="small" type="text" className="drama-asset-edit" icon={<Pencil className="size-3.5" />} aria-label={`编辑${name}`} onClick={onOpen} /> : null}
                <Button size="small" type="text" icon={checked ? <Trash2 className="size-3.5" /> : <Plus className="size-3.5" />} disabled={disabled} aria-label={checked ? `移除参考图${name}` : `添加参考图${name}`} onClick={onToggle}>
                    {checked ? "移除" : "添加"}
                </Button>
                {checked ? (
                    <>
                        <Button size="small" type="text" className="drama-asset-reorder" disabled={disabled || !onRaise} icon={<ArrowUp className="size-3.5" />} aria-label={`提前${name}`} onClick={onRaise} />
                        <Button size="small" type="text" className="drama-asset-reorder" disabled={disabled || !onLower} icon={<ArrowDown className="size-3.5" />} aria-label={`后移${name}`} onClick={onLower} />
                    </>
                ) : null}
            </div>
            {children}
        </article>
    );
}
