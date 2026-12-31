import type { AppProduct } from "./app-product";
import { http } from "@/services/api/request";

type SiteURLs = Record<AppProduct, string>;
let pending: Promise<SiteURLs> | undefined;

export function getSiteURLs(): Promise<SiteURLs> {
    pending ??= http.get<SiteURLs>("/sites").catch((error) => {
        pending = undefined;
        throw error;
    });
    return pending;
}

// The API supplies environment-specific entry points, including development
// prefixes. Pages supply only a product-relative path, never a destination host.
export async function siteURL(site: AppProduct, path: string): Promise<string> {
    const sites = await getSiteURLs();
    return resolveSiteURL(sites, site, path);
}

export function resolveSiteURL(sites: SiteURLs, site: AppProduct, path: string) {
    if (!path.startsWith("/") || path.startsWith("//") || /[\\\r\n]/.test(path)) throw new Error("站点内路径无效");
    const base = new URL(sites[site]);
    if (!["https:", "http:"].includes(base.protocol) || base.username || base.password || base.search || base.hash) throw new Error("站点入口配置无效");
    return new URL(base.href.replace(/\/$/, "") + path).href;
}
