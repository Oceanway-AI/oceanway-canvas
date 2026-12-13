import type { SuiteSnapshot } from "@/services/api/suite";

export function suiteSourceReturnURL(source: SuiteSnapshot, params: URLSearchParams) {
    const original = new URL(source.sourceUrl);
    const marker = `/projects/${encodeURIComponent(source.ref.projectId)}`;
    const at = original.pathname.lastIndexOf(marker);
    if (source.ref.ownerProduct !== "drama" || at < 0) return source.sourceUrl;
    const base = original.origin + original.pathname.slice(0, at);
    const [kind, episodeId, index, segmentId] = (params.get("dramaFocus") || "").split(":");
    if (kind === "cast" && /^[a-zA-Z0-9_-]+$/.test(episodeId || "")) {
        const url = new URL(`${base}/projects/${encodeURIComponent(source.ref.projectId)}`);
        url.searchParams.set("view", "cast");
        url.searchParams.set("cast", episodeId);
        return url.href;
    }
    if (!["episode", "segment", "final", "cut"].includes(kind) || !/^[a-zA-Z0-9_-]+$/.test(episodeId || "")) return source.sourceUrl;
    const url = new URL(`${base}/projects/${encodeURIComponent(source.ref.projectId)}/e/${encodeURIComponent(episodeId)}`);
    url.searchParams.set("tab", kind === "final" ? "final" : "board");
    if (kind === "segment" && /^\d+$/.test(index || "")) url.searchParams.set("segment", index);
    if (kind === "segment" && /^[a-zA-Z0-9_-]+$/.test(segmentId || "")) url.searchParams.set("segmentId", segmentId);
    return url.href;
}

export const isSuiteCanvasFocus = (focus: string) => /^(cast|episode|segment|final|cut):[a-zA-Z0-9_-]+(?::\d+(?::[a-zA-Z0-9_-]+)?)?$/.test(focus);
