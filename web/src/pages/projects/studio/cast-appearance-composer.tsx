import { useEffect, useRef, useState, type ReactNode } from "react";
import { Popover } from "antd";
import { ArrowUp, Brush, ChevronDown, Expand, LoaderCircle, Minimize2, MoreHorizontal, Save, X } from "lucide-react";
import styles from "./drama-appearance-editor.module.css";
import "./cast-appearance-composer.css";

export type CastMetadataSection = "name" | "chapters" | "voice";
export type CastMetadataRequest = { castId: string; section: CastMetadataSection; sequence: number };

/** Drama's embedded appearance editor with the existing OAC action boundary. */
export function CastAppearanceComposer({
    castId,
    prompt,
    onPromptChange,
    disabled,
    metadataRequest,
    metadata,
    reference,
    modelLabel,
    ratio,
    resolution,
    onModelSettings,
    onSave,
    canSave,
    saving,
    onGenerate,
    canGenerate,
    generating,
    generateLabel,
    generateReason,
    onOpenCanvas,
    canvasOpening,
    notice,
}: {
    castId: string;
    prompt: string;
    onPromptChange: (value: string) => void;
    disabled: boolean;
    metadataRequest?: CastMetadataRequest;
    metadata: ReactNode;
    reference?: ReactNode;
    modelLabel: string;
    ratio: string;
    resolution?: string;
    onModelSettings?: () => void;
    onSave: () => void;
    canSave: boolean;
    saving: boolean;
    onGenerate: () => void;
    canGenerate: boolean;
    generating: boolean;
    generateLabel: string;
    generateReason?: string;
    onOpenCanvas: () => void;
    canvasOpening: boolean;
    notice?: ReactNode;
}) {
    const [expanded, setExpanded] = useState(false);
    const [optionsOpen, setOptionsOpen] = useState(false);
    const metadataRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (metadataRequest?.castId === castId) setOptionsOpen(true);
    }, [metadataRequest, castId]);
    useEffect(() => {
        if (!optionsOpen || metadataRequest?.castId !== castId) return;
        const frame = window.requestAnimationFrame(() => {
            const selector = metadataRequest.section === "name" ? 'input[aria-label="名称"],input[aria-label="造型名称"]' : metadataRequest.section === "voice" ? 'input[aria-label="声线"]' : 'input[aria-label="造型起始章"]';
            metadataRef.current?.querySelector<HTMLInputElement>(selector)?.focus();
        });
        return () => window.cancelAnimationFrame(frame);
    }, [optionsOpen, metadataRequest, castId]);
    return (
        <section
            className={`${styles.embedded} drama-appearance-composer${expanded ? ` ${styles.promptExpanded}` : ""}`}
            aria-label="形象资料与生成"
            onKeyDown={(event) => {
                if (expanded && event.key === "Escape" && !event.defaultPrevented) {
                    event.preventDefault();
                    event.stopPropagation();
                    setExpanded(false);
                }
            }}
        >
            <div className={styles.embeddedBody}>
                <div className={styles.embeddedInputs}>
                    <div className={styles.compactReferences}>
                        {reference}
                        <button type="button" className={styles.expandPrompt} aria-label={expanded ? "还原输入框" : "放大输入框"} title={expanded ? "还原输入框" : "放大输入框"} onClick={() => setExpanded((value) => !value)}>
                            {expanded ? <Minimize2 size={16} /> : <Expand size={16} />}
                        </button>
                    </div>
                    <textarea className={styles.compactPrompt} aria-label="生成提示词" placeholder="请输入形象描述…" maxLength={12000} value={prompt} disabled={disabled} onChange={(event) => onPromptChange(event.target.value)} />
                    {notice}
                    <div className={styles.compactToolbar}>
                        {onModelSettings ? (
                            <button type="button" className="drama-composer-model" aria-label="图片模型设置" title={modelLabel} onClick={onModelSettings}>
                                <span>{modelLabel}</span>
                                <ChevronDown size={12} />
                            </button>
                        ) : (
                            <span className="drama-composer-model" title={modelLabel}>
                                {modelLabel}
                            </span>
                        )}
                        <button type="button" className="drama-composer-spec" aria-label="图片规格" disabled={!onModelSettings} onClick={onModelSettings}>
                            {ratio}
                            {resolution ? ` · ${resolution.toUpperCase()}` : ""}
                        </button>
                        <button type="button" className={styles.toolIcon} aria-label="画布视图" title="画布视图" disabled={canvasOpening || disabled} onClick={onOpenCanvas}>
                            <Brush size={16} />
                        </button>
                        <Popover
                            open={optionsOpen}
                            onOpenChange={setOptionsOpen}
                            trigger="click"
                            placement="topRight"
                            rootClassName="drama-appearance-options"
                            content={
                                <div className={`${styles.editorOptionsPanel} drama-composer-metadata`} ref={metadataRef}>
                                    <header>
                                        <strong>形象资料 · 名称与外观</strong>
                                        <button type="button" aria-label="收起形象资料" onClick={() => setOptionsOpen(false)}>
                                            <X size={16} />
                                        </button>
                                    </header>
                                    {metadata}
                                    <footer className={styles.footer}>
                                        <button type="button" className="btn" onClick={() => setOptionsOpen(false)}>
                                            关闭
                                        </button>
                                        <button type="button" className="btn" aria-label="保存设定" disabled={!canSave || saving} onClick={onSave}>
                                            {saving ? <LoaderCircle size={14} className="animate-spin" /> : <Save size={14} />}保存设定
                                        </button>
                                    </footer>
                                </div>
                            }
                        >
                            <button type="button" className={styles.editorOptionsTrigger} aria-label="形象资料与更多操作" title="形象资料与更多操作" aria-expanded={optionsOpen}>
                                <MoreHorizontal size={17} />
                            </button>
                        </Popover>
                        <button type="button" className="drama-composer-generate" aria-label={generateLabel} title={generateReason || generateLabel} disabled={!canGenerate || generating} onClick={onGenerate}>
                            {generating ? <LoaderCircle size={18} className="animate-spin" /> : <ArrowUp size={21} />}
                        </button>
                    </div>
                </div>
            </div>
        </section>
    );
}
