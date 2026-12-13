export type DramaWorkspaceView = "production" | "script" | "cast" | "studio" | "settings";
export type DramaWorkspacePanel = "inbox" | "jobs";
export type DramaWorkspaceLayout = "console" | "table";

export function isFocusedDramaPath(pathname: string) {
    return /^\/projects\/[^/]+(?:\/|$)/.test(pathname);
}

export function dramaWorkspaceRoute(params: URLSearchParams) {
    const view = params.get("view");
    const panel = params.get("panel");
    const validPanel = panel === "inbox" || panel === "jobs" ? panel : undefined;
    const legacyPanel = view === "inbox" ? view : undefined;
    const layout: DramaWorkspaceLayout = params.get("tab") === "script" || params.get("layout") === "table" ? "table" : "console";
    return {
        view: (panel === "settings" ? "settings" : view === "script" || view === "cast" || view === "studio" || view === "settings" ? view : "production") as DramaWorkspaceView,
        panel: validPanel ?? legacyPanel,
        layout,
        tab: params.get("tab") === "final" ? ("final" as const) : ("board" as const),
        segmentId: params.get("segmentId") || "",
        segmentIndex: /^\d+$/.test(params.get("segment") ?? "") ? Number(params.get("segment")) : undefined,
    };
}

export function normalizeDramaWorkspaceParams(params: URLSearchParams) {
    const next = new URLSearchParams(params);
    const route = dramaWorkspaceRoute(params);
    if (params.get("tab") === "script") {
        next.set("tab", "board");
        next.set("layout", "table");
    }
    if (params.get("panel") === "settings") {
        next.delete("panel");
        next.set("view", "settings");
    }
    if (params.get("view") === "inbox") {
        next.delete("view");
        next.set("panel", route.panel!);
    }
    return next;
}

/** Index-only legacy links locate the current segment; a missing stable ID never falls back to a reused index. */
export function resolveDramaWorkspaceSegment<T extends { id: string; index: number }>(segments: readonly T[], route: { segmentId: string; segmentIndex?: number }, selectFirst: boolean) {
    if (route.segmentId) {
        const segment = segments.find((item) => item.id === route.segmentId);
        return { segment, missing: !segment };
    }
    if (route.segmentIndex !== undefined) {
        const segment = segments.find((item) => item.index === route.segmentIndex);
        return { segment, missing: !segment };
    }
    return { segment: selectFirst ? segments[0] : undefined, missing: false };
}
