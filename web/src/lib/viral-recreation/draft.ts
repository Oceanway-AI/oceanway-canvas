import { canonicalize } from "json-canonicalize";
import type { RecreationDraft, RecreationInput, RecreationMode, RecreationTemplate } from "@/services/api/viral-recreations";

// Go responses and local edits can order the same fields differently.
export function serializeRecreationDraft(draft: RecreationDraft): string {
    return canonicalize({ ...draft, draftRevision: 0 });
}

export function newRecreationDraft(model = ""): RecreationDraft {
    return {
        input: {
            schemaVersion: 1,
            commandId: crypto.randomUUID(),
            source: "page",
            referenceVideo: { resourceId: "", assetId: "", versionId: "", trimStartMs: 0, trimEndMs: 0 },
            referenceImages: [],
            mode: "motion_transfer",
            promptEnabled: false,
            prompt: "",
            model,
            variantId: "",
            parameters: {},
        },
        modes: {},
        activeTab: "templates",
        draftRevision: 0,
    };
}

// Retrying a frozen submission keeps its command. Editing its input is a new
// intent, while switching a tab or persisting a revision is not.
export function reviseRecreationDraft(previous: RecreationDraft, next: RecreationDraft): RecreationDraft {
    const changed = canonicalize({ ...previous.input, commandId: "" }) !== canonicalize({ ...next.input, commandId: "" });
    if (!next.input.commandId || changed) {
        return { ...next, input: { ...next.input, commandId: crypto.randomUUID() } };
    }
    return next;
}
export function changeRecreationMode(draft: RecreationDraft, mode: RecreationMode): RecreationDraft {
    if (draft.input.mode === mode) return draft;
    const { prompt, promptEnabled, style } = draft.input;
    const modes = { ...draft.modes, [draft.input.mode]: { prompt, promptEnabled, style } };
    const next = modes[mode] ?? { prompt: "", promptEnabled: false };
    return { ...draft, modes, input: { ...draft.input, mode, ...next, style: mode === "motion_transfer" ? next.style : undefined } };
}
export function applyRecreationTemplate(draft: RecreationDraft, template: RecreationTemplate, parameters: Record<string, unknown>): RecreationDraft {
    const input: RecreationInput = {
        ...draft.input,
        template: { id: template.id, version: template.version },
        referenceVideo: { resourceId: template.video.resourceId, assetId: template.video.assetId, versionId: template.video.versionId, trimStartMs: 0, trimEndMs: template.video.durationMs ?? 0 },
        referenceImages: template.images.map((image, order) => ({ resourceId: image.resourceId, assetId: image.assetId, versionId: image.versionId, refId: `image-${order + 1}`, order, role: "reference_image" })),
        mode: template.mode,
        promptEnabled: Boolean(template.prompt.trim()),
        prompt: template.prompt,
        style: template.mode === "motion_transfer" ? template.style : undefined,
        parameters,
    };
    return { ...draft, input, modes: { ...draft.modes, [input.mode]: { prompt: input.prompt, promptEnabled: input.promptEnabled, style: input.style } } };
}
export function reorderRecreationImages(input: RecreationInput, from: number, to: number): RecreationInput {
    if (from < 0 || to < 0 || from >= input.referenceImages.length || to >= input.referenceImages.length) return input;
    const refs = [...input.referenceImages];
    refs.splice(to, 0, refs.splice(from, 1)[0]);
    return { ...input, referenceImages: refs.map((ref, order) => ({ ...ref, order })) };
}
export function missingRecreationMentions(input: RecreationInput) {
    if (!input.promptEnabled) return [];
    const refs = new Set(["video", ...input.referenceImages.map((r) => r.refId)]);
    return [...new Set([...input.prompt.matchAll(/@\{([^{}\s]+)\}/g)].map((m) => m[1]).filter((ref) => !refs.has(ref)))];
}
