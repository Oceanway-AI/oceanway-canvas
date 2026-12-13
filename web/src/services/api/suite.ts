import { http } from "./request";

export type SuiteProduct = "studio" | "drama" | "commerce";
export type SuiteProjectRef = { ownerProduct: SuiteProduct; workspaceId: string; projectId: string };
export type SuiteSlotTarget = { project: SuiteProjectRef; slotId: "still" | "main-image"; episodeId?: string; shotId?: string; targetProductId?: string; targetSkuId?: string };
export type SuiteBaseline = { sourceRevision: number; slotRevision: number; factsDigest?: string };
export type SuiteMedia = { assetId: string; versionId: string; fileId: string; sha256: string };
export type SuiteAdoption = SuiteMedia & { id: string; resourceId: string; sourceRevision: number; slotRevision: number; candidateId: string; candidateVersion: number; createdAt: string };
export type SuiteSlot = { target: SuiteSlotTarget; baseline: SuiteBaseline; label: string; excerpt: string; skuIds?: string[]; current?: SuiteAdoption };
export type SuiteProject = { ref: SuiteProjectRef; title: string; revision: number; actions: string[] };
export type SuiteSnapshot = SuiteProject & { slots: SuiteSlot[]; truncated: boolean; sourceUrl: string };
export type SuiteCanvasView = { bound: boolean; snapshot?: SuiteSnapshot };
export const suiteKey = (ref: SuiteProjectRef) => JSON.stringify([ref.ownerProduct, ref.workspaceId, ref.projectId]);
export const getSuiteCanvas = (id: string, signal?: AbortSignal) => http.get<SuiteCanvasView>(`/suite/canvases/${encodeURIComponent(id)}`, { signal, timeout: 60_000 });
export const getSuiteSourceProject = (id: string, signal?: AbortSignal) => http.get<SuiteSnapshot>(`/suite/projects/${encodeURIComponent(id)}`, { signal, timeout: 60_000 });
export const enableSuiteProduct = (id: string, revision: number) => http.post(`/suite/projects/${encodeURIComponent(id)}/enable-product`, { revision });

export type SuiteCandidatePayload = { environment: string; id: string; version: number; actorId: string; canvasId: string; commandId: string; target: SuiteSlotTarget; baseline: SuiteBaseline; media: SuiteMedia };
export type SuiteCandidate = { payload: SuiteCandidatePayload; resourceId: string; createdAt: string };
export type SuiteCandidatePage = { items: SuiteCandidate[]; history: SuiteAdoption[]; truncated: boolean; historyTruncated?: boolean };
export type SuiteSaveInput = { canvasId: string; candidateId?: string; expectedVersion: number; target: SuiteSlotTarget; baseline: SuiteBaseline; media: SuiteMedia };
export type SuiteAdoptInput = { candidateId: string; candidateVersion: number };
export const saveSuiteCandidate = (input: SuiteSaveInput & { commandId: string }) => http.post<SuiteCandidate>("/suite/candidates", input, { timeout: 90_000 });
export const getSuiteCanvasCandidates = (id: string, signal?: AbortSignal) => http.get<SuiteCandidatePage>(`/suite/canvases/${encodeURIComponent(id)}/candidates`, { signal, timeout: 60_000 });
export const getSuiteSourceCandidates = (id: string, signal?: AbortSignal) => http.get<SuiteCandidatePage>(`/suite/projects/${encodeURIComponent(id)}/candidates`, { signal, timeout: 60_000 });
export const adoptSuiteCandidate = (id: string, input: SuiteAdoptInput & { commandId: string }) => http.post<SuiteAdoption>(`/suite/projects/${encodeURIComponent(id)}/adoptions`, input, { timeout: 90_000 });
