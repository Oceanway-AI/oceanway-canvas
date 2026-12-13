import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import type { ProjectAsset } from "@/services/api/projects";
import type { RemoteResource } from "@/services/api/resources";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { http } from "@/services/api/request";
import type { Asset } from "@/stores/use-asset-store";
import { assertSuiteCommandSource, suiteCommandSource, suiteSourceContext } from "./suite-source-context";

function context(projectId: string) {
    const source = suiteSourceContext(projectId);
    if (!source) throw new Error("请从原来源画布引用素材");
    const session = captureUserSession();
    const identity = suiteCommandSource(projectId);
    return {
        source,
        check: () => {
            assertCurrentUserSession(session);
            assertSuiteCommandSource(projectId, identity);
        },
    };
}

// Every site reads the same resource; selecting it does not create a second binding.
export async function prepareSuiteDramaResource(projectId: string, resourceId: string) {
    const { check } = context(projectId);
    const result = await http.get<{ resource: RemoteResource }>(`/resources/${encodeURIComponent(resourceId)}`);
    check();
    if (result.resource.id !== resourceId || result.resource.provider !== "platform" || result.resource.status !== "ready") throw new Error("来源素材尚未就绪");
    return result.resource.id;
}

// Receiving nodes use the canonical business Asset identity, not a foreign Asset ID.
export async function prepareSuiteProjectReference(projectId: string, asset: ProjectAsset): Promise<ProjectAsset> {
    const { source, check } = context(projectId);
    if (asset.visual && !asset.storageKey) {
        const result = await http.get<{ asset: Asset }>(`/assets/${encodeURIComponent(asset.id)}`);
        check();
        if (result.asset.id !== asset.id) throw new Error("来源素材身份不匹配");
        const data = result.asset.data;
        asset = { ...asset, mediaType: result.asset.kind, storageKey: "storageKey" in data ? data.storageKey : undefined, previewText: result.asset.kind === "text" ? result.asset.data.content : asset.previewText };
    }
    if (asset.mediaType === "text" && asset.previewText) return asset;
    const cover = asset.character?.representations.find((r) => r.role === "primary") || asset.character?.representations[0];
    const resourceId = cover?.resourceId || resourceIdFromStorageKey(asset.storageKey);
    if (!resourceId) throw new Error("所选素材尚无可引用文件，请在来源项目中完善");
    const result = await http.post<{ assets: Array<{ resourceId: string; assetId: string }> }>("/suite/canvas-assets", { canvasId: source.canvasId, resources: [{ resourceId, title: asset.title, category: asset.category }] });
    check();
    const received = result.assets.find((a) => a.resourceId === resourceId);
    if (!received?.assetId) throw new Error("来源素材未完成引用，画布尚未插入节点");
    return { ...asset, id: received.assetId, mediaType: cover ? "image" : asset.mediaType, storageKey: `resource:${resourceId}`, character: undefined, visual: undefined, folderId: undefined };
}
