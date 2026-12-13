import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import { AlertCircle, Check, ChevronDown, LoaderCircle } from "lucide-react";
import { Popover } from "antd";
import { publishedReferenceCapacity } from "@/lib/platform-native-media";
import { ModelPickerPanel } from "@oceanway/model-picker";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";

import {
    spokenPlatformPrice,
    platformModelPriceDetails,
    platformModelCompactPriceLabel,
    platformPriceRangesLabel,
    platformPriceConditions,
    platformFeatureSummaries,
    platformHealthLabel,
    platformHealthTone,
    platformModelControlsReady,
    type PlatformModelHealth,
} from "@/lib/platform-models";
import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { modelCapabilityConfigFor, videoDurationOptions } from "@/lib/model-capabilities";
import { compatibleModelInGroup, configuredModelDisplayName, modelCompatibilityError, resolveCompatibleModel, type DisplayModelGroup, type ModelRequirements } from "@/lib/model-selection";
import { groupModelsForPicker, modelPickerKeywords, modelPickerSeries, isDirectSystemModel, modelChannelLabel, type ModelPickerGroup } from "@/lib/model-picker-groups";
import { cn } from "@/lib/utils";
import { modelDisplayName, modelIcon, modelOptionName, resolveModelChannel, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { catalogRead, useModelCatalogStore } from "@/stores/use-model-catalog-store";
import { ensurePlatformModelDetail, loadRemainingModelCatalog, refreshSystemChannels } from "@/lib/user-session";
import { ModelLogo } from "@/components/model-logo";
import { ModelTags } from "@/components/model-tags";
import { referenceCapabilityTag, type ModelTag } from "@/lib/model-tags";
import type { PublicChannelModelAvailability } from "@/services/api/logical-models";

type ModelPickerProps = {
    config: AiConfig;
    value?: string;
    onChange: (model: string) => void;
    capability?: ModelCapability;
    className?: string;
    popoverClassName?: string;
    fullWidth?: boolean;
    placeholder?: string;
    onMissingConfig?: () => void;
    showSelectedPrice?: boolean;
    /** Identity-only controls can render from their own verified capability catalog. */
    requireModelDetail?: boolean;
    showOptionPrices?: boolean;
    variant?: "default" | "creation";
    requirements?: ModelRequirements;
    showConfiguredModelName?: boolean;
    modelFilter?: (model: string) => boolean;
    /** 调用方额外的不可选原因（例如短剧只能用平台模型）；返回非空串时选项置灰并显示原因。 */
    modelDisabledReason?: (model: string) => string;
    /** 窄宽度时渐进收纳触发器文案（全量→只留分组名→只留图标），由容器查询实现；仅画布 Agent 输入框启用。 */
    adaptiveTrigger?: boolean;
};

export function ModelPicker({
    config,
    value,
    onChange,
    capability,
    className,
    popoverClassName,
    fullWidth = false,
    placeholder = "选择模型",
    onMissingConfig,
    showSelectedPrice = true,
    requireModelDetail = true,
    showOptionPrices = showSelectedPrice,
    variant = "creation",
    requirements,
    showConfiguredModelName = false,
    modelFilter,
    modelDisabledReason,
    adaptiveTrigger = false,
}: ModelPickerProps) {
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const completeMedia = useUserStore((state) => state.workspaceContext?.completeMediaPicker) && (capability === "image" || capability === "video");
    const catalogStatus = useModelCatalogStore((state) => catalogRead(state, capability || "image").status);
    const catalogError = useModelCatalogStore((state) => catalogRead(state, capability || "image").error);
    const catalogVerified = useModelCatalogStore((state) => !state.complete || catalogRead(state, capability || "image").verified);
    const hasMore = useModelCatalogStore((state) => state.hasMore);
    const loadingMore = useModelCatalogStore((state) => state.loadingMore);
    const preview = useModelCatalogStore((state) => state.preview);
    const pickerId = useId();
    // 双保险：即使 store merge 写出非法 theme，这里也兜底到 dark，避免 "reading 'node'" 崩溃
    const rawTheme = useActiveTheme();
    const theme = (canvasThemes[rawTheme as keyof typeof canvasThemes] ?? canvasThemes.dark) as CanvasTheme;
    const [open, setOpen] = useState(false);
    const [selectionLoading, setSelectionLoading] = useState(false);
    const [currentDetailLoading, setCurrentDetailLoading] = useState(false);
    const detailLoading = selectionLoading || currentDetailLoading;
    const [detailError, setDetailError] = useState("");
    const [readySelection, setReadySelection] = useState<{ model: string; userId: string } | null>(null);
    const detailRequest = useRef(0);
    const popoverRef = usePopoverAnchorAlign(open);
    const [availableHeight, setAvailableHeight] = useState(0);
    const menuRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    // 画布编辑器里的弹窗要和节点面板同色；其余入口跟随工作台浮层表面。
    const [inSpatialWorkspace, setInSpatialWorkspace] = useState(false);
    useLayoutEffect(() => {
        setInSpatialWorkspace(Boolean(triggerRef.current?.closest(".app-spatial-workspace")));
    }, []);
    const options = useMemo(() => Array.from(new Set(selectableModelsByCapability(config, capability).filter((model) => Boolean(model) && (!modelFilter || modelFilter(model))))), [capability, config, modelFilter]);
    const logicalGroups = useMemo(() => (open ? groupModelsForPicker(config, options) : []), [config, options, open]);
    const optionGroups = useMemo(() => modelPickerSeries(logicalGroups), [logicalGroups]);
    const storedCurrent = value?.trim() || "";
    // 参数档位会在选中模型后由调用方归一到其能力配置，不能因为旧模型留下的参数而禁止切换。
    const selectionRequirements = useMemo(() => (requirements ? { ...requirements, videoSeconds: undefined, imageSize: undefined, options: undefined } : undefined), [requirements]);
    const resolvedCurrent = isDirectSystemModel(config, storedCurrent) ? storedCurrent : resolveCompatibleModel(config, storedCurrent, selectionRequirements) || storedCurrent;
    // 旧画布可能保存过已下架或前端历史内置模型；它们不能重新进入当前可选目录。
    const current = options.includes(resolvedCurrent) ? resolvedCurrent : "";
    const currentPlatform = current ? resolveModelChannel(config, current).modelDetails?.find((item) => item.model === modelOptionName(current))?.platform : undefined;
    const currentPlatformState = platformModelControlsReady(currentPlatform) ? "detail" : currentPlatform?.state;
    useEffect(() => {
        if (!requireModelDetail || !current || currentPlatformState !== "summary") {
            setCurrentDetailLoading(false);
            return;
        }
        let active = true;
        setCurrentDetailLoading(true);
        setDetailError("");
        ensurePlatformModelDetail(current)
            .catch((error) => {
                if (active) setDetailError(error instanceof Error ? error.message : "模型参数加载失败，请重试");
            })
            .finally(() => {
                if (active) setCurrentDetailLoading(false);
            });
        return () => {
            active = false;
        };
    }, [current, currentPlatformState, requireModelDetail]);
    useEffect(() => {
        if (!readySelection) return;
        if (readySelection.userId !== (useUserStore.getState().user?.id || "") || !options.includes(readySelection.model)) {
            setReadySelection(null);
            return;
        }
        const selected = resolveModelChannel(config, readySelection.model).modelDetails?.find((item) => item.model === modelOptionName(readySelection.model));
        if (selected?.platform?.state === "summary" && !platformModelControlsReady(selected.platform)) return;
        setReadySelection(null);
        const reason = modelDisabledReason?.(readySelection.model) || modelCompatibilityError(config, readySelection.model, selectionRequirements);
        if (reason) {
            setDetailError(reason);
            return;
        }
        onChange(readySelection.model);
        setOpen(false);
    }, [config, modelDisabledReason, onChange, options, readySelection, selectionRequirements]);
    const selectModel = async (model: string) => {
        const request = ++detailRequest.current;
        const userId = useUserStore.getState().user?.id || "";
        setDetailError("");
        const published = resolveModelChannel(config, model).modelDetails?.find((r) => r.model === modelOptionName(model))?.platform;
        if (completeMedia || !requireModelDetail || platformModelControlsReady(published)) {
            if (requireModelDetail && !platformModelControlsReady(published)) return;
            const reason = modelDisabledReason?.(model) || modelCompatibilityError(config, model, selectionRequirements);
            if (reason) {
                setDetailError(reason);
                return;
            }
            onChange(model);
            setOpen(false);
            return;
        }
        setSelectionLoading(true);
        try {
            await ensurePlatformModelDetail(model);
            if (request === detailRequest.current) setReadySelection({ model, userId });
        } catch (error) {
            if (request === detailRequest.current) setDetailError(error instanceof Error ? error.message : "模型参数加载失败，请重试");
        } finally {
            if (request === detailRequest.current) setSelectionLoading(false);
        }
    };
    const mediaHierarchy = optionGroups.some((group) => group.series?.modelType === "image" || group.series?.modelType === "video") && (capability === "image" || capability === "video" || !capability);
    const pickerSeries = useMemo(
        () =>
            optionGroups.map((series) => ({
                key: series.key,
                label: series.label,
                icon: <ModelLogo icon={series.icon} size={16} />,
                groups: series.logicalGroups.map((group) => ({
                    key: group.key,
                    label: group.label,
                    options: group.models.map((item) => ({
                        group,
                        item,
                        keywords: modelPickerKeywords(config, item),
                    })),
                })),
            })),
        [config, optionGroups],
    );
    const currentPrice = modelMenuPrice(config, current);
    const creationVariant = variant === "creation";
    const currentChannel = current ? resolveModelChannel(config, current) : undefined;
    const isCurrentCustomChannel = Boolean(current && currentChannel && currentChannel.scope !== "system");
    // 触发器文案拆两段：primary 是模型显示名，secondary 是「· 渠道标签 /（渠道名）」。
    // 仅 adaptiveTrigger 入口使用（其余入口仍走原来的 pickerModelDisplayName/pickerModelOptionLabel 整串）。
    // 收纳本身由 canvas-cloud-agent.css 的容器查询完成，与同排「自动/技能/默认」控件同一套写法。
    const currentLabelParts = adaptiveTrigger && current ? triggerLabelParts(config, current, creationVariant, showConfiguredModelName) : null;

    useLayoutEffect(() => {
        if (!open) return;
        const updateAvailableHeight = () => {
            const { top, bottom } = triggerRef.current!.getBoundingClientRect();
            setAvailableHeight(Math.max(top, window.innerHeight - bottom));
        };
        updateAvailableHeight();
        window.addEventListener("resize", updateAvailableHeight);
        window.addEventListener("scroll", updateAvailableHeight, true);
        return () => {
            window.removeEventListener("resize", updateAvailableHeight);
            window.removeEventListener("scroll", updateAvailableHeight, true);
        };
    }, [open]);

    useEffect(() => {
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [pickerId]);

    useEffect(() => {
        if (!open) return;
        // 画布拖拽从 pointerdown 开始，须在捕获阶段关闭 Portal 菜单，避免菜单与触发器分离。
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
            setOpen(false);
        };
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
    }, [open]);

    const setPickerOpen = (nextOpen: boolean) => {
        if (nextOpen && !options.length && !platformIdentity) onMissingConfig?.();
        if (nextOpen) window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
        setOpen(nextOpen);
    };
    const focusMenuOption = (last = false) => {
        window.requestAnimationFrame(() => {
            const buttons = Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>("[data-model-picker-item]:not(:disabled)") ?? []).filter((button) => button.getClientRects().length > 0);
            const target = last ? buttons.at(-1) : buttons[0];
            focusPickerOption(target);
        });
    };
    const handleTriggerKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        setPickerOpen(true);
        focusMenuOption(event.key === "ArrowUp");
    };
    const handleMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Escape") {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus({ preventScroll: true });
            return;
        }
    };
    function renderModelOption(logicalGroup: ModelPickerGroup, modelGroup: DisplayModelGroup) {
        const selected = modelGroup.models.includes(current);
        const usable = modelDisabledReason ? modelGroup.models.filter((item) => !modelDisabledReason(item)) : modelGroup.models;
        const model = usable.length ? compatibleModelInGroup(config, usable, selectionRequirements, selected ? current : undefined) : undefined;
        const displayModel = model || (selected ? current : modelGroup.models[0]);
        const disabledReason = model ? "" : usable.length ? modelCompatibilityError(config, usable[0], selectionRequirements) || "当前输入不符合该模型能力" : modelDisabledReason?.(modelGroup.models[0]) || "该模型不可用";
        return (
            <button
                key={modelGroup.key}
                type="button"
                data-model-picker-item
                data-model-id={modelOptionName(displayModel)}
                role="option"
                aria-selected={selected}
                aria-disabled={Boolean(disabledReason)}
                disabled={Boolean(disabledReason)}
                className="canvas-model-picker-option disabled:cursor-not-allowed disabled:opacity-45"
                style={{ background: selected ? theme.toolbar.activeBg : "transparent", color: theme.node.text }}
                onClick={() => {
                    if (!model) return;
                    void selectModel(model);
                }}
            >
                <ModelLabel
                    config={config}
                    model={displayModel}
                    capability={capability}
                    theme={theme}
                    creationVariant
                    showConfiguredModelName={showConfiguredModelName}
                    label={logicalGroup.kind === "product" ? modelGroup.label : undefined}
                    requirements={requirements}
                    showPrice={showOptionPrices && catalogVerified}
                    catalogVerified={catalogVerified}
                    disabledReason={disabledReason}
                    showDescription
                />
                <span className="canvas-model-picker-option-check ml-1 shrink-0" aria-hidden="true">
                    {selected ? <Check className="size-full" style={{ color: theme.node.activeStroke }} /> : null}
                </span>
            </button>
        );
    }
    const content = (
        <div
            ref={menuRef}
            data-canvas-no-zoom
            className="ow-studio-picker-menu creation-model-picker-menu"
            style={{ "--canvas-model-picker-available-height": `${availableHeight}px` } as CSSProperties}
            role="dialog"
            aria-label={placeholder}
            onKeyDown={handleMenuKeyDown}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {open && (
                <ModelPickerPanel
                    layout={mediaHierarchy ? "media" : "text"}
                    series={pickerSeries}
                    optionRole="listbox"
                    isSelected={({ item }) => item.models.includes(current)}
                    exactID={({ item }) => modelOptionName(item.models[0] || "")}
                    keywords={(option) => option.keywords}
                    labels={{
                        search: "搜索模型",
                        placeholder: "搜索系列、模型、型号或标签",
                        series: "系列",
                        models: "模型",
                        variants: "型号",
                        back: "返回模型列表",
                        noMatches: "没有匹配的模型",
                        empty: catalogStatus === "error" ? "目录恢复后可选择平台型号" : catalogStatus === "loading" || hasMore ? "" : emptyModelLabel(config, capability),
                    }}
                    renderOption={({ group, item }) => renderModelOption(group, item)}
                    renderGroupHeading={(group) => {
                        const logical = group.options[0]?.group;
                        if (capability === "text" || mediaHierarchy || !logical?.series || logical.models.length < 2) return null;
                        return (
                            <div className="canvas-model-picker-logical-summary">
                                <strong>{group.label}</strong>
                                <GroupModelSummary config={config} group={logical} />
                            </div>
                        );
                    }}
                    notice={
                        <>
                            {detailError && (
                                <div role="alert" className="canvas-model-picker-catalog-error">
                                    {detailError}
                                </div>
                            )}
                            {detailLoading && (
                                <div role="status" className="sr-only">
                                    正在加载模型参数…
                                </div>
                            )}
                            {platformIdentity && !completeMedia && catalogStatus === "ready" && hasMore && (
                                <div className={catalogError ? "canvas-model-picker-catalog-error" : "sr-only"}>
                                    {catalogError && <span role="alert">{catalogError}</span>}
                                    {loadingMore || !catalogError ? (
                                        <span role="status">正在加载模型目录…</span>
                                    ) : (
                                        <button type="button" onClick={() => void loadRemainingModelCatalog().catch(() => {})}>
                                            重试加载
                                        </button>
                                    )}
                                </div>
                            )}
                            {platformIdentity && catalogError && (
                                <div className="canvas-model-picker-catalog-error" role="alert">
                                    <span>{catalogError || "模型目录加载失败"}</span>
                                    <button type="button" onClick={() => void refreshSystemChannels().catch(() => {})}>
                                        重试加载
                                    </button>
                                </div>
                            )}
                            {platformIdentity && !completeMedia && catalogStatus === "loading" && (
                                <div role="status" className="sr-only">
                                    正在获取模型目录…
                                    {!modelFilter && options.length === 0 && (
                                        <ul>
                                            {preview
                                                .filter((row) => !capability || row.model_type === capability)
                                                .map((row) => (
                                                    <li key={row.id}>{row.display_name || row.model_name}</li>
                                                ))}
                                        </ul>
                                    )}
                                </div>
                            )}
                        </>
                    }
                />
            )}
        </div>
    );

    return (
        <div className={cn(fullWidth ? "w-full min-w-0" : "w-fit max-w-full")} onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
            <Popover
                ref={popoverRef}
                open={open}
                onOpenChange={setPickerOpen}
                trigger="click"
                placement="bottomLeft"
                align={{ overflow: { adjustY: true, shiftX: true } }}
                arrow={false}
                motion={{ motionName: "" }}
                content={content}
                classNames={{
                    root: cn("canvas-model-picker-popover", "creation-model-picker-popover", popoverClassName),
                    container: cn("canvas-composer-popover-surface", "creation-model-picker-surface"),
                    content: "canvas-composer-popover-content",
                }}
                // 弹窗与发起它的输入框同一表面：画布入口取节点面板色，工作台入口回退到 --user-surface-raised（model-picker.css）。
                styles={{
                    container: (!inSpatialWorkspace
                        ? {}
                        : {
                              "--model-picker-surface": theme.node.panel,
                              "--model-picker-ink": theme.node.text,
                              "--model-picker-edge": theme.toolbar.border,
                          }) as CSSProperties,
                }}
            >
                <button
                    ref={triggerRef}
                    type="button"
                    className={cn("canvas-composer-model-picker", fullWidth ? "w-full" : "min-w-36 max-w-full", className)}
                    aria-haspopup="dialog"
                    aria-expanded={open}
                    aria-busy={selectionLoading || catalogStatus === "loading"}
                    data-model-id={current ? modelOptionName(current) : undefined}
                    aria-label={placeholder}
                    title={detailError || catalogError || (current ? pickerModelOptionLabel(config, current, showConfiguredModelName) : placeholder)}
                    onKeyDown={handleTriggerKeyDown}
                >
                    <span className="canvas-model-picker-label flex min-w-0 items-center gap-2">
                        <span className="canvas-model-picker-trigger-icon">{selectionLoading ? <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <ModelIcon config={config} model={current} />}</span>
                        <span className="canvas-model-picker-trigger-text min-w-0 flex-1 truncate">
                            {current ? (
                                adaptiveTrigger && currentLabelParts ? (
                                    <>
                                        <span className="canvas-model-picker-trigger-primary">{currentLabelParts.primary}</span>
                                        {currentLabelParts.secondary ? <span className="canvas-model-picker-trigger-secondary">{` · ${currentLabelParts.secondary}`}</span> : null}
                                    </>
                                ) : creationVariant ? (
                                    pickerModelDisplayName(config, current, showConfiguredModelName)
                                ) : (
                                    pickerModelOptionLabel(config, current, showConfiguredModelName)
                                )
                            ) : (
                                placeholder
                            )}
                        </span>
                        {isCurrentCustomChannel ? <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人</span> : null}
                        {showSelectedPrice && catalogVerified ? <ModelPrice price={currentPrice} /> : null}
                    </span>
                    {detailError || catalogError ? (
                        <AlertCircle className="canvas-model-picker-chevron text-red-500" aria-label={detailError || catalogError || undefined} />
                    ) : (
                        <ChevronDown className={cn("canvas-model-picker-chevron", open && "is-open")} aria-hidden="true" />
                    )}
                </button>
            </Popover>
            {!open && detailLoading && (
                <span role="status" className="sr-only">
                    正在加载模型参数…
                </span>
            )}
            {!open && detailError && (
                <span role="alert" className="sr-only">
                    {detailError}
                </span>
            )}
        </div>
    );
}

function focusPickerOption(target: HTMLButtonElement | null | undefined) {
    if (!target) return;
    target.focus({ preventScroll: true });
    // Only reveal the focused row inside its pane; scrolling portal ancestors moves the page.
    const pane = target.closest<HTMLElement>("[data-pane]");
    if (!pane) return;
    const row = target.getBoundingClientRect();
    const top = pane.getBoundingClientRect().top + pane.clientTop;
    const bottom = top + pane.clientHeight;
    const delta = row.top < top ? row.top - top : row.bottom > bottom ? row.bottom - bottom : 0;
    if (delta) pane.scrollTop += delta;
}

function emptyModelLabel(config: AiConfig, capability?: ModelCapability) {
    const label = capability === "image" ? "生图" : capability === "video" ? "视频" : capability === "text" ? "文本" : capability === "audio" ? "音频" : "";
    if (capability && config.models.length) return `暂无支持当前输入的${label}模型`;
    return config.models.length ? `暂无匹配的${label}模型` : "当前没有可用模型，请联系管理员或检查模型配置";
}

const mediaTagColors: ModelTag["color"][] = ["green", "pink", "blue"];

function mediaReferenceTags(config: AiConfig, model: string, kind: string, publishedTags: string[]) {
    if (kind !== "image" && kind !== "video") return publishedTags;
    const tags = publishedTags.filter((tag) => !/^(?:参考图(?:片)?\s*(?:最多\s*)?[×x:：]?\s*\d+\s*张?|\d+\s*张?\s*参考图(?:片)?|图\s*[×x]\s*\d+)$/.test(tag.trim()));
    const limit = publishedReferenceCapacity(config, model, ["reference_image"]);
    if (limit === undefined) return tags;
    if (limit === 0 && kind === "video") {
        const frames = (
            [
                ["first_frame", "首帧"],
                ["last_frame", "尾帧"],
            ] as const
        ).filter(([role]) => (publishedReferenceCapacity(config, model, [role]) ?? 0) > 0);
        if (frames.length) return [...frames.map(([, label]) => label), ...tags.filter((tag) => !frames.some(([, label]) => label === tag))];
    }
    const label = limit === 0 ? "参考图 0 张" : Number.isFinite(limit) ? `参考图最多 ${limit} 张` : "支持参考图";
    return [label, ...tags.filter((tag) => tag !== label)];
}

export function ModelLabel({
    config,
    model,
    capability,
    theme,
    creationVariant,
    showConfiguredModelName,
    label,
    showPrice,
    catalogVerified = true,
    disabledReason,
    showDescription,
}: {
    config: AiConfig;
    model: string;
    capability?: ModelCapability;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    creationVariant: boolean;
    showConfiguredModelName: boolean;
    label?: string;
    requirements?: ModelRequirements;
    showPrice: boolean;
    catalogVerified?: boolean;
    disabledReason?: string;
    showDescription: boolean;
}) {
    const meta = modelMenuMeta(model, capability);
    const channel = resolveModelChannel(config, model);
    const logicalCost = channel.modelDetails?.find((item) => item.model === modelOptionName(model));
    const platform = logicalCost?.platform;
    const presentation = platform?.presentation;
    const platformStatus = platform && <PlatformHealthIndicator health={presentation?.health} available={Boolean(logicalCost?.available) && presentation?.availability.state !== "unavailable"} confirmed={catalogVerified} compact />;
    if (platform) {
        const title = platform.content?.display_name?.trim() || modelChannelLabel(config, model);
        const publishedTags = presentation?.tags ?? platform.content?.tags ?? logicalCost?.tags?.map((tag) => tag.text) ?? [];
        const tags = mediaReferenceTags(config, model, platform.model_type, publishedTags);
        const price = platformModelCompactPriceLabel(platform);
        const details = platformModelPriceDetails(platform);
        return (
            <span className="canvas-model-picker-media-row">
                <span className="canvas-model-picker-option-logo">
                    <ModelIcon config={config} model={model} />
                </span>
                <span className="canvas-model-picker-media-copy">
                    <span className="canvas-model-picker-media-heading">
                        <strong title={title}>{title}</strong>
                        {showPrice && <ModelPrice price={{ label: price, title: details || price }} />}
                        {platformStatus}
                    </span>
                    {title !== platform.model_name && <code title={platform.model_name}>{platform.model_name}</code>}
                    {tags.length > 0 && (
                        <span className="model-tags" aria-label="模型标签">
                            {tags.slice(0, 3).map((tag, index) => (
                                <span key={index} className="model-tag" data-color={mediaTagColors[index]} title={tag}>
                                    {tag}
                                </span>
                            ))}
                            {tags.length > 3 && (
                                <span className="model-tag-count" title={tags.slice(3).join("、")} aria-label={tags.slice(3).join("、")}>
                                    +{tags.length - 3}
                                </span>
                            )}
                        </span>
                    )}
                    {disabledReason && <small>{disabledReason}</small>}
                </span>
            </span>
        );
    }
    const logicalSpec = logicalCost?.logicalCapabilitySpec;
    const videoProfile = capability === "video" ? modelCapabilityConfigFor(config, model).video : undefined;
    const videoSummary = videoProfile ? [videoProfile.durationSupported === false ? "" : formatDurationSummary(videoProfile), videoProfile.resolutions.map((item) => item.toUpperCase()).join("/")].filter(Boolean).join(" · ") : "";
    // 文本模型同样标出能识别几张图、几个视频；未开启识图 / 视频识别时上限为 0，不出标签。
    const textReferences = capability === "text" ? modelCapabilityConfigFor(config, model).text?.references : undefined;
    const capabilityTag = referenceCapabilityTag(videoProfile?.references ?? textReferences);
    const modelTags = logicalCost?.platform ? presentation?.tags.map((text) => ({ text, color: "blue" as const })) || logicalCost.tags : capabilityTag ? [capabilityTag, ...(logicalCost?.tags || [])] : logicalCost?.tags;
    const features = platformFeatureSummaries(presentation?.features || []);
    const capabilitySummary = disabledReason || presentation?.summary || logicalCost?.description?.trim() || (isDirectSystemModel(config, model) ? "" : logicalSpec ? logicalCapabilitySummary(logicalSpec) : videoProfile ? videoSummary : meta.description);
    return (
        <span className="flex w-full min-w-0 items-center gap-2 overflow-hidden py-0">
            <span className="canvas-model-picker-option-logo grid size-6 shrink-0 place-items-center">
                <ModelIcon config={config} model={model} />
            </span>
            <span className="min-w-0 flex-1 overflow-hidden">
                <span className="canvas-model-picker-option-heading">
                    <span className="canvas-model-picker-option-title flex min-w-0 items-center gap-2">
                        <span className="canvas-model-picker-option-name text-[var(--fs-label)] font-medium leading-none truncate !flex-initial max-w-full" title={label || pickerModelDisplayName(config, model, showConfiguredModelName)}>
                            {label || pickerModelDisplayName(config, model, showConfiguredModelName)}
                        </span>
                        {channel.scope !== "system" ? <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人</span> : null}
                    </span>
                    {showPrice ? (
                        <span className="canvas-model-picker-option-price">
                            {/* 候选模型展示自身价目；当前参数的精确报价只在选中后的触发器显示。 */}
                            <ModelPrice price={modelMenuPrice(config, model)} />
                        </span>
                    ) : null}
                    {platformStatus ?? <ModelAvailabilityBadge availability={modelAvailability(config, model)} available={logicalCost?.available ?? true} showAvailability={channel.scope === "system" && Boolean(modelAvailability(config, model))} />}
                </span>
                {logicalCost?.platform && logicalCost.platform.model_name !== (label || pickerModelDisplayName(config, model, showConfiguredModelName)) && <code className="block text-xs break-all">{logicalCost.platform.model_name}</code>}
                <Popover content={<div className="platform-model-description">{presentation?.description || capabilitySummary}</div>} trigger={["hover", "focus"]} arrow={false}>
                    <span
                        className={cn("canvas-model-picker-description mt-1 block", showDescription && "is-visible")}
                        style={{ color: theme.node.muted }}
                        tabIndex={presentation?.description ? 0 : undefined}
                        title={presentation?.description || capabilitySummary}
                    >
                        {capabilitySummary}
                    </span>
                </Popover>
                <ModelTags tags={modelTags} />
                {features.length > 0 && (
                    <span className="platform-model-features" aria-label="已发布能力">
                        {features.slice(0, 2).map((feature) => (
                            <span key={feature.key} title={`${feature.scope}\n${feature.labels.join(" · ")}`}>
                                <small>{feature.scope}</small>
                                <span>
                                    {feature.labels.slice(0, 3).join(" · ")}
                                    {feature.labels.length > 3 ? ` · +${feature.labels.length - 3}` : ""}
                                </span>
                            </span>
                        ))}
                        {features.length > 2 && (
                            <small
                                title={features
                                    .slice(2)
                                    .map((feature) => `${feature.scope}: ${feature.labels.join(" · ")}`)
                                    .join("\n")}
                            >
                                另有 {features.length - 2} 组协议能力
                            </small>
                        )}
                    </span>
                )}
            </span>
            {!logicalCost?.platform && !creationVariant && meta.time ? (
                <span className="shrink-0 rounded-full px-2 py-0.5 text-[var(--fs-tiny)] tabular-nums" style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}>
                    {meta.time}
                </span>
            ) : null}
        </span>
    );
}

function logicalCapabilitySummary(spec: NonNullable<NonNullable<AiConfig["channels"][number]["modelDetails"]>[number]["logicalCapabilitySpec"]>) {
    const operationLabels: Record<string, string> = {
        text_to_video: "文生视频",
        image_to_video: "图生视频",
        reference_to_video: "全模态参考",
        audio_to_video: "音频生视频",
        extend: "视频续写",
        inpaint: "局部修改",
        replace_element: "元素替换",
        camera_motion: "运镜调整",
        style_transfer: "风格迁移",
    };
    const inputLabels: Record<string, { label: string; unit: string }> = {
        image: { label: spec.capability === "text" ? "图片理解" : "参考图片", unit: "张" },
        video: { label: spec.capability === "text" ? "视频理解" : "参考视频", unit: "个" },
        audio: { label: "参考音频", unit: "个" },
        mask: { label: "蒙版", unit: "张" },
    };
    const optionLabels: Record<string, string> = {
        size: "画面比例",
        aspectRatio: "画面比例",
        quality: "生成质量",
        count: "输出数量",
        videoSeconds: "视频时长",
        duration: "视频时长",
        vquality: "输出分辨率",
        resolution: "输出分辨率",
        audioVoice: "音色",
        audioFormat: "音频格式",
        audioSpeed: "语速",
    };
    const values: string[] = [];
    values.push(...(spec.operations || []).map((operation) => operationLabels[operation] || operation));
    for (const [name, constraint] of Object.entries(spec.inputs || {})) {
        if (constraint.max <= 0) continue;
        const definition = inputLabels[name];
        if (!definition) continue;
        values.push(spec.capability === "text" ? `支持${definition.label}` : `${definition.label}最多 ${constraint.max}${definition.unit}`);
    }
    for (const [name, constraint] of Object.entries(spec.options || {})) {
        const label = optionLabels[name];
        if (!label) continue;
        if (constraint.values?.length) values.push(`${label} ${constraint.values.map(publicScalarLabel).join("/")}`);
        else if (constraint.min !== undefined && constraint.max !== undefined) values.push(`${label} ${constraint.min}-${constraint.max}`);
    }
    return values.slice(0, 2).join(" · ") || "智能匹配当前输入";
}

function publicScalarLabel(value: unknown) {
    if (value === true) return "支持";
    if (value === false) return "关闭";
    return String(value);
}

function formatDurationSummary(profile: NonNullable<ReturnType<typeof modelCapabilityConfigFor>["video"]>) {
    const values = videoDurationOptions(profile);
    if (profile.duration.selection === "enum") return values.map((item) => `${item}s`).join("/");
    return `${profile.duration.min || values[0]}-${profile.duration.max || values[values.length - 1]}s`;
}

type ModelMenuPrice = { label: string; title: string };

function modelMenuPrice(config: AiConfig, model: string): ModelMenuPrice | undefined {
    const published = resolveModelChannel(config, model).modelDetails?.find((item) => item.model === modelOptionName(model))?.platform;
    if (!published) return undefined;
    return {
        label: platformModelCompactPriceLabel(published),
        title: platformModelPriceDetails(published),
    };
}

function pickerModelDisplayName(config: AiConfig, model: string, showConfiguredModelName: boolean) {
    const cost = resolveModelChannel(config, model).modelDetails?.find((entry) => entry.model === modelOptionName(model));
    if (cost?.platform?.model_type === "video" || cost?.platform?.model_type === "image") return modelChannelLabel(config, model);
    const name = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    const channelLabel = modelChannelLabel(config, model);
    return isDirectSystemModel(config, model) && channelLabel !== name ? `${name} · ${channelLabel}` : name;
}

function pickerModelOptionLabel(config: AiConfig, model: string, showConfiguredModelName: boolean) {
    const displayName = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    const channel = resolveModelChannel(config, model);
    return channel.scope === "system" ? pickerModelDisplayName(config, model, showConfiguredModelName) : `${displayName}（${channel.name}）`;
}

// 触发器文案两段拆分，与 pickerModelDisplayName / pickerModelOptionLabel 一一对应（default 变体
// 直连系统模型也要带「· 渠道标签」，渠道模型带「（渠道名）」），仅把次要段拆进独立 span。
// 展示名与模型名相同（未设置展示名）时省去第二段，避免「x · x」重复。
function triggerLabelParts(config: AiConfig, model: string, creationVariant: boolean, showConfiguredModelName: boolean): { primary: string; secondary: string } {
    const displayName = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    let secondary = "";
    if (isDirectSystemModel(config, model)) {
        secondary = modelChannelLabel(config, model);
    } else if (!creationVariant) {
        const channel = resolveModelChannel(config, model);
        if (channel.scope !== "system") secondary = `（${channel.name}）`;
    }
    return { primary: displayName, secondary: secondary && secondary !== displayName ? secondary : "" };
}

function ModelPrice({ price }: { price?: ModelMenuPrice }) {
    if (!price) return null;
    return (
        <Popover
            content={
                <div className="model-picker-price-details">
                    {price.title.split(" · ").map((item, index) => (
                        <div className="model-picker-price-detail" key={index}>
                            {item}
                        </div>
                    ))}
                </div>
            }
            trigger={["hover", "focus"]}
            placement="topLeft"
            arrow={false}
        >
            <span
                className="model-picker-price inline-flex shrink-0 items-center text-[var(--fs-tiny)] font-semibold"
                tabIndex={price.title ? 0 : undefined}
                aria-label={spokenPlatformPrice([price.label, price.title].filter(Boolean).join("；"))}
                onClick={(event) => event.stopPropagation()}
            >
                {price.label}
            </span>
        </Popover>
    );
}

function modelAvailability(config: AiConfig, model: string): PublicChannelModelAvailability | undefined {
    if (!model) return undefined;
    const channel = resolveModelChannel(config, model);
    return channel.modelDetails?.find((item) => item.model === modelOptionName(model))?.availability;
}

function groupAvailability(config: AiConfig, group: ModelPickerGroup): PublicChannelModelAvailability | undefined {
    if (group.platformOwned) return undefined;
    for (const mg of group.models) {
        for (const m of mg.models) {
            const avail = modelAvailability(config, m);
            if (avail) return avail;
        }
    }
    return undefined;
}

function GroupModelSummary({ config, group }: { config: AiConfig; group: ModelPickerGroup }) {
    if (!group.platformOwned)
        return (
            <>
                <span className="canvas-model-picker-brand-subtext">
                    {group.models.length} 个型号{group.scope ? ` · ${group.scope}` : ""}
                </span>
                {groupAvailability(config, group) && <ModelRecentHealthTrack availability={groupAvailability(config, group)} />}
            </>
        );
    const price = group.series?.modelType === "text" ? "" : platformPriceRangesLabel(group.platform?.price_summary || []);
    return (
        <span className="platform-group-summary">
            <span>
                {group.platform ? `${group.platform.available_count} 个可用型号` : `${group.models.length} 个型号`} · {group.scope}
            </span>
            {group.platform?.health?.state === "ready" && group.platform.health.sample_count > 0 && group.platform.health.success_rate != null && <PlatformHealthTrack health={group.platform.health} />}
            {price && (
                <span className="truncate" title={platformPriceConditions(group.platform?.price_summary || [])}>
                    <span aria-hidden="true">{price}</span>
                    <span className="sr-only">{spokenPlatformPrice(price)}</span>
                </span>
            )}
        </span>
    );
}

export function PlatformHealthTrack({ health }: { health?: PlatformModelHealth }) {
    const label = platformHealthLabel(health);
    const title = `生成成功率 · 24 小时桶（含当前小时） · ${label} · ${health?.sample_count || 0} 个样本`;
    return (
        <span className="platform-health-track" role="img" aria-label={title} title={title}>
            {health?.buckets.map((bucket) => (
                <span
                    key={bucket.timestamp}
                    className={cn("model-picker-availability-pill", `is-${platformHealthTone(bucket.success_rate)}`)}
                    title={`${new Date(bucket.timestamp * 1000).toLocaleString()}：${bucket.success_rate === null ? "无样本" : `${bucket.success_rate}%`}，${bucket.success_count}/${bucket.sample_count}`}
                />
            ))}
            <span>{label}</span>
        </span>
    );
}

function healthBucketLabel(bucket: NonNullable<PlatformModelHealth["buckets"]>[number]) {
    return `${new Date(bucket.timestamp * 1000).toLocaleString()}：${bucket.success_rate === null ? "无样本" : `${bucket.success_rate}%`}，${bucket.success_count}/${bucket.sample_count}`;
}

function PlatformHealthIndicator({ health, available, confirmed = true, compact = false }: { health?: PlatformModelHealth; available: boolean; confirmed?: boolean; compact?: boolean }) {
    const current = !confirmed ? "暂不可用" : available ? "可调用" : "不可调用";
    const statusTag = (
        <span className="model-tag canvas-model-picker-variant-status min-w-[4em]" data-color={confirmed && available ? "green" : undefined} data-callable={confirmed && available}>
            {current}
        </span>
    );
    if (!confirmed || health?.state !== "ready" || health.sample_count <= 0 || health.success_rate == null) return statusTag;
    const label = platformHealthLabel(health);
    const title = `${current}；近 24 小时生成成功率：${label}`;
    const content = (
        <div className="model-picker-availability-popover">
            <div className="model-picker-availability-popover-head">
                <strong>{compact ? "型号生成成功率" : "模型生成成功率"}</strong>
                <span>{label}</span>
            </div>
            <PlatformHealthTrack health={health} />
            <div className="model-picker-availability-popover-meta">平台范围 · 24 小时桶（含当前小时） · {health?.sample_count || 0} 个样本</div>
            {health && (
                <div className="model-picker-availability-popover-meta">
                    {new Date(health.window_start * 1000).toLocaleString()} — {new Date(health.sampled_at * 1000).toLocaleString()}
                </div>
            )}
            <div className="platform-health-hours" role="list" aria-label="每小时生成统计">
                {health?.buckets.map((bucket) => (
                    <div key={bucket.timestamp} role="listitem">
                        {healthBucketLabel(bucket)}
                    </div>
                ))}
            </div>
            <div className="model-picker-availability-popover-foot">当前{current}。绿 ≥90%，黄 ≥70%，红 &lt;70%，灰无样本。生成后的保存与费用处理另行记录。</div>
        </div>
    );
    return (
        <Popover content={content} trigger={["hover", "focus"]} placement="topRight" arrow={false}>
            <span
                className={cn("model-picker-availability", compact && "is-variant")}
                tabIndex={compact ? undefined : 0}
                role="img"
                aria-label={compact ? title : [title, ...(health?.buckets.map(healthBucketLabel) || [])].join("；")}
                title={title}
                onClick={compact ? undefined : (event) => event.stopPropagation()}
            >
                {compact ? <PlatformHealthTrack health={health} /> : <span>{label}</span>}
            </span>
        </Popover>
    );
}

export function ModelRecentHealthTrack({ availability, inPopover = false }: { availability?: PublicChannelModelAvailability; inPopover?: boolean }) {
    const recentResults = availability?.recentResults ?? [];
    const successCount = recentResults.filter(Boolean).length;
    const failCount = recentResults.filter((item) => item === false).length;
    const hasRuns = recentResults.length > 0;
    const title = hasRuns ? `最近 ${recentResults.length} 次调用：${successCount} 成功，${failCount} 失败` : "近期暂无调用记录";

    return (
        <span className={cn("model-picker-availability-track", inPopover && "in-popover")} title={title} aria-label={title}>
            {Array.from({ length: 10 }).map((_, idx) => {
                const hasRun = idx < recentResults.length;
                const isSuccess = hasRun ? recentResults[idx] : null;
                const stateClass = isSuccess === true ? "is-success" : isSuccess === false ? "is-failed" : "is-empty";
                return (
                    <span key={idx} className={cn("model-picker-availability-pill", inPopover && "in-popover", stateClass)} title={inPopover ? (hasRun ? `第 ${idx + 1} 次：${isSuccess ? "成功" : "失败"}` : `槽位 ${idx + 1}：未发生调用`) : undefined} />
                );
            })}
        </span>
    );
}

function ModelAvailabilityBadge({ availability, available, showAvailability }: { availability?: PublicChannelModelAvailability; available: boolean; showAvailability: boolean }) {
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    if (!showAvailability) return null;
    const recentResults = availability?.recentResults ?? [];
    const successCount = recentResults.filter(Boolean).length;
    const failCount = recentResults.filter((item) => item === false).length;
    const hasRuns = recentResults.length > 0;

    const label = availability?.dataState === "ready" && availability.rate24h !== null ? `${Math.round(availability.rate24h * 100)}%` : availability?.dataState === "insufficient" ? "数据不足" : "暂无数据";
    const trend = availability?.trend7d || [];
    const trendSamples = trend.reduce((total, item) => total + item.sampleCount, 0);
    const summary = hasRuns
        ? `最近${recentResults.length}次调用：${successCount}成功、${failCount}失败；当前${available ? "可用" : "不可用"}`
        : availability
          ? `当前${available ? "可用" : "不可用"}；近24小时${label}，暂无近期调用记录`
          : `当前${available ? "可用" : "不可用"}；历史成功率暂不可用`;

    const content = availability ? (
        <div className="model-picker-availability-popover">
            <div className="model-picker-availability-popover-head">
                <strong>最近 10 次调用</strong>
                <span className={failCount > 0 ? "has-failures" : ""}>{hasRuns ? `${successCount} 成功 / ${failCount} 失败` : "暂无调用记录"}</span>
            </div>
            <div className="model-picker-availability-popover-meta">{hasRuns ? `共记录最近 ${recentResults.length} 次执行（绿=成功 红=失败 灰=无记录）` : "该模型近期尚无调用记录，默认展示10个空槽"}</div>
            <div style={{ margin: "6px 0 8px" }}>
                <ModelRecentHealthTrack availability={availability} inPopover />
            </div>
            <div className="model-picker-availability-popover-head" style={{ marginTop: 8 }}>
                <strong>近24小时成功率</strong>
                <span>{label}</span>
            </div>
            <div className="model-picker-availability-popover-meta">
                {availability.sampleCount24h} 次 create 尝试 · 7天样本 {trendSamples} 条
            </div>
            <div className="model-picker-availability-trend" aria-label="近7天成功率趋势">
                {trend.map((item) => {
                    const dayLabel = item.rate === null ? "暂无数据" : `${Math.round(item.rate * 100)}%`;
                    return (
                        <span key={item.day} className={`model-picker-availability-segment is-${item.dataState}`} title={`${item.day}：${dayLabel}，${item.sampleCount} 条`} style={item.rate === null ? undefined : { opacity: 0.35 + item.rate * 0.65 }} />
                    );
                })}
            </div>
            <div className="model-picker-availability-popover-foot">绿点=成功 · 红点=失败 · 灰点=空槽</div>
        </div>
    ) : null;
    return (
        <Popover ref={popoverRef} open={open} onOpenChange={setOpen} content={content} trigger={["hover", "focus"]} placement="topRight" arrow={false}>
            <span
                className={`model-picker-availability is-${availability?.dataState || "unavailable"}`}
                role="img"
                tabIndex={0}
                aria-label={summary}
                title={summary}
                onClick={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                <ModelRecentHealthTrack availability={availability} />
                <span className="model-picker-availability-label">{hasRuns ? `${successCount}/${recentResults.length}` : label}</span>
            </span>
        </Popover>
    );
}
function modelMenuMeta(model: string, capability?: ModelCapability): { description: string; time?: string } {
    const name = modelOptionName(model).toLowerCase();
    if (capability === "image") {
        if (name.includes("nano banana") || name.includes("nanobanana") || name.includes("imagen")) return { description: "Gemini 高质量图片生成，适合角色和商业成片" };
        if (name.includes("nano") || name.includes("pro")) return { description: "高质量图片生成，适合角色和商业成片" };
        if (name.includes("seedream")) return { description: "快速出图，适合批量探索风格" };
        if (name.includes("gpt") || name.includes("image")) return { description: "通用图片模型，提示词理解稳定" };
        return { description: "图片生成模型" };
    }
    if (capability === "video") {
        if (name.includes("veo") || name.includes("omni flash") || name.includes("omni-flash")) return { description: "Gemini 镜头生成与图生视频，适合成片流程", time: "3m" };
        if (name.includes("seedance") || name.includes("sora")) return { description: "镜头生成与图生视频，适合成片流程", time: "3m" };
        return { description: "视频生成模型", time: "3m" };
    }
    if (capability === "audio") return { description: "语音、音效或音乐生成", time: "20s" };
    if (name.includes("claude")) return { description: "长文本、推理与创意写作", time: "10s" };
    if (name.includes("gemini")) return { description: "多模态理解与快速文本生成", time: "10s" };
    if (name.includes("deepseek")) return { description: "推理、代码和结构化文本", time: "10s" };
    return { description: capability === "text" ? "文本生成模型" : "当前模型", time: "10s" };
}

export function ModelIcon({ config, model, icon }: { config?: AiConfig; model?: string; icon?: string }) {
    return <ModelLogo icon={icon || (config && model ? modelIcon(config, model) : "")} size={14} />;
}
