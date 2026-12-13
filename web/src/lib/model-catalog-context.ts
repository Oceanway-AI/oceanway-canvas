import { appBasePath } from "./app-path";

// Only the persistent canvas ID is sent. Its owner product is resolved by the
// server, including when a professional project is edited through Studio.
export function modelCatalogCanvasID() {
    if (typeof window === "undefined") return "";
    const path = window.location.pathname.slice(appBasePath.length);
    const match = /^\/canvas\/([a-zA-Z0-9_-]+)\/?$/.exec(path);
    return match?.[1] || "";
}

export function modelCatalogParams() {
    const id = modelCatalogCanvasID();
    return id ? { canvas_id: id } : {};
}
