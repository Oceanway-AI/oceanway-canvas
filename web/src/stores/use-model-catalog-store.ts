import { create } from "zustand";
import type { DramaModelCatalog } from "@/services/api/drama";
import type { PickerPreviewRow } from "@oceanway/model-picker/preview-cache";

export type ModelCatalogStatus = "idle" | "loading" | "ready" | "error";
export type ModelCatalogDomain = "text" | "media";
export type ModelCatalogRead = { status: ModelCatalogStatus; refreshing: boolean; verified: boolean; error: string | null };
export const emptyCatalogRead = (): ModelCatalogRead => ({ status: "idle", refreshing: false, verified: false, error: null });

// A server-confirmed catalog is session memory, never a persisted authority.
export const useModelCatalogStore = create<{
    status: ModelCatalogStatus;
    error: string | null;
    preview: PickerPreviewRow[];
    hasMore: boolean;
    loadingMore: boolean;
    complete: boolean;
    drama?: DramaModelCatalog;
    text: ModelCatalogRead;
    media: ModelCatalogRead;
}>(() => ({ status: "idle", error: null, preview: [], hasMore: false, loadingMore: false, complete: false, text: emptyCatalogRead(), media: emptyCatalogRead() }));

export function catalogDomain(kind: string): ModelCatalogDomain {
    return kind === "image" || kind === "video" || kind === "canvas_image" || kind === "canvas_video" ? "media" : "text";
}

export function catalogRead(state: ReturnType<typeof useModelCatalogStore.getState>, kind: string): ModelCatalogRead {
    if (state.complete) return state[catalogDomain(kind)];
    return { status: state.status, refreshing: state.loadingMore, verified: state.status === "ready" && !state.error, error: state.error };
}

export function catalogSubmissionBlocked(kind: string): boolean {
    const state = useModelCatalogStore.getState();
    return state.complete && (!state[catalogDomain(kind)].verified || (typeof navigator !== "undefined" && navigator.onLine === false));
}

export function assertCatalogSubmission(kind: string) {
    if (catalogSubmissionBlocked(kind)) throw new Error("模型目录暂时无法确认，请重新读取后提交");
}

export function markCatalogDisconnected() {
    const state = useModelCatalogStore.getState();
    if (!state.complete) return;
    const error = "模型目录暂时无法确认，请重新读取后提交";
    useModelCatalogStore.setState({ text: { ...state.text, verified: false, error }, media: { ...state.media, verified: false, error } });
}
