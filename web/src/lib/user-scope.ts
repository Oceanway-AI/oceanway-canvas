import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";

export const ACTIVE_USER_SCOPE_KEY = `${STUDIO_STORAGE_NAME}:active-user-scope`;
const GUEST_SCOPE = "guest";
// Only this tab’s authenticated session may switch its persistence namespace.
let tabUserScope: string | undefined;
let sessionController = new AbortController();
export function captureUserSession() {
    const userId = getActiveUserScope();
    return { scope: userId, userId, signal: sessionController.signal };
}
export function assertCurrentUserSession(snapshot: ReturnType<typeof captureUserSession>) {
    if (snapshot.signal.aborted || snapshot.userId !== getActiveUserScope() || snapshot.userId === GUEST_SCOPE) {
        throw new DOMException("账号已切换，请重新打开作品", "AbortError");
    }
}
let userScopedPersistenceSuppressionDepth = 0;

export function withUserScopedPersistenceSuppressed<T>(operation: () => T) {
    userScopedPersistenceSuppressionDepth += 1;
    try {
        return operation();
    } finally {
        userScopedPersistenceSuppressionDepth -= 1;
    }
}

export function isUserScopedPersistenceSuppressed() {
    return userScopedPersistenceSuppressionDepth > 0;
}

export function getActiveUserScope() {
    if (typeof window === "undefined") return GUEST_SCOPE;
    return tabUserScope ?? GUEST_SCOPE;
}

export function setActiveUserScope(userId?: string | null) {
    if (typeof window === "undefined") return;
    const next = userId || GUEST_SCOPE;
    if (next !== tabUserScope) {
        sessionController.abort();
        sessionController = new AbortController();
    }
    tabUserScope = next;
    window.localStorage.setItem(ACTIVE_USER_SCOPE_KEY, tabUserScope);
}

export function scopedStorageKey(name: string, scope = getActiveUserScope()) {
    return `${STUDIO_STORAGE_NAME}:${name}:user:${scope}`;
}

export const scopedLocalStorage = {
    getItem: (name: string) => {
        if (typeof window === "undefined") return null;
        return window.localStorage.getItem(scopedStorageKey(name));
    },
    setItem: (name: string, value: string) => {
        if (typeof window === "undefined") return;
        if (isUserScopedPersistenceSuppressed()) return;
        window.localStorage.setItem(scopedStorageKey(name), value);
    },
    removeItem: (name: string) => {
        if (typeof window === "undefined") return;
        if (isUserScopedPersistenceSuppressed()) return;
        window.localStorage.removeItem(scopedStorageKey(name));
    },
};
