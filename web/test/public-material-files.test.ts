import { afterEach, expect, spyOn, test } from "bun:test";
import { apiClient } from "@/services/api/request";
import { getPlatformMaterialAccess, type PlatformMaterialAsset } from "@/services/api/platform-materials";
import { platformLibraryAsset } from "@/services/platform-library-assets";
import { preparePlatformMaterialInsert } from "@/services/platform-material-selection";
import { clearResourceAccessCache, getResourceAccess } from "@/services/api/resources";

const previous = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = previous;
    clearResourceAccessCache();
});
const original = "https://cdn.example/public/original.png";
function asset(): PlatformMaterialAsset {
    return {
        asset_id: "a",
        title: "Image",
        kind: "image",
        state: "ready",
        current_version_id: "v",
        tags: [],
        created_at: "",
        updated_at: "",
        source_type: "upload",
        projects: [],
        version: { version_id: "v", asset_id: "a", file_id: "f" },
        file: {
            file_id: "f",
            byte_length: "10",
            content_type: "image/png",
            sha256: "",
            delivery_state: "ready",
            public_url: original,
            public_urls: { original, thumbnail: "https://cdn.example/public/thumbnail.webp", preview: "https://cdn.example/public/preview.webp", download: original + "/download" },
        },
    };
}
test("library projection uses stable exact variants and preserves original/download identity", () => {
    const projected = platformLibraryAsset(asset());
    expect(projected.coverUrl).toBe("https://cdn.example/public/thumbnail.webp");
    expect(projected.metadata?.publicOriginalURL).toBe(original);
    expect(projected.metadata?.publicDownloadURL).toBe(original + "/download");
});
test("published file access needs neither an HTTP ticket nor expiry fields", async () => {
    apiClient.defaults.adapter = async () => {
        throw new Error("must not request a ticket");
    };
    const value = asset();
    expect((await getPlatformMaterialAccess(value)).url).toBe(value.file.public_urls?.preview);
    expect((await getPlatformMaterialAccess(value, true)).url).toBe(original + "/download");
});
test("new adoption rejects pending distribution before any request", async () => {
    const pending = asset();
    pending.file.delivery_state = "pending";
    apiClient.defaults.adapter = async () => {
        throw new Error("unexpected adoption");
    };
    await expect(preparePlatformMaterialInsert(pending)).rejects.toThrow("素材尚未就绪");
});

test("resource copy prefers its stable original and does not renew the legacy ticket", async () => {
    clearResourceAccessCache();
    let requests = 0;
    apiClient.defaults.adapter = async (config) => {
        requests++;
        expect(config.url).toBe("/resources/access");
        return {
            config,
            status: 200,
            statusText: "OK",
            headers: {},
            data: {
                code: 0,
                data: {
                    items: [
                        {
                            resourceId: "published",
                            access: {
                                resourceId: "published",
                                requestedVariant: "original",
                                actualVariant: "original",
                                url: original,
                                publicUrl: original,
                                delivery: "cdn",
                                issuedAt: new Date().toISOString(),
                                refreshAt: "",
                                revision: "1",
                            },
                        },
                    ],
                },
            },
        };
    };
    const initial = await getResourceAccess("resource:published", "copy", "original");
    expect(initial.url).toBe(original);
    const later = spyOn(Date, "now").mockReturnValue(Date.now() + 16 * 60_000);
    try {
        expect((await getResourceAccess("resource:published", "copy", "original")).url).toBe(original);
        expect(requests).toBe(1);
    } finally {
        later.mockRestore();
    }
});
