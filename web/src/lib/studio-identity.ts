import { appBasePath } from "./app-path";

// Change together with the server write contract when the user-key format changes.
export const STUDIO_IDENTITY_VERSION = "platform-id-v1";

// Products and device previews can share an origin but never a draft database.
// Keep the established Studio keys so its existing personal work stays visible.
export function studioInstanceStorageKey(key: string, base = appBasePath) {
    const device = /^\/dev\/(studio|drama|commerce)\/([a-z][a-z0-9-]{0,19})\/?$/.exec(base);
    if (device) return device[1] === "studio" ? `${key}:dev:${device[2]}` : `${key}:dev:${device[1]}:${device[2]}`;
    const product = /^\/(drama|commerce)\/?$/.exec(base);
    return product ? `${key}:product:${product[1]}` : key;
}

export const STUDIO_STORAGE_NAME = studioInstanceStorageKey(`oceanway-studio-${STUDIO_IDENTITY_VERSION}`);
