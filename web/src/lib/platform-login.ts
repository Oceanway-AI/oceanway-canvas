import { appRoute } from "./app-path";
import { studioInstanceStorageKey } from "./studio-identity";

const nextKey = studioInstanceStorageKey("oceanway:studio:login-next");

export function platformLoginNext(value?: string | null) {
    if (!value?.startsWith("/") || value.startsWith("//") || /[\\\u0000-\u0020]/.test(value)) return "/";
    const url = new URL(value, "https://studio.invalid");
    url.pathname = appRoute(url.pathname);
    const path = url.pathname.replace(/\/+$/, "").toLowerCase();
    if (url.pathname.startsWith("//") || ["/platform/login/complete", "/login", "/register", "/forgot-password"].includes(path)) return "/";
    return url.pathname + url.search + url.hash;
}

export function platformLoginPage(value: string) {
    const next = platformLoginNext(value);
    return next === "/" ? "/login" : "/login?next=" + encodeURIComponent(next);
}

// Only an explicitly configured HTTP loopback build hands login to its HTTPS Studio instance.
export function loopbackPreviewLogin(location: Pick<Location, "hostname" | "protocol">, base: string | undefined, next: string, recovery = false) {
    if (!base || location.protocol !== "http:" || !["127.0.0.1", "localhost"].includes(location.hostname)) return;
    try {
        const url = new URL(base);
        if (url.protocol !== "https:" || url.username || url.password || url.search || url.hash) return;
        url.pathname = `${url.pathname.replace(/\/+$/, "")}/${recovery ? "forgot-password" : "login"}`;
        url.searchParams.set("next", platformLoginNext(next));
        return url.href;
    } catch {
        return;
    }
}

export function rememberPlatformLoginNext(value: string) {
    try {
        window.sessionStorage.setItem(nextKey, platformLoginNext(value));
    } catch {
        /* The fixed callback also works without storage. */
    }
}

export function readPlatformLoginNext() {
    try {
        return platformLoginNext(window.sessionStorage.getItem(nextKey));
    } catch {
        return "/";
    }
}

export function clearPlatformLoginNext() {
    try {
        window.sessionStorage.removeItem(nextKey);
    } catch {
        /* Storage can be disabled. */
    }
}
