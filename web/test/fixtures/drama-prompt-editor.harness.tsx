import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { Editor } from "@tiptap/core";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";

const dom = new Window({ url: "https://studio.example.test/projects/fixture" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    Element: dom.Element,
    Node: dom.Node,
    Text: dom.Text,
    Document: dom.Document,
    DocumentFragment: dom.DocumentFragment,
    MutationObserver: dom.MutationObserver,
    DOMParser: dom.DOMParser,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    CompositionEvent: dom.CompositionEvent,
    getSelection: dom.getSelection.bind(dom),
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    innerHeight: 800,
    innerWidth: 1200,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { Slice } = await import("@tiptap/pm/model");
const { DramaPromptEditor } = await import("@/pages/projects/studio/drama-prompt-editor");
const { dramaPromptNodeText } = await import("@/lib/drama/prompt-document");

const references: CanvasResourceReference[] = [1, 10].map((number) => ({
    id: `role-${number}`,
    nodeId: "",
    kind: "image",
    label: `参考图${number}`,
    mentionToken: `参考图${number}`,
    displayLabel: `参考图${number} · 同名角色`,
    title: "同名角色",
    active: true,
    previewUrl: `data:image/png;base64,${number}`,
    storageKey: `resource:source-${number}`,
    assetKind: "character",
}));
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, changes: string[], submits: number;
let update: (value: { value?: string; references?: CanvasResourceReference[]; readOnly?: boolean }) => void;
function Harness({ initial, readonly = false, maximum }: { initial: string; readonly?: boolean; maximum?: number }) {
    const [state, setState] = useState({ value: initial, references, readOnly: readonly });
    update = (patch) => setState((current) => ({ ...current, ...patch }));
    return (
        <DramaPromptEditor
            {...state}
            aria-label="合成提示词"
            maxDurationSeconds={maximum}
            onSubmit={() => {
                submits++;
            }}
            onChange={(value) => {
                changes.push(value);
                setState((current) => ({ ...current, value }));
            }}
        />
    );
}
const editor = () => (host.querySelector(".tiptap") as HTMLElement & { editor: Editor }).editor;
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 25));
    });
async function render(value = "", readonly = false, maximum: number | null = 12) {
    await act(async () => root.render(<Harness initial={value} readonly={readonly} maximum={maximum ?? undefined} />));
    await flush();
}
beforeEach(() => {
    changes = [];
    submits = 0;
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    expect(submits).toBe(0);
});
afterAll(() => dom.happyDOM.abort());

test("readonly and edit modes show the same resource and duration atoms without initial writes", async () => {
    const value = "c04,2.0s,参考图1与参考图10\n普通正文";
    await render(value, true);
    expect(host.querySelectorAll('[data-type="role"]')).toHaveLength(2);
    expect(host.querySelector('[data-type="duration-ms"]')?.getAttribute("data-token-value")).toBe("2000");
    expect(host.querySelector("input")).toBeNull();
    expect(editor().isEditable).toBe(false);
    expect(changes).toEqual([]);
    await act(async () => update({ readOnly: false }));
    expect(host.querySelector<HTMLInputElement>('input[inputmode="decimal"]')?.value).toBe("2.0");
    expect(dramaPromptNodeText(editor().getJSON())).toBe(value);
    expect(changes).toEqual([]);
});

test("duration editing clamps only prompt text and invalid values preserve last valid", async () => {
    await render("c04,2.0s,普通正文");
    const fill = async (value: string) => {
        const input = host.querySelector<HTMLInputElement>('input[inputmode="decimal"]')!;
        await act(async () => {
            Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, value);
            input.dispatchEvent(new Event("input", { bubbles: true }));
        });
        await act(async () => input.dispatchEvent(new dom.FocusEvent("focusout", { bubbles: true })));
    };
    await fill("22");
    expect(changes.at(-1)).toBe("c04,12.0s,普通正文");
    const count = changes.length;
    await fill("not a duration");
    expect(changes).toHaveLength(count);
    expect(host.querySelector<HTMLInputElement>("input")?.value).toBe("12.0");
});

test("readonly paste and duration views do not publish changes", async () => {
    await render("c04,2s 参考图1", true);
    const event = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(event, "clipboardData", { value: { getData: () => "replacement" } });
    await act(async () => editor().view.dom.dispatchEvent(event));
    expect(dramaPromptNodeText(editor().getJSON())).toBe("c04,2s 参考图1");
    expect(changes).toEqual([]);
});

test("clipboard is readable but stored prompt still contains OAC reference numbers", async () => {
    await render("c04,2.0s 参考图10\n参考图1");
    const current = editor();
    const serialize = current.view.someProp("clipboardTextSerializer")!;
    expect(serialize(new Slice(current.state.doc.content, 0, 0), current.view)).toBe("c04,2.0s 同名角色\n同名角色");
    expect(dramaPromptNodeText(current.getJSON())).toBe("c04,2.0s 参考图10\n参考图1");
});

test("plain paste preserves newlines and treats external HTML as literal text", async () => {
    await render("");
    const event = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(event, "clipboardData", { value: { getData: (type: string) => (type === "text/plain" ? "c04,2s 参考图1\n<b>原文</b>" : "<img src=secret>") } });
    await act(async () => editor().view.dom.dispatchEvent(event));
    expect(changes.at(-1)).toBe("c04,2s 参考图1\n<b>原文</b>");
    expect(host.querySelector("b")).toBeNull();
});

test("same-name references insert by their canonical token through the at menu", async () => {
    await render("");
    await act(async () => editor().commands.insertContent("@"));
    await flush();
    const options = [...host.querySelectorAll<HTMLButtonElement>('[role="option"]')];
    expect(options).toHaveLength(2);
    await act(async () => options.find((option) => option.textContent?.includes("参考图10"))!.click());
    expect(changes.at(-1)).toBe("参考图10 ");
    expect(host.querySelector('[data-rich-token="true"]')?.getAttribute("data-token-value")).toBe("role-10");
});

test("composition does not publish intermediate Chinese input or submit Enter", async () => {
    await render("");
    const current = editor();
    await act(async () => current.view.dom.dispatchEvent(new dom.CompositionEvent("compositionstart", { bubbles: true })));
    await act(async () => current.view.dispatch(current.state.tr.insertText("中")));
    expect(changes).toEqual([]);
    await act(async () => current.view.dom.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, isComposing: true, bubbles: true })));
    await act(async () => current.view.dispatch(current.state.tr.insertText("文")));
    expect(changes).toEqual([]);
    await act(async () => current.view.dom.dispatchEvent(new dom.CompositionEvent("compositionend", { bubbles: true })));
    await flush();
    expect(changes).toEqual(["中文"]);
    expect(submits).toBe(0);
});

test("reference metadata refresh changes visible identity media without changing source text", async () => {
    await render("参考图1", true);
    await act(async () => update({ references: [{ ...references[0]!, previewUrl: "data:image/png;base64,new", storageKey: "resource:new", displayLabel: "参考图1 · 新名称" }, references[1]!] }));
    expect(host.querySelector('[data-type="role"] img')?.getAttribute("src")).toBe("data:image/png;base64,new");
    expect(host.querySelector('[data-type="role"]')?.textContent).toBe("新名称");
    expect(changes).toEqual([]);
    expect(dramaPromptNodeText(editor().getJSON())).toBe("参考图1");
    await act(async () => update({ references: [] }));
    expect(host.querySelector('[data-type="role"]')).toBeNull();
    expect(host.textContent).toContain("参考图1");
    expect(changes).toEqual([]);
});

test("atomic deletion and undo restore complete reference tokens", async () => {
    await render("甲参考图10乙");
    const current = editor();
    let position = -1;
    current.state.doc.descendants((node, pos) => {
        if (node.type.name === "dramaPromptResource") position = pos;
    });
    expect(position).toBeGreaterThan(0);
    await act(async () => current.commands.deleteRange({ from: position, to: position + 1 }));
    expect(changes.at(-1)).toBe("甲乙");
    await act(async () => current.commands.undo());
    expect(dramaPromptNodeText(current.getJSON())).toBe("甲参考图10乙");
});

test("duration editing without an explicit capability never invents a fifteen-second limit", async () => {
    await render("c04,30s", false, null);
    await act(async () => update({ references: [] }));
    expect(changes).toEqual([]);
    const input = host.querySelector<HTMLInputElement>("input")!;
    expect(input.value).toBe("30.0");
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, "40");
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => input.dispatchEvent(new dom.FocusEvent("focusout", { bubbles: true })));
    expect(changes.at(-1)).toBe("c04,40.0s");
});

test("typing a double-digit reference never locks the first digit prematurely", async () => {
    await render("");
    await act(async () => editor().commands.insertContent("参考图1"));
    expect(host.querySelector('[data-type="role"]')).toBeNull();
    await act(async () => editor().commands.insertContent("0"));
    await act(async () => editor().commands.insertContent(" "));
    expect(changes.at(-1)).toBe("参考图10 ");
    expect(host.querySelector('[data-type="role"]')?.getAttribute("data-token-value")).toBe("role-10");
});

test("hover preview uses current supplied image and leaves editor selection and prompt intact", async () => {
    await render("参考图1", true);
    const token = host.querySelector<HTMLElement>('[data-type="role"]')!;
    const selection = editor().state.selection.toJSON();
    await act(async () => token.dispatchEvent(new MouseEvent("mouseover", { bubbles: true })));
    expect(document.querySelector(".drama-prompt-hover img")?.getAttribute("src")).toBe(references[0]!.previewUrl!);
    expect(editor().state.selection.toJSON()).toEqual(selection);
    expect(changes).toEqual([]);
    await act(async () => token.dispatchEvent(new MouseEvent("mouseout", { bubbles: true })));
    expect(document.querySelector(".drama-prompt-hover")).toBeNull();
});

test("focus and blur without editing never normalizes or clamps an existing duration", async () => {
    await render("c04,30.25 s", false, 12);
    const input = host.querySelector<HTMLInputElement>("input")!;
    await act(async () => input.dispatchEvent(new dom.FocusEvent("focusout", { bubbles: true })));
    expect(changes).toEqual([]);
    expect(dramaPromptNodeText(editor().getJSON())).toBe("c04,30.25 s");
});

test("reference thumbnail refresh does not erase the existing text undo history", async () => {
    await render("参考图1 原稿");
    await act(async () => editor().commands.setTextSelection(editor().state.doc.content.size - 1));
    await act(async () => editor().commands.insertContent("修改"));
    expect(changes.at(-1)).toBe("参考图1 原稿修改");
    await act(async () => update({ references: [{ ...references[0]!, previewUrl: "refreshed-preview", displayLabel: "参考图1 · 刷新角色名" }, references[1]!] }));
    await act(async () => editor().commands.undo());
    expect(dramaPromptNodeText(editor().getJSON())).toBe("参考图1 原稿");
});

test("removing one reference preserves undo for edits elsewhere in the paragraph", async () => {
    await render("参考图1 原稿");
    await act(async () => editor().commands.setTextSelection(editor().state.doc.content.size - 1));
    await act(async () => editor().commands.insertContent("修改"));
    await act(async () => update({ references: [] }));
    await act(async () => editor().commands.undo());
    expect(dramaPromptNodeText(editor().getJSON())).toBe("参考图1 原稿");
});

test("pasting absent plain text does not delete the current selection", async () => {
    await render("需要保留的正文");
    await act(async () => editor().commands.selectAll());
    const event = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(event, "clipboardData", { value: { getData: () => "" } });
    await act(async () => editor().view.dom.dispatchEvent(event));
    expect(dramaPromptNodeText(editor().getJSON())).toBe("需要保留的正文");
    expect(changes).toEqual([]);
});

test("removing references on both sides preserves undo of intervening edits", async () => {
    await render("参考图1原稿参考图10");
    await act(async () => editor().commands.setTextSelection(4));
    await act(async () => editor().commands.insertContent("修改"));
    expect(changes.at(-1)).toBe("参考图1原稿修改参考图10");
    await act(async () => update({ references: [] }));
    await act(async () => editor().commands.undo());
    expect(dramaPromptNodeText(editor().getJSON())).toBe("参考图1原稿参考图10");
});

test("ordinary Enter and blank lines remain plain newline text", async () => {
    await render("参考图1正文");
    await act(async () => editor().commands.setTextSelection(editor().state.doc.content.size - 1));
    await act(async () => editor().commands.splitBlock());
    await act(async () => editor().commands.splitBlock());
    await act(async () => editor().commands.insertContent("下一行"));
    expect(changes.at(-1)).toBe("参考图1正文\n\n下一行");
});

test("legacy name text becomes hoverable atoms without writing canonical numbers", async () => {
    const raw = "Leon Hale推着手动轮椅走向Clara。Clara说：“Clara等一等。”";
    await render(raw, true);
    const refs = [
        { ...references[0]!, displayLabel: "参考图1 · Leon Hale" },
        { ...references[1]!, displayLabel: "参考图10 · Clara" },
        { ...references[0]!, id: "prop-wheelchair", label: "参考图2", mentionToken: "参考图2", displayLabel: "参考图2 · 手动轮椅" },
    ];
    await act(async () => update({ references: refs }));
    expect([...host.querySelectorAll(".drama-prompt-token")].map((node) => node.textContent)).toEqual(["Leon Hale", "手动轮椅", "Clara", "Clara"]);
    expect(changes).toEqual([]);
    expect(dramaPromptNodeText(editor().getJSON())).toBe(raw);
    const token = host.querySelector<HTMLElement>(".drama-prompt-token")!;
    await act(async () => token.dispatchEvent(new MouseEvent("mouseover", { bubbles: true })));
    expect(document.querySelector(".drama-prompt-hover img")?.getAttribute("src")).toBe(refs[0]!.previewUrl!);
});

test("deleting a decorated existing name is atomic and undo restores its original spelling", async () => {
    await render("Clara转身");
    await act(async () => update({ references: [{ ...references[0]!, displayLabel: "参考图1 · Clara" }] }));
    expect(host.querySelector(".drama-prompt-token")?.textContent).toBe("Clara");
    let pos = -1;
    editor().state.doc.descendants((node, position) => {
        if (node.type.name === "dramaPromptResource") pos = position;
    });
    await act(async () => editor().commands.deleteRange({ from: pos, to: pos + 1 }));
    expect(changes.at(-1)).toBe("转身");
    await act(async () => editor().commands.undo());
    expect(dramaPromptNodeText(editor().getJSON())).toBe("Clara转身");
    expect(changes.at(-1)).toBe("Clara转身");
});

test("removing a named reference keeps original text and the undo history of later edits", async () => {
    await render("Clara走过院落");
    await act(async () => update({ references: [{ ...references[0]!, displayLabel: "参考图1 · Clara" }] }));
    expect(host.querySelector(".drama-prompt-token")?.textContent).toBe("Clara");
    await act(async () => editor().commands.setTextSelection(editor().state.doc.content.size - 1));
    await act(async () => editor().commands.insertContent("，停下。"));
    await act(async () => update({ references: [] }));
    expect(host.querySelector(".drama-prompt-token")).toBeNull();
    expect(dramaPromptNodeText(editor().getJSON())).toBe("Clara走过院落，停下。");
    await act(async () => editor().commands.undo());
    expect(dramaPromptNodeText(editor().getJSON())).toBe("Clara走过院落");
});

test("attachment name mode protects dialogue and inserts the supplied name from the at menu", async () => {
    const raw = "Clara：“Clara停下。”Clarabelle经过。";
    await render(raw, true);
    const refs = [{ ...references[0]!, label: "Clara", displayLabel: "Clara", mentionToken: "Clara", title: "Clara" }];
    await act(async () => update({ references: refs }));
    expect([...host.querySelectorAll(".drama-prompt-token")].map((node) => node.textContent)).toEqual(["Clara"]);
    expect(dramaPromptNodeText(editor().getJSON())).toBe(raw);
    expect(changes).toEqual([]);
    await act(async () => update({ readOnly: false }));
    await act(async () => editor().commands.setTextSelection(editor().state.doc.content.size - 1));
    await act(async () => editor().commands.insertContent("@"));
    await flush();
    const option = host.querySelector<HTMLButtonElement>('[role="option"]')!;
    expect(option.textContent).toContain("Clara");
    await act(async () => option.click());
    expect(changes.at(-1)).toBe(`${raw}Clara `);
    expect(host.querySelectorAll(".drama-prompt-token")).toHaveLength(2);
});
