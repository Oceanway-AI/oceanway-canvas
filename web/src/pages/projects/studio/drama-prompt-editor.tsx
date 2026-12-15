import { createContext, useContext, useEffect, useMemo, useRef, useState, type FocusEvent } from "react";
import { createPortal } from "react-dom";
import { Node as TiptapNode, Extension, type Editor } from "@tiptap/core";
import { EditorContent, NodeViewWrapper, ReactNodeViewRenderer, useEditor, type NodeViewProps } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import { Plugin, PluginKey, TextSelection, type EditorState, type Transaction } from "@tiptap/pm/state";
import type { Fragment } from "@tiptap/pm/model";
import { Clock3, Image as ImageIcon } from "lucide-react";
import { canvasResourceMentionToken, type CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import {
    DRAMA_PROMPT_DURATION,
    DRAMA_PROMPT_RESOURCE,
    dramaPromptDocumentPosition,
    dramaPromptNodeText,
    dramaPromptReferenceName,
    dramaPromptReferenceNode,
    dramaPromptTextOffset,
    normalizeDramaDuration,
    parseDramaPrompt,
} from "@/lib/drama/prompt-document";
import type { DramaPromptReference } from "@/lib/drama/asset-references";
import "./drama-prompt-editor.css";

export type DramaPromptEditorProps = {
    value: string;
    references: DramaPromptReference[];
    readOnly: boolean;
    onChange: (value: string) => void;
    onBlur?: () => void;
    onSubmit?: () => void;
    "aria-label"?: string;
    className?: string;
    maxDurationSeconds?: number;
};
type Hover = { id: string; token: string; left: number; top: number };
const PromptContext = createContext<{ references: CanvasResourceReference[]; readOnly: boolean; maximum: number; hover: (value: Hover | null) => void }>({ references: [], readOnly: true, maximum: Number.POSITIVE_INFINITY, hover: () => {} });

function ResourceToken({ node }: NodeViewProps) {
    const context = useContext(PromptContext);
    const reference = context.references.find((item) => item.id === node.attrs.referenceId && canvasResourceMentionToken(item) === node.attrs.canonicalToken);
    const label = reference ? dramaPromptReferenceName(reference) : String(node.attrs.label || node.attrs.token);
    const show = (target: HTMLElement) => {
        if (!reference?.previewUrl) return;
        const rect = target.getBoundingClientRect();
        context.hover({ id: reference.id, token: canvasResourceMentionToken(reference), left: Math.max(8, Math.min(rect.left, window.innerWidth - 230)), top: rect.bottom + 136 <= window.innerHeight ? rect.bottom + 8 : Math.max(8, rect.top - 136) });
    };
    return (
        <NodeViewWrapper
            as="span"
            contentEditable={false}
            className="drama-prompt-token"
            data-rich-token="true"
            data-type={node.attrs.assetKind}
            data-token-value={node.attrs.referenceId}
            data-oac-token={node.attrs.token}
            data-resource-key={reference?.previewStorageKey || reference?.storageKey || ""}
            title={reference?.previewUrl ? undefined : label}
            onMouseEnter={(event: React.MouseEvent<HTMLElement>) => show(event.currentTarget)}
            onMouseLeave={() => context.hover(null)}
        >
            {reference?.previewUrl ? <img src={reference.previewUrl} alt="" draggable={false} /> : <ImageIcon aria-hidden />}
            <span>{label}</span>
        </NodeViewWrapper>
    );
}

function DurationToken({ node, updateAttributes }: NodeViewProps) {
    const { readOnly, maximum } = useContext(PromptContext);
    const seconds = String(node.attrs.seconds || "0");
    const [draft, setDraft] = useState(() => Number(seconds).toFixed(1));
    const dirty = useRef(false);
    useEffect(() => {
        dirty.current = false;
        setDraft(Number(seconds).toFixed(1));
    }, [seconds]);
    const commit = () => {
        if (readOnly || !dirty.current) return;
        const normalized = normalizeDramaDuration(draft, seconds, maximum);
        dirty.current = false;
        setDraft(Number(normalized).toFixed(1));
        if (normalized !== seconds) updateAttributes({ seconds: normalized });
    };
    return (
        <NodeViewWrapper as="span" contentEditable={false} className="drama-prompt-duration" data-rich-token="true" data-type="duration-ms" data-token-value={Math.round(Number(seconds) * 1000)}>
            <Clock3 aria-hidden />
            {readOnly ? (
                <span>{Number(seconds).toFixed(1)}</span>
            ) : (
                <input
                    type="text"
                    inputMode="decimal"
                    aria-label="镜头时长（秒）"
                    value={draft}
                    onChange={(event) => {
                        dirty.current = true;
                        setDraft(event.target.value);
                    }}
                    onBlur={commit}
                    onKeyDown={(event) => {
                        if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                        if (event.key === "Enter") {
                            event.preventDefault();
                            event.stopPropagation();
                            commit();
                        }
                        if (event.key === "Escape") {
                            dirty.current = false;
                            setDraft(Number(seconds).toFixed(1));
                        }
                    }}
                />
            )}
            <span>s</span>
        </NodeViewWrapper>
    );
}

const ResourceNode = TiptapNode.create({
    name: DRAMA_PROMPT_RESOURCE,
    group: "inline",
    inline: true,
    atom: true,
    selectable: true,
    addAttributes: () => ({ referenceId: { default: "" }, canonicalToken: { default: "" }, token: { default: "" }, label: { default: "" }, assetKind: { default: "material" }, storageKey: { default: "" }, previewUrl: { default: "" } }),
    parseHTML: () => [{ tag: "span[data-drama-prompt-resource]" }],
    renderHTML: ({ node }) => ["span", { "data-drama-prompt-resource": "", "data-token-value": node.attrs.referenceId }, node.attrs.label],
    renderText: ({ node }) => node.attrs.token,
    addNodeView: () => ReactNodeViewRenderer(ResourceToken, { as: "span" }),
});
const DurationNode = TiptapNode.create({
    name: DRAMA_PROMPT_DURATION,
    group: "inline",
    inline: true,
    atom: true,
    selectable: true,
    addAttributes: () => ({ seconds: { default: "0" }, suffix: { default: "s" } }),
    parseHTML: () => [{ tag: "span[data-drama-prompt-duration]" }],
    renderHTML: ({ node }) => ["span", { "data-drama-prompt-duration": "" }, `${node.attrs.seconds}${node.attrs.suffix}`],
    renderText: ({ node }) => `${node.attrs.seconds}${node.attrs.suffix}`,
    addNodeView: () => ReactNodeViewRenderer(DurationToken, { as: "span" }),
});

type Session = { props: DramaPromptEditorProps; composing: boolean; lastValue: string };
type Mention = { from: number; to: number; query: string; left: number; top: number };
function clipboardText(fragment: Fragment, references: CanvasResourceReference[]) {
    const parts: string[] = [];
    fragment.forEach((node) => {
        if (node.type.name === DRAMA_PROMPT_RESOURCE) {
            const reference = references.find((item) => item.id === node.attrs.referenceId && canvasResourceMentionToken(item) === node.attrs.canonicalToken);
            parts.push(reference ? dramaPromptReferenceName(reference) : String(node.attrs.label || node.attrs.token));
        } else parts.push(node.isTextblock ? clipboardText(node.content, references) : dramaPromptNodeText(node.toJSON(), true));
    });
    return parts.join(fragment.firstChild?.isBlock ? "\n" : "");
}

function parsedPromptDocument(state: EditorState, references: CanvasResourceReference[], preserveOffset?: number) {
    const existing = new Map<string, Record<string, unknown>>();
    const key = (attrs: Record<string, unknown>) => JSON.stringify([attrs.referenceId, attrs.canonicalToken, attrs.token]);
    state.doc.descendants((node) => {
        if (node.type.name === DRAMA_PROMPT_RESOURCE) existing.set(key(node.attrs), node.attrs);
    });
    const parsed = parseDramaPrompt(dramaPromptNodeText(state.doc.toJSON()), references, preserveOffset);
    // Names and thumbnail URLs are live React props, not document edits. Keeping
    // stable atom attributes also keeps them outside the user's undo history.
    for (const paragraph of parsed.content || [])
        for (const node of paragraph.content || []) {
            if (node.type === DRAMA_PROMPT_RESOURCE && node.attrs) node.attrs = existing.get(key(node.attrs)) || node.attrs;
        }
    return state.schema.nodeFromJSON(parsed);
}

function replacePromptDifference(tr: Transaction, parsed: EditorState["doc"]) {
    const atoms = (doc: EditorState["doc"]) => {
        const spans: Array<{ from: number; to: number; key: string }> = [];
        doc.descendants((node, position) => {
            if (node.type.name !== DRAMA_PROMPT_RESOURCE && node.type.name !== DRAMA_PROMPT_DURATION) return;
            const from = dramaPromptTextOffset(doc, position);
            spans.push({ from, to: from + dramaPromptNodeText(node.toJSON()).length, key: JSON.stringify(node.toJSON()) });
        });
        return spans;
    };
    const before = atoms(tr.doc),
        after = atoms(parsed);
    const differs = (item: (typeof before)[number], list: typeof before) => !list.some((other) => item.from === other.from && item.to === other.to && item.key === other.key);
    const changes = [...before.filter((item) => differs(item, after)), ...after.filter((item) => differs(item, before))].sort((a, b) => a.from - b.from);
    const regions: Array<{ from: number; to: number }> = [];
    for (const change of changes) {
        const last = regions.at(-1);
        if (last && change.from < last.to) last.to = Math.max(last.to, change.to);
        else regions.push({ from: change.from, to: change.to });
    }
    // Keep intervening text undo steps intact when several tokens change.
    for (const region of regions.reverse()) {
        const from = dramaPromptDocumentPosition(tr.doc, region.from),
            to = dramaPromptDocumentPosition(tr.doc, region.to);
        tr.replace(from, to, parsed.slice(dramaPromptDocumentPosition(parsed, region.from), dramaPromptDocumentPosition(parsed, region.to)));
    }
    return tr;
}

function syncAtoms(editor: Editor, references: CanvasResourceReference[], preserveCaret = false) {
    const { state } = editor;
    const head = dramaPromptTextOffset(state.doc, state.selection.head);
    const anchor = dramaPromptTextOffset(state.doc, state.selection.anchor);
    const parsed = parsedPromptDocument(state, references, preserveCaret && state.selection.empty && state.selection.$head.nodeBefore?.isText ? head : undefined);
    if (parsed.eq(state.doc)) return;
    const tr = replacePromptDifference(state.tr, parsed).setMeta("dramaPromptSync", true).setMeta("addToHistory", false).setMeta("preventUpdate", true);
    tr.setSelection(TextSelection.create(tr.doc, dramaPromptDocumentPosition(tr.doc, anchor), dramaPromptDocumentPosition(tr.doc, head)));
    editor.view.dispatch(tr);
}

export function DramaPromptEditor(props: DramaPromptEditorProps) {
    const latest = useRef<Session>({ props, composing: false, lastValue: props.value });
    latest.current.props = props;
    const [hover, setHover] = useState<Hover | null>(null);
    const [mention, setMention] = useState<Mention | null>(null);
    const [activeMention, setActiveMention] = useState(0);
    const mentionRef = useRef(mention);
    mentionRef.current = mention;
    const editorRef = useRef<Editor | null>(null);
    const wrapper = useRef<HTMLDivElement>(null);
    const readOnly = props.readOnly;
    const extensions = useMemo(
        () => [
            StarterKit.configure({
                blockquote: false,
                bold: false,
                bulletList: false,
                code: false,
                codeBlock: false,
                heading: false,
                horizontalRule: false,
                italic: false,
                listItem: false,
                listKeymap: false,
                orderedList: false,
                strike: false,
                link: false,
                underline: false,
                trailingNode: false,
            }),
            ResourceNode,
            DurationNode,
            Extension.create({
                name: "dramaPromptAtoms",
                addProseMirrorPlugins: () => [
                    new Plugin({
                        key: new PluginKey("dramaPromptAtoms"),
                        appendTransaction(transactions, _old, state) {
                            if (latest.current.composing || latest.current.props.readOnly || !transactions.some((transaction) => transaction.docChanged) || transactions.some((transaction) => transaction.getMeta("dramaPromptSync"))) return null;
                            const offset = dramaPromptTextOffset(state.doc, state.selection.head);
                            const parsed = parsedPromptDocument(state, latest.current.props.references, state.selection.empty && state.selection.$head.nodeBefore?.isText ? offset : undefined);
                            if (parsed.eq(state.doc)) return null;
                            const anchor = dramaPromptTextOffset(state.doc, state.selection.anchor);
                            const tr = replacePromptDifference(state.tr, parsed).setMeta("dramaPromptSync", true);
                            tr.setSelection(TextSelection.create(tr.doc, dramaPromptDocumentPosition(tr.doc, anchor), dramaPromptDocumentPosition(tr.doc, offset)));
                            return tr;
                        },
                    }),
                ],
            }),
        ],
        [],
    );
    const publish = (editor: Editor) => {
        const session = latest.current;
        if (session.props.readOnly || session.composing) return;
        const value = dramaPromptNodeText(editor.getJSON());
        if (value !== session.lastValue) {
            session.lastValue = value;
            session.props.onChange(value);
        }
    };
    const updateMention = (editor: Editor) => {
        if (latest.current.props.readOnly || latest.current.composing || !editor.state.selection.empty) {
            setMention(null);
            return;
        }
        const { $from, from } = editor.state.selection;
        const text = $from.parent.textBetween(0, $from.parentOffset, "\n", "\ufffc");
        const match = /[@＠]([^\s@＠]{0,40})$/.exec(text);
        if (!match) {
            setMention(null);
            return;
        }
        let coords;
        try {
            coords = editor.view.coordsAtPos(from);
        } catch {
            coords = editor.view.dom.getBoundingClientRect();
        }
        setMention({ from: from - match[1].length - 1, to: from, query: match[1], left: Math.max(8, Math.min(coords.left, window.innerWidth - 260)), top: Math.min(coords.bottom + 4, window.innerHeight - 240) });
        setActiveMention(0);
    };
    const selectReference = (reference: DramaPromptReference) => {
        const editor = editorRef.current,
            range = mentionRef.current;
        if (!editor || !range || latest.current.props.readOnly || latest.current.composing) return;
        const current = editor.state.doc.textBetween(range.from, range.to);
        if (!/^[@＠]/.test(current)) return;
        editor
            .chain()
            .focus()
            .insertContentAt({ from: range.from, to: range.to }, [dramaPromptReferenceNode(reference, reference.textOnly ? dramaPromptReferenceName(reference) : undefined), { type: "text", text: " " }])
            .run();
        setMention(null);
    };
    const candidates = mention ? props.references.filter((reference) => reference.active && `${reference.displayLabel || reference.label} ${reference.title}`.toLocaleLowerCase().includes(mention.query.toLocaleLowerCase())) : [];
    const candidatesRef = useRef(candidates);
    candidatesRef.current = candidates;
    const activeRef = useRef(activeMention);
    activeRef.current = activeMention;
    const editor = useEditor({
        extensions,
        content: parseDramaPrompt(props.value, props.references),
        editable: !readOnly,
        immediatelyRender: false,
        editorProps: {
            attributes: { role: "textbox", "aria-multiline": "true", "aria-label": props["aria-label"] || "视频提示词", class: "drama-prompt-document" },
            clipboardTextSerializer: (slice) => clipboardText(slice.content, latest.current.props.references),
            handlePaste: (view, event) => {
                if (latest.current.props.readOnly) return true;
                const text = event.clipboardData?.getData("text/plain");
                if (!text) return true;
                event.preventDefault();
                const parsed = view.state.schema.nodeFromJSON(parseDramaPrompt(text, latest.current.props.references));
                editorRef.current?.commands.insertContent(parsed.toJSON().content || []);
                return true;
            },
            handleKeyDown: (_view, event) => {
                if (event.isComposing || latest.current.composing || event.keyCode === 229) return false;
                if (mentionRef.current && candidatesRef.current.length) {
                    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
                        event.preventDefault();
                        setActiveMention((current) => (current + (event.key === "ArrowDown" ? 1 : -1) + candidatesRef.current.length) % candidatesRef.current.length);
                        return true;
                    }
                    if (event.key === "Enter") {
                        event.preventDefault();
                        selectReference(candidatesRef.current[activeRef.current % candidatesRef.current.length]!);
                        return true;
                    }
                }
                if (event.key === "Escape") {
                    setMention(null);
                    return true;
                }
                if (event.key === "Enter" && (event.metaKey || event.ctrlKey) && !latest.current.props.readOnly) {
                    event.preventDefault();
                    latest.current.props.onSubmit?.();
                    return true;
                }
                return false;
            },
            handleDOMEvents: {
                compositionstart: () => {
                    latest.current.composing = true;
                    setMention(null);
                    return false;
                },
                compositionend: () => {
                    queueMicrotask(() => {
                        latest.current.composing = false;
                        const current = editorRef.current;
                        if (current && !current.isDestroyed) {
                            syncAtoms(current, latest.current.props.references, true);
                            publish(current);
                            updateMention(current);
                        }
                    });
                    return false;
                },
            },
        },
        onUpdate: ({ editor }) => {
            setHover(null);
            publish(editor);
            updateMention(editor);
        },
        onSelectionUpdate: ({ editor }) => updateMention(editor),
    });
    editorRef.current = editor;
    useEffect(() => {
        editor?.setEditable(!readOnly, false);
        if (readOnly) setMention(null);
    }, [editor, readOnly]);
    useEffect(() => {
        if (!editor || latest.current.composing) return;
        const current = dramaPromptNodeText(editor.getJSON());
        latest.current.lastValue = props.value;
        if (current !== props.value) editor.commands.setContent(parseDramaPrompt(props.value, props.references), { emitUpdate: false });
    }, [editor, props.value]);
    const referenceKey = JSON.stringify(props.references.map(({ id, label, mentionToken, displayLabel, previewUrl, storageKey, previewStorageKey }) => ({ id, label, mentionToken, displayLabel, previewUrl, storageKey, previewStorageKey })));
    useEffect(() => {
        if (editor && !latest.current.composing) syncAtoms(editor, latest.current.props.references, editor.isEditable);
    }, [editor, referenceKey]);
    const context = useMemo(() => ({ references: props.references, readOnly, maximum: props.maxDurationSeconds ?? Number.POSITIVE_INFINITY, hover: setHover }), [props.references, readOnly, props.maxDurationSeconds]);
    const hoverReference = hover ? props.references.find((reference) => reference.id === hover.id && canvasResourceMentionToken(reference) === hover.token) : undefined;
    const blur = (event: FocusEvent<HTMLDivElement>) => {
        if (event.relatedTarget instanceof globalThis.Node && wrapper.current?.contains(event.relatedTarget)) return;
        setMention(null);
        if (editor && !readOnly && !latest.current.composing) {
            publish(editor);
            props.onBlur?.();
        }
    };
    return (
        <PromptContext value={context}>
            <div ref={wrapper} className={`drama-prompt-editor ${readOnly ? "is-readonly" : "is-editing"} ${props.className || ""}`} onBlur={blur} onScrollCapture={() => setHover(null)}>
                <EditorContent editor={editor} />
                {mention && candidates.length > 0 && !readOnly ? (
                    <div className="drama-prompt-mentions" role="listbox" aria-label="插入参考素材" style={{ left: mention.left, top: mention.top }}>
                        {candidates.map((reference, index) => (
                            <button
                                key={`${reference.id}:${canvasResourceMentionToken(reference)}`}
                                role="option"
                                type="button"
                                aria-selected={index === activeMention}
                                onMouseDown={(event) => event.preventDefault()}
                                onClick={() => selectReference(reference)}
                            >
                                {reference.previewUrl ? <img src={reference.previewUrl} alt="" /> : <ImageIcon aria-hidden />}
                                <span>
                                    {dramaPromptReferenceName(reference)}
                                    <small>{reference.textOnly ? "仅文字" : reference.label}</small>
                                </span>
                            </button>
                        ))}
                    </div>
                ) : null}
                {hover && hoverReference?.previewUrl
                    ? createPortal(
                          <div className="drama-prompt-hover" aria-hidden style={{ left: hover.left, top: hover.top }}>
                              <img src={hoverReference.previewUrl} alt="" />
                          </div>,
                          document.body,
                      )
                    : null}
            </div>
        </PromptContext>
    );
}
