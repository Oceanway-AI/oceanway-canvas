import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { normalizeAssetCategory } from "@/lib/asset-category";
import type { LibraryAsset } from "@/pages/assets/asset-library-format";
import { getWorkspaceProject } from "@/services/api/workspace-projects";
import { assertProjectScope, workspaceProjectScope } from "@/lib/workspace-project-scope";
import { saveProjectReference } from "./project-reference-write";
import { linkProjectAsset } from "@/services/api/projects";
import { getRemoteAsset } from "@/services/api/user-data";
import { insertLibraryAsset, saveAdoptedLibraryAsset } from "./platform-material-selection";

export async function addLibraryReferenceToDramaProject(projectId: string, asset: LibraryAsset, scope = workspaceProjectScope()) {
    const session = captureUserSession();
    const check = () => {
        assertCurrentUserSession(session);
        assertProjectScope(scope);
    };
    check();
    const project = await getWorkspaceProject(projectId, session.signal);
    check();
    if (project.project.id !== projectId || project.project.type !== "short-drama" || project.project.status === "archived") throw new Error("请选择影视项目");
    let assetId = asset.id;
    if (asset.metadata?.platformMaterial) {
        const payload = await insertLibraryAsset(asset);
        check();
        assetId = await saveAdoptedLibraryAsset(payload);
        check();
    } else {
        const result = await getRemoteAsset(asset.id);
        check();
        if (result.asset.id !== asset.id || result.asset.kind !== asset.kind) throw new Error("所选素材已变化，请重新选择");
    }
    await saveProjectReference(scope, session, projectId, assetId, true, () => linkProjectAsset(projectId, { assetId, category: normalizeAssetCategory(asset.category), title: asset.title, source: "uploaded" }, session.signal));
}
