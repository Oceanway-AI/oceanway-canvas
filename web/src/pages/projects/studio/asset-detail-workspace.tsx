import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import {
    AlertCircle,
    Box,
    Check,
    ChevronDown,
    ChevronLeft,
    ChevronRight,
    Download,
    Expand,
    History,
    Image as ImageIcon,
    Images,
    LayoutGrid,
    ListChecks,
    MapPin,
    Network,
    Pencil,
    Plus,
    RefreshCw,
    Sparkles,
    SquarePen,
    Upload,
    UserRound,
    Waves,
} from "lucide-react";
import { CanvasImagePreview } from "@/components/canvas/canvas-image-preview";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import type { DramaCastGroup } from "@/lib/drama/cast-groups";
import { listDramaTakes, type DramaCast, type DramaCastKind, type DramaTake } from "@/services/api/drama";
import { CAST_KIND_LABEL, downloadResource, MediaThumb, mediaBusy } from "../drama-shared";
import { AppearanceTree, type AppearanceTreeView } from "./appearance-tree";
import { useDramaApp } from "./feedback-center";
import { WorkspaceSplitHandle } from "./workspace-split-handle";
import styles from "./asset-detail-workspace.module.css";

export type AssetWorkspaceActions = {
    replaceImage?: () => void;
    pickImage?: () => void;
    editAsset?: () => void;
    editAppearance?: (cast: DramaCast, section: "name" | "chapters" | "voice") => void;
    openCanvas?: (cast: DramaCast) => void;
    generateAppearances?: (casts: DramaCast[]) => void;
    deleteAppearances?: (casts: DramaCast[]) => void;
};

type Props = {
    projectId: string;
    cast: DramaCast;
    group: DramaCastGroup;
    groups: DramaCastGroup[];
    editor: ReactNode;
    onSelect: (id: string) => void;
    onKind: (kind: DramaCastKind) => void;
    onAddLook?: () => void;
    tools?: ReactNode;
    ratio: string;
    actions?: AssetWorkspaceActions;
    busy?: boolean;
};

const categoryIcons = { character: UserRound, scene: MapPin, prop: Box };

function AppearanceImage({ cast, resourceId = cast.imageResourceId, alt = cast.lookName || cast.name }: { cast: DramaCast; resourceId?: string; alt?: string }) {
    if (resourceId)
        return (
            <MediaThumb
                resourceId={resourceId}
                alt={alt}
                loading={
                    <span className={styles.emptyPreview} role="status">
                        正在读取图片
                    </span>
                }
                failed={
                    <span className={styles.emptyPreview}>
                        <AlertCircle size={28} />
                        图片读取失败
                    </span>
                }
            />
        );
    return (
        <span className={styles.emptyPreview}>
            <ImageIcon size={32} />
            <span>{mediaBusy(cast.imageStatus) ? "生成中" : cast.imageStatus === "failed" ? "生成失败" : "暂无图片"}</span>
        </span>
    );
}

export function AssetWorkspaceDetail({ projectId, cast, group, groups, editor, onSelect, onKind, onAddLook, tools, ratio, actions, busy = false }: Props) {
    const { message } = useDramaApp();
    const [mode, setMode] = useState<"grid" | "tree">("grid");
    const [leftWidth, setLeftWidth] = useState(66);
    const [previewHeight, setPreviewHeight] = useState(72);
    const [historyOpen, setHistoryOpen] = useState(false);
    const [selection, setSelection] = useState<{ ownerId: string; take: DramaTake }>();
    const [fullScreen, setFullScreen] = useState(false);
    const [multiple, setMultiple] = useState(false);
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const assetStrip = useRef<HTMLDivElement>(null);
    const treeView = useRef<AppearanceTreeView | undefined>(undefined);
    const base = group.primary;
    const rows = group.members;
    const appearanceName = (item: DramaCast) => item.lookName || (item.id === base.id ? "基础造型" : item.name);
    const treeRows = useMemo(() => rows.map((item) => ({ id: item.id, pid: item.parentId, styleName: item.lookName || (item.id === base.id ? "基础造型" : item.name) })), [rows, base.id]);
    const selectedHistory = selection?.ownerId === cast.id ? selection.take : undefined;
    const historical = Boolean(selectedHistory && !selectedHistory.current);
    const previewResource = historical ? selectedHistory?.resourceId : cast.imageResourceId;
    const siblings = groups.filter((item) => item.primary.kind === base.kind);
    const CategoryIcon = categoryIcons[base.kind];
    const locked = busy || mediaBusy(cast.imageStatus);
    const selected = rows.filter((item) => selectedIds.includes(item.id));
    const generatable = selected.filter((item) => !mediaBusy(item.imageStatus));
    const deletable = selected.filter((item) => item.id !== base.id && !mediaBusy(item.imageStatus));
    const pick = (item: DramaCast) => {
        if (busy) return;
        if (multiple) setSelectedIds((ids) => (ids.includes(item.id) ? ids.filter((id) => id !== item.id) : [...ids, item.id]));
        else if (item.id !== cast.id) onSelect(item.id);
    };
    const download = (resourceId: string, name: string) => void downloadResource(resourceId, name).catch((error) => message.error(error instanceof Error ? error.message : "下载失败"));
    useEffect(() => {
        assetStrip.current?.querySelector('[aria-pressed="true"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    }, [group.id]);
    const scrollAssets = (direction: number) => assetStrip.current?.scrollBy({ left: direction * 320, behavior: window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    const card = (item: DramaCast, tree = false) => {
        const name = appearanceName(item);
        const hasChapters = item.kind === "character" && Boolean(item.parentId);
        const chapters = item.lookFromChapter && item.lookToChapter ? `${item.lookFromChapter}–${item.lookToChapter}章` : item.lookFromChapter ? `${item.lookFromChapter}章起` : item.lookToChapter ? `至${item.lookToChapter}章` : "适用章节";
        return (
            <article key={item.id} className={`${styles.appearanceCard} drama-asset-appearance-card ${tree ? styles.treeCard : ""} ${cast.id === item.id ? styles.activeCard : ""}`} data-cast-id={item.id}>
                <button type="button" className={styles.cardPreview} aria-label={`${multiple ? "选择" : "切换到"}${name}`} aria-pressed={multiple ? selectedIds.includes(item.id) : cast.id === item.id} disabled={busy} onClick={() => pick(item)}>
                    <AppearanceImage cast={item} alt={name} />
                    <span className={styles.srOnly}>{item.id === base.id ? "主形象" : item.parentId ? "子形象" : "形象"}</span>
                    {multiple ? (
                        <i aria-hidden className={selectedIds.includes(item.id) ? styles.checked : undefined}>
                            {selectedIds.includes(item.id) ? <Check size={14} /> : null}
                        </i>
                    ) : null}
                </button>
                <div className={styles.cardBody}>
                    <button type="button" className={styles.appearanceName} disabled={busy} title={name} aria-label={`编辑${name}资料`} onClick={() => (multiple ? pick(item) : actions?.editAppearance ? actions.editAppearance(item, "name") : pick(item))}>
                        {name}
                    </button>
                    {item.id === base.id && !tree ? (
                        <span className={styles.primaryBadge} title="主形象">
                            主
                        </span>
                    ) : null}
                    {hasChapters && actions?.editAppearance ? (
                        <button type="button" className={styles.episodes} disabled={busy} onClick={() => actions.editAppearance?.(item, "chapters")} title="编辑适用章节" aria-label={`编辑${name}的适用章节`}>
                            {chapters}
                            <ChevronRight size={12} />
                        </button>
                    ) : null}
                </div>
                {item.kind === "character" && !item.parentId && actions?.editAppearance ? (
                    <button type="button" className={styles.voiceButton} disabled={busy} title="声音设置" aria-label={`编辑${name}的声音`} onClick={() => actions.editAppearance?.(item, "voice")}>
                        <Waves size={14} />
                    </button>
                ) : null}
                {actions?.openCanvas || (onAddLook && item.id === base.id) ? (
                    <div className={styles.cardActions}>
                        {actions?.openCanvas ? (
                            <button type="button" disabled={busy} title="打开画布" aria-label={`打开${name}画布`} onClick={() => actions.openCanvas?.(item)}>
                                <SquarePen size={13} />
                            </button>
                        ) : null}
                        {onAddLook && item.id === base.id ? (
                            <button type="button" disabled={busy || mediaBusy(base.imageStatus)} title="新增子形象" aria-label={`为${name}新增子形象`} onClick={onAddLook}>
                                <Plus size={13} />
                            </button>
                        ) : null}
                    </div>
                ) : null}
            </article>
        );
    };
    const preview = (
        <div className={`${styles.mediaPreview} drama-asset-preview`} style={{ "--asset-preview-ratio": ratio.replace(":", " / ") } as CSSProperties}>
            <AppearanceImage cast={cast} resourceId={previewResource} alt={historical ? `${appearanceName(cast)} · V${selectedHistory?.version}` : appearanceName(cast)} />
            {previewResource ? (
                <button type="button" className={styles.expand} aria-label="放大资产图片" title="放大资产图片" onClick={() => setFullScreen(true)}>
                    <Expand size={17} />
                </button>
            ) : null}
            {historical ? <div className={`${styles.previewLabel} drama-asset-preview-tools`}>历史 V{selectedHistory?.version}</div> : null}
            <div className={styles.previewActions}>
                {historical ? (
                    <button type="button" className="drama-asset-current-image" onClick={() => setSelection(undefined)}>
                        返回当前形象
                    </button>
                ) : null}
                <details
                    className={styles.replaceMenu}
                    onKeyDown={(event) => {
                        if (event.key === "Escape" && event.currentTarget.open) {
                            event.preventDefault();
                            event.stopPropagation();
                            event.currentTarget.open = false;
                        }
                    }}
                >
                    <summary>
                        <RefreshCw size={14} />
                        更换
                    </summary>
                    <div>
                        {actions?.replaceImage ? (
                            <button
                                type="button"
                                disabled={locked}
                                onClick={(event) => {
                                    event.currentTarget.closest("details")?.removeAttribute("open");
                                    actions.replaceImage?.();
                                }}
                            >
                                <Upload size={14} />
                                本地上传
                            </button>
                        ) : null}
                        {actions?.pickImage ? (
                            <button
                                type="button"
                                disabled={locked}
                                onClick={(event) => {
                                    event.currentTarget.closest("details")?.removeAttribute("open");
                                    actions.pickImage?.();
                                }}
                            >
                                <Images size={14} />
                                资产库
                            </button>
                        ) : null}
                        <button
                            type="button"
                            aria-label="历史记录"
                            aria-pressed={historyOpen}
                            disabled={busy}
                            onClick={(event) => {
                                event.currentTarget.closest("details")?.removeAttribute("open");
                                setHistoryOpen((open) => !open);
                            }}
                        >
                            <History size={14} />
                            历史记录
                        </button>
                    </div>
                </details>
                {previewResource ? (
                    <button type="button" aria-label="下载资产图片" title="下载资产图片" onClick={() => download(previewResource, `${base.name}-${appearanceName(cast)}${historical ? `-V${selectedHistory?.version}` : ""}`)}>
                        <Download size={14} />
                        下载
                    </button>
                ) : null}
            </div>
        </div>
    );
    const history = historyOpen ? (
        <AppearanceHistory key={cast.id} projectId={projectId} cast={cast} previewId={selectedHistory?.id} onPreview={(take) => setSelection({ ownerId: cast.id, take })} onClose={() => setHistoryOpen(false)} onDownload={download} />
    ) : null;

    return (
        <section className={`${styles.workspace} drama-source-asset-workspace drama-asset-detail`} aria-label="资产详情" style={{ "--asset-left-width": `${leftWidth}%`, "--asset-preview-height": `${previewHeight}%` } as CSSProperties}>
            <header className={styles.topbar}>
                <nav className={styles.category} aria-label="资产分类">
                    <CategoryIcon size={16} />
                    <select aria-label="资产类型" value={base.kind} disabled={busy} onChange={(event) => onKind(event.target.value as DramaCastKind)}>
                        {(["character", "scene", "prop"] as const).map((kind) => (
                            <option key={kind} value={kind}>
                                {CAST_KIND_LABEL[kind]}
                            </option>
                        ))}
                    </select>
                    <ChevronDown className={styles.categoryChevron} size={13} />
                </nav>
                <div className={styles.assetNavigation}>
                    <button type="button" className={styles.scrollButton} aria-label="查看上一屏资产" title="查看上一屏资产" onClick={() => scrollAssets(-1)}>
                        <ChevronLeft size={15} />
                    </button>
                    <div ref={assetStrip} className={styles.assetTabs} aria-label="同类资产">
                        {siblings.map((item) => (
                            <button
                                type="button"
                                key={item.id}
                                aria-label={`切换资产 ${item.primary.name}`}
                                aria-pressed={item.id === group.id}
                                className={item.id === group.id ? styles.activeAsset : ""}
                                disabled={busy}
                                onClick={() => item.id !== group.id && onSelect(item.primary.id)}
                            >
                                {item.primary.name}
                                <small aria-label={`${item.members.length} 个形象`}>{item.members.length}</small>
                            </button>
                        ))}
                    </div>
                    <button type="button" className={styles.scrollButton} aria-label="查看下一屏资产" title="查看下一屏资产" onClick={() => scrollAssets(1)}>
                        <ChevronRight size={15} />
                    </button>
                </div>
                {tools}
            </header>
            <div className={styles.body}>
                <section className={styles.assetPane} aria-label="资产预览与造型">
                    <header className={`${styles.assetHeading} drama-asset-visual-head`}>
                        <button type="button" className={styles.assetThumbnail} disabled={busy || !actions?.editAsset} title="编辑资料" aria-label="编辑资产资料" onClick={actions?.editAsset}>
                            <AppearanceImage cast={base} />
                            <Pencil className={styles.thumbnailEdit} size={13} />
                        </button>
                        <div className={styles.assetSummary}>
                            <h2>
                                {base.name}
                                {base.role || base.category ? <span className={styles.roleBadge}>{base.role || base.category}</span> : null}
                            </h2>
                            <p title={base.description || base.appearance}>{base.description || base.appearance}</p>
                        </div>
                        <div className={styles.toolbar}>
                            {onAddLook ? (
                                <button type="button" className={styles.addButton} disabled={busy || mediaBusy(base.imageStatus)} title="新增子形象" aria-label="新增子形象" onClick={onAddLook}>
                                    <Plus size={17} />
                                </button>
                            ) : null}
                            {actions?.generateAppearances || actions?.deleteAppearances ? (
                                <button
                                    type="button"
                                    className={styles.multiButton}
                                    disabled={busy || rows.length < 2}
                                    aria-pressed={multiple}
                                    onClick={() => {
                                        setMultiple((value) => !value);
                                        setSelectedIds([]);
                                    }}
                                >
                                    <ListChecks size={15} />
                                    多选
                                </button>
                            ) : null}
                            <div className={styles.viewModes} role="group" aria-label="形象展示方式">
                                <button type="button" title="网格视图" aria-label="网格视图" aria-pressed={mode === "grid"} onClick={() => setMode("grid")}>
                                    <LayoutGrid size={16} />
                                </button>
                                <button type="button" title="层级视图" aria-label="层级视图" aria-pressed={mode === "tree"} onClick={() => setMode("tree")}>
                                    <Network size={16} />
                                </button>
                            </div>
                        </div>
                    </header>
                    {multiple ? (
                        <div className={styles.selectionBar}>
                            <span>已选 {selected.length} 个</span>
                            {actions?.deleteAppearances ? (
                                <button type="button" className="btn" disabled={busy || !deletable.length} onClick={() => actions.deleteAppearances?.(deletable)}>
                                    删除所选
                                </button>
                            ) : null}
                            {actions?.generateAppearances ? (
                                <button type="button" className="btn" disabled={busy || !generatable.length} onClick={() => actions.generateAppearances?.(generatable)}>
                                    <Sparkles size={14} />
                                    生成所选
                                </button>
                            ) : null}
                            <button
                                type="button"
                                className="btn"
                                onClick={() => {
                                    setMultiple(false);
                                    setSelectedIds([]);
                                }}
                            >
                                取消
                            </button>
                        </div>
                    ) : null}
                    <div className={`${styles.stage} ${mode === "tree" ? styles.treeStage : ""}`}>
                        <div className={styles.stageContent}>
                            {mode === "tree" ? (
                                <AppearanceTree
                                    rows={treeRows}
                                    renderNode={(id) =>
                                        card(
                                            rows.find((item) => item.id === id)!,
                                            true,
                                        )
                                    }
                                    initialView={treeView.current}
                                    onViewChange={(value) => {
                                        treeView.current = value;
                                    }}
                                    selectedAppearanceId={cast.id}
                                    onSelectAppearance={onSelect}
                                    busy={busy}
                                />
                            ) : (
                                <div className={styles.previewHost} aria-label="当前形象预览">
                                    {preview}
                                </div>
                            )}
                        </div>
                        {mode === "grid" ? history : null}
                    </div>
                    {mode === "grid" ? (
                        <section className={styles.appearanceStrip} aria-label={base.kind === "character" ? "角色造型序列" : "全部形象"}>
                            {rows.map((item) => card(item))}
                            {onAddLook ? (
                                <button type="button" className={styles.addCard} disabled={busy || mediaBusy(base.imageStatus)} onClick={onAddLook}>
                                    <Plus size={27} />
                                    新增子形象
                                </button>
                            ) : null}
                        </section>
                    ) : null}
                </section>
                <WorkspaceSplitHandle orientation="vertical" value={leftWidth} min={35} max={76} label="调整资产区与编辑区宽度" onChange={setLeftWidth} />
                <section className={`${styles.editorPane} ${mode === "tree" ? styles.treeEditorPane : ""}`} aria-label="形象编辑器">
                    {mode === "tree" ? (
                        <>
                            <div className={styles.treePreview}>
                                <div className={styles.previewHost} aria-label="当前形象预览">
                                    {preview}
                                </div>
                                {history}
                            </div>
                            <WorkspaceSplitHandle orientation="horizontal" value={previewHeight} min={35} max={78} label="调整形象预览与输入区高度" onChange={setPreviewHeight} />
                        </>
                    ) : null}
                    <div className={`${styles.editorContent} drama-asset-controls`} aria-label="资产生成与编辑">
                        {editor}
                    </div>
                </section>
            </div>
            {fullScreen && previewResource ? <CanvasImagePreview storageKey={`resource:${previewResource}`} alt={cast.lookName || cast.name} onClose={() => setFullScreen(false)} /> : null}
        </section>
    );
}

function AppearanceHistory({
    projectId,
    cast,
    previewId,
    onPreview,
    onClose,
    onDownload,
}: {
    projectId: string;
    cast: DramaCast;
    previewId?: string;
    onPreview: (take: DramaTake) => void;
    onClose: () => void;
    onDownload: (resourceId: string, name: string) => void;
}) {
    const query = useQuery({ queryKey: dramaKeys.takes(projectId, "cast", cast.id), queryFn: ({ signal }) => listDramaTakes(projectId, cast.id, "cast", signal), staleTime: 10_000 });
    const takes = query.data?.takes || [];
    return (
        <aside className={styles.history} aria-label="图片历史">
            <header>
                <strong>
                    <History size={14} />
                    历史记录
                </strong>
                <button type="button" className={styles.historyClose} aria-label="收起历史记录" title="收起历史记录" onClick={onClose}>
                    <ChevronLeft size={15} />
                </button>
            </header>
            <div className={styles.historyItems}>
                {takes.map((take) => (
                    <article key={take.id} data-current={take.current || undefined} data-preview={previewId === take.id || undefined}>
                        <div className={styles.historyPreview}>
                            <button type="button" className={styles.historyImage} aria-label={take.current ? `预览当前版本 V${take.version}` : `预览 V${take.version}，不切换当前版本`} aria-pressed={previewId === take.id} onClick={() => onPreview(take)}>
                                <MediaThumb resourceId={take.resourceId} alt={`V${take.version}`} />
                            </button>
                            <div className={styles.historyActions}>
                                <button type="button" className="btn" onClick={() => onPreview(take)}>
                                    预览
                                </button>
                                <button type="button" className="btn" title={`下载版本 ${take.version}`} aria-label={`下载版本 ${take.version}`} onClick={() => onDownload(take.resourceId, `${cast.lookName || cast.name}-V${take.version}`)}>
                                    <Download size={13} />
                                </button>
                            </div>
                        </div>
                        <div className={styles.historyCaption}>
                            <div className={styles.historyTitle}>
                                <strong>V{take.version}</strong>
                                {take.current ? <span>当前使用</span> : null}
                                {take.createdAt ? (
                                    <time dateTime={take.createdAt} title={new Date(take.createdAt).toLocaleString("zh-CN")}>
                                        {new Date(take.createdAt).toLocaleString("zh-CN")}
                                    </time>
                                ) : null}
                            </div>
                            <p title={take.prompt || "无提示词记录"}>{take.prompt || "无提示词记录"}</p>
                        </div>
                    </article>
                ))}
            </div>
            {query.isError ? (
                <p className={styles.historyEmpty} role="alert">
                    版本记录读取失败
                </p>
            ) : query.isPending ? (
                <p className={styles.historyEmpty} role="status">
                    正在读取历史记录
                </p>
            ) : !takes.length ? (
                <p className={styles.historyEmpty}>暂无图片历史</p>
            ) : null}
        </aside>
    );
}
