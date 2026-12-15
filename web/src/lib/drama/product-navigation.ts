import type { AppProduct } from "@/lib/app-product";

export type DramaProductModule = {
    id: string;
    title: string;
    summary: string;
    group: "创作" | "资料" | "管理";
    path: string;
    entry?: { path: string; label: string };
};

// Product-level modules. Film project routes continue to belong to /projects.
export const dramaProductModules: readonly DramaProductModule[] = [
    { id: "film", title: "影视制作", summary: "作品与分集", group: "创作", path: "/drama/film", entry: { path: "/projects", label: "进入影视工作台" } },
    { id: "scripts", title: "剧本", summary: "创作与版本", group: "创作", path: "/drama/scripts" },
    { id: "restyle", title: "转绘", summary: "风格与衍生作品", group: "创作", path: "/drama/restyle" },
    { id: "assets", title: "资产库", summary: "角色、场景与道具", group: "资料", path: "/drama/assets", entry: { path: "/assets", label: "打开现有素材库" } },
    { id: "space", title: "空间", summary: "项目与归属", group: "管理", path: "/drama/space" },
    { id: "team", title: "团队", summary: "成员与协作", group: "管理", path: "/drama/team" },
    { id: "account", title: "账户", summary: "资料与偏好", group: "管理", path: "/drama/account", entry: { path: "/settings?section=profile", label: "打开账户设置" } },
];

export function isDramaProductPath(pathname: string) {
    return pathname === "/drama" || pathname.startsWith("/drama/");
}

export function isDramaProjectLibraryPath(pathname: string, product: AppProduct) {
    return product === "drama" && ["/projects", "/drama/film", "/drama/space"].includes(pathname.replace(/\/+$/, ""));
}

// Preserve OAC deep links and the homepage's existing destinations. Product
// identity selects the host; a similar-looking prefix never changes its scope.
export function isDramaWorkspacePath(pathname: string, product: AppProduct) {
    const path = pathname.replace(/\/+$/, "");
    if (isDramaProjectLibraryPath(path, product)) return true;
    if (["/drama/assets", "/drama/account"].includes(path)) return product === "drama";
    return product === "drama" && /^(?:\/projects(?:\/|$)|\/canvas(?:\/|$)|\/(?:assets|settings|tasks)$)/.test(path);
}

export function dramaProductModule(pathname: string) {
    const path = pathname.replace(/\/+$/, "");
    const original = /^\/projects(?:\/|$)/.test(path) ? "film" : path === "/assets" ? "assets" : path === "/settings" ? "account" : undefined;
    return dramaProductModules.find((module) => module.path === path || module.id === original);
}

export function dramaProductTitle(pathname: string) {
    const path = pathname.replace(/\/+$/, "");
    if (path === "/drama") return "Drama";
    if (/^\/canvas(?:\/|$)/.test(path)) return "画布 · Drama";
    if (path === "/tasks") return "任务 · Drama";
    const module = dramaProductModule(path);
    return module ? `${module.title} · Drama` : "页面未找到 · Drama";
}
