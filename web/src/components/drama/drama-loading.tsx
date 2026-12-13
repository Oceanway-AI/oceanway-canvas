import { appRoute } from "@/lib/app-path";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import "./drama-loading.css";

type ContentKind = "projects" | "assets" | "asset-detail" | "document" | "chapters" | "storyboard" | "settings" | "timeline" | "overview" | "canvas-library" | "tasks";
const labels: Record<ContentKind, string> = {
    tasks: "读取任务记录",
    projects: "读取影视项目",
    assets: "读取资产",
    "asset-detail": "读取资产详情",
    document: "读取正文",
    chapters: "读取目录",
    storyboard: "读取分镜",
    settings: "读取制作配置",
    timeline: "读取剪辑工作区",
    overview: "读取作品总览",
    "canvas-library": "读取作品画布目录",
};
function Lines({ count = 4 }: { count?: number }) {
    return (
        <div className="drama-skeleton-lines">
            {Array.from({ length: count }, (_, i) => (
                <i key={i} />
            ))}
        </div>
    );
}
function Fields() {
    return (
        <div className="drama-skeleton-fields">
            {Array.from({ length: 4 }, (_, i) => (
                <div key={i}>
                    <Lines count={1} />
                    <i className="drama-skeleton-input" />
                </div>
            ))}
        </div>
    );
}

// Replace only the region awaiting data. Placeholders never imply zero tasks,
// an empty project or an available production action.
export function DramaContentSkeleton({ kind }: { kind: ContentKind }) {
    return (
        <section className={`drama-content-skeleton is-${kind}`} data-drama-loading={kind} role="status" aria-label={labels[kind]} aria-busy="true">
            <div aria-hidden="true" className="drama-skeleton-content">
                {kind === "projects" || kind === "assets" ? (
                    <div className="drama-skeleton-grid">
                        {Array.from({ length: 6 }, (_, i) => (
                            <div className="drama-skeleton-card" key={i}>
                                <i className="drama-skeleton-cover" />
                                <Lines count={2} />
                            </div>
                        ))}
                    </div>
                ) : kind === "document" ? (
                    <div className="drama-skeleton-document">
                        <Lines count={1} />
                        {Array.from({ length: 4 }, (_, i) => (
                            <Lines key={i} count={5} />
                        ))}
                    </div>
                ) : kind === "chapters" || kind === "canvas-library" ? (
                    <div className="drama-skeleton-directory">
                        {Array.from({ length: 4 }, (_, i) => (
                            <div key={i}>
                                <i className="drama-skeleton-square" />
                                <Lines count={2} />
                            </div>
                        ))}
                    </div>
                ) : kind === "asset-detail" ? (
                    <>
                        <div className="drama-skeleton-tabs">
                            <Lines />
                        </div>
                        <div className="drama-skeleton-asset-editor">
                            <div>
                                <i className="drama-skeleton-cover" />
                                <div className="drama-skeleton-thumbnails">
                                    <i />
                                    <i />
                                </div>
                            </div>
                            <div>
                                <Lines count={10} />
                                <i className="drama-skeleton-input" />
                            </div>
                        </div>
                    </>
                ) : kind === "storyboard" ? (
                    <div className="drama-skeleton-shots">
                        {Array.from({ length: 4 }, (_, i) => (
                            <div key={i}>
                                <i className="drama-skeleton-cover" />
                                <Lines count={4} />
                                <Lines count={3} />
                            </div>
                        ))}
                    </div>
                ) : kind === "tasks" ? (
                    <div className="drama-skeleton-tasks">
                        {[0, 1, 2].map((i) => (
                            <div key={i}>
                                <Lines count={2} />
                                <Lines count={1} />
                                <Lines count={1} />
                            </div>
                        ))}
                    </div>
                ) : kind === "timeline" ? (
                    <div className="drama-skeleton-timeline">
                        <div>
                            <i className="drama-skeleton-cover" />
                            <Lines count={5} />
                        </div>
                        <i className="drama-skeleton-track" />
                        <i className="drama-skeleton-track" />
                        <i className="drama-skeleton-track" />
                    </div>
                ) : kind === "overview" ? (
                    <>
                        <div className="drama-skeleton-overview">
                            <Fields />
                            <Lines count={3} />
                        </div>
                        <div className="drama-skeleton-episodes">
                            {[0, 1].map((i) => (
                                <div key={i}>
                                    <i className="drama-skeleton-cover" />
                                    <Lines count={4} />
                                </div>
                            ))}
                        </div>
                    </>
                ) : (
                    <>
                        <Fields />
                        <Fields />
                    </>
                )}
            </div>
        </section>
    );
}

export function DramaCreateSkeleton() {
    return (
        <div className="drama-create-skeleton" data-drama-loading="create" aria-busy="true" aria-label="读取剧本与制作配置" role="status">
            <aside>
                <DramaContentSkeleton kind="document" />
            </aside>
            <main>
                <DramaContentSkeleton kind="settings" />
            </main>
            <aside>
                <DramaContentSkeleton kind="settings" />
            </aside>
        </div>
    );
}

export function dramaLoadingView(pathname: string, search: string) {
    const query = new URLSearchParams(search);
    if (pathname === "/projects/new") return "create";
    if (pathname.startsWith("/canvas/") || pathname.startsWith("/share/canvas/")) return "canvas";
    if (pathname === "/canvas") return "canvas-library";
    if (/^\/projects\/[^/]+/.test(pathname)) {
        if (query.get("view") === "settings") return "settings";
        if (query.get("view") === "cast") return query.has("cast") ? "asset-detail" : "assets";
        if (query.get("view") === "script") return "document";
        if (pathname.includes("/e/")) return query.get("tab") === "final" ? "timeline" : "storyboard";
        return "overview";
    }
    if (pathname === "/assets" || pathname === "/drama/assets") return "assets";
    if (pathname === "/settings" || pathname === "/drama/account") return "settings";
    if (pathname === "/projects" || pathname === "/drama/film" || pathname === "/drama/space") return "projects";
    return "home";
}

// Auth hydration also uses this before RouterProvider. No protected data or
// router/store dependency is allowed in this initial shell.
export function DramaRouteSkeleton({
    pathname = appRoute(typeof window === "undefined" ? "/" : window.location.pathname),
    search = typeof window === "undefined" ? "" : window.location.search,
    fullPage = false,
}: {
    pathname?: string;
    search?: string;
    fullPage?: boolean;
}) {
    const view = dramaLoadingView(pathname, search);
    const workspace = (/^\/projects\/[^/]+/.test(pathname) && view !== "create") || view === "canvas";
    const sidebar = view === "document" || view === "settings" || view === "storyboard";
    return (
        <div className={`drama-route-skeleton ${fullPage ? "is-full-page" : ""} ${workspace ? "is-workspace dark" : ""}`} data-drama-route-loading={view}>
            {fullPage || workspace ? (
                <div className="drama-skeleton-header" aria-hidden="true">
                    <Lines count={1} />
                    <Lines count={1} />
                    <Lines count={1} />
                </div>
            ) : null}
            {view === "canvas" ? (
                <CanvasRefreshShell />
            ) : view === "create" ? (
                <DramaCreateSkeleton />
            ) : (
                <div className={`drama-skeleton-page ${sidebar ? "has-sidebar" : ""}`}>
                    {sidebar ? (
                        <aside>
                            <DramaContentSkeleton kind="chapters" />
                        </aside>
                    ) : null}
                    <div className="drama-skeleton-page-main">
                        {view === "projects" || view === "home" ? (
                            <div className={`drama-skeleton-library-heading ${view === "home" ? "is-discovery" : ""}`} aria-hidden="true">
                                <Lines count={1} />
                                <i className="drama-skeleton-upload" />
                                <Lines count={1} />
                            </div>
                        ) : null}
                        <DramaContentSkeleton kind={view === "home" ? "projects" : view} />
                    </div>
                </div>
            )}
            {workspace ? (
                <div className="drama-skeleton-footer" aria-hidden="true">
                    <Lines count={1} />
                </div>
            ) : null}
        </div>
    );
}
