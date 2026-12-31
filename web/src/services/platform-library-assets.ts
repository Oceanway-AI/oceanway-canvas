import { getPlatformMaterials, platformMaterialFileURL, publicPlatformMaterialURL, type MaterialFilters, type PlatformMaterialAsset } from "@/services/api/platform-materials";
import { uploadResourceFile } from "@/services/api/resources";
import { readUploadImageSize } from "@/lib/canvas/canvas-file-upload";
import { probeMediaMetadata } from "@/lib/media-metadata";
import { translate } from "@/i18n";
import type { LibraryAsset } from "@/pages/assets/asset-library-format";

export function platformLibraryAsset(item: PlatformMaterialAsset): LibraryAsset {
    const id = item.asset_id;
    const version = item.version.version_id;
    const file = (variant: Parameters<typeof platformMaterialFileURL>[2]) => publicPlatformMaterialURL(item, variant) || platformMaterialFileURL(id, version, variant);
    const ready = item.state === "ready";
    const base = {
        id,
        primaryVersionId: version,
        title: item.title,
        tags: item.tags || [],
        category: "material" as const,
        status: ready ? ("confirmed" as const) : ("archived" as const),
        source: item.source_type === "generation" ? translate("library.assets.platform.generated") : item.source_type === "upload" ? translate("library.assets.platform.uploaded") : item.source_type,
        createdAt: item.created_at,
        updatedAt: item.updated_at,
        metadata: {
            platformMaterial: true,
            originApp: item.origin_app,
            originProjectId: item.origin_project_id,
            starred: item.starred === true,
            projectIds: (item.projects || []).map((project) => project.project_id),
            platformFileId: item.file.file_id,
            platformFileSHA256: item.file.sha256,
            deliveryState: item.file.delivery_state,
            publicOriginalURL: publicPlatformMaterialURL(item, "original"),
            publicDownloadURL: publicPlatformMaterialURL(item, "download"),
            projectName: (item.projects || [])
                .map((project) => [project.title || project.project_id, project.app, project.project_id.slice(0, 8)].filter(Boolean).join(" · "))
                .filter(Boolean)
                .join("、"),
        },
    };
    const data = { bytes: Number(item.file.byte_length), mimeType: item.file.content_type };
    const size = { width: item.width || 0, height: item.height || 0 };
    switch (item.kind) {
        case "image":
            return { ...base, kind: "image", coverUrl: ready ? file("thumbnail") : "", data: { ...data, ...size, dataUrl: ready ? file("preview") : "" } };
        case "video":
            return { ...base, kind: "video", coverUrl: ready ? file("poster") : "", data: { ...data, ...size, durationMs: item.durationMs, url: ready ? file("playback") : "" } };
        case "audio":
            return { ...base, kind: "audio", coverUrl: "", data: { ...data, durationMs: item.durationMs, url: ready ? file("playback") : "" } };
        default:
            return { ...base, kind: "document", coverUrl: "", data: { ...data, url: "", fileName: item.title } };
    }
}

type LibraryPage = { assets: LibraryAsset[]; total: number; kindCounts?: Record<string, number>; categoryCounts?: Record<string, number>; folderCounts?: Record<string, number> };

export async function loadPlatformLibraryPage(options: MaterialFilters & { page: number; pageSize: number; kind?: string; query?: string; signal?: AbortSignal }): Promise<LibraryPage> {
    const { page: pageNumber, pageSize, kind, query, signal, ...filters } = options;
    const page = await getPlatformMaterials(pageNumber, query, kind, signal, { ...filters, limit: pageSize });
    return { assets: page.items.map(platformLibraryAsset), total: Number(page.total) };
}

export async function uploadLibraryMaterial(file: File) {
    const kind = file.type.startsWith("image/") ? "image" : file.type.startsWith("video/") ? "video" : file.type.startsWith("audio/") ? "audio" : "file";
    const meta = kind === "image" ? await readUploadImageSize(file).catch(() => ({})) : await probeMediaMetadata(file);
    const resource = await uploadResourceFile(file, kind, { fileName: file.name, ...meta });
    if (!resource.material) throw new Error(translate("library.assets.detailFailed"));
    return resource.material;
}
