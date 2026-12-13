import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { normalizeAssetCategory } from "@/lib/asset-category";
import type { LibraryAsset } from "@/pages/assets/asset-library-format";
import { getProject, linkProjectAsset } from "@/services/api/projects";
import { getRemoteAsset } from "@/services/api/user-data";
import { insertLibraryAsset, saveAdoptedLibraryAsset } from "./platform-material-selection";

export async function addLibraryReferenceToDramaProject(projectId: string, asset: LibraryAsset) {
    const session = captureUserSession();
    const project = await getProject(projectId);
    assertCurrentUserSession(session);
    if (project.project.id !== projectId || project.project.type !== "short-drama") throw new Error("请选择影视项目");
    let assetId = asset.id;
    if (asset.metadata?.platformMaterial) {
        const payload = await insertLibraryAsset(asset);
        assertCurrentUserSession(session);
        assetId = await saveAdoptedLibraryAsset(payload);
        assertCurrentUserSession(session);
    } else {
        const result = await getRemoteAsset(asset.id);
        assertCurrentUserSession(session);
        if (result.asset.id !== asset.id || result.asset.kind !== asset.kind) throw new Error("所选素材已变化，请重新选择");
    }
    const result = await linkProjectAsset(projectId, { assetId, category: normalizeAssetCategory(asset.category), title: asset.title, source: "uploaded" }, session.signal);
    assertCurrentUserSession(session);
    return result;
}
