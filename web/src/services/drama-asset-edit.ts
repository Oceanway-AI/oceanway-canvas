import * as api from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { requireCurrentEditResult, submitDramaEdit } from "./drama-edit-command";
import { submitDramaWorkspaceCommand } from "./drama-workspace-command";

const platform = () => useUserStore.getState().platformIdentity;
function castProjection(result: api.DramaEditCommandResult) {
    const current = requireCurrentEditResult(result);
    if (!current.cast) throw new Error("保存已完成，当前资产尚待回读");
    return current.cast;
}

// Original controls share the command boundary so uploads, pickers and forms
// preserve the same read version and recoverable intent.
export async function updateDramaCast(...args: Parameters<typeof api.updateDramaCast>) {
    if (!platform()) return api.updateDramaCast(...args);
    const [projectId, id, input] = args;
    return { cast: castProjection(await submitDramaEdit(projectId, { operation: "cast.edit", id, input })) };
}
export async function updateDramaSettings(...args: Parameters<typeof api.updateDramaSettings>) {
    if (!platform()) return api.updateDramaSettings(...args);
    const [projectId, input] = args;
    if (input.expectedRevision === undefined) throw new Error("作品读取版本尚未就绪");
    const result = requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "settings.edit", id: projectId, input: { settings: input.settings, expectedRevision: input.expectedRevision } }));
    if (!result.summary) throw new Error("设置已保存，当前作品尚待回读");
    return result.summary;
}
export async function addDramaCastLook(...args: Parameters<typeof api.addDramaCastLook>) {
    if (!platform()) return api.addDramaCastLook(...args);
    const [projectId, id, input] = args;
    return { look: castProjection(await submitDramaEdit(projectId, { operation: "cast.look.create", id, input })) };
}
export async function updateDramaCastLook(...args: Parameters<typeof api.updateDramaCastLook>): Promise<{ look: api.DramaCast; affectedSegments?: number }> {
    if (!platform()) return api.updateDramaCastLook(...args);
    const [projectId, id, input] = args;
    return { look: castProjection(await submitDramaEdit(projectId, { operation: "cast.look.edit", id, input })) };
}
export async function setDramaCastVoice(...args: Parameters<typeof api.setDramaCastVoice>): Promise<{ cast: api.DramaCast; affectedSegments?: number }> {
    if (!platform()) return api.setDramaCastVoice(...args);
    const [projectId, id, input] = args;
    return { cast: castProjection(await submitDramaEdit(projectId, { operation: "cast.voice.set", id, input })) };
}
export async function clearDramaCastVoice(...args: Parameters<typeof api.clearDramaCastVoice>): Promise<{ cast: api.DramaCast; affectedSegments?: number }> {
    if (!platform()) return api.clearDramaCastVoice(...args);
    const [projectId, id, restyleSegments, baseline] = args;
    return { cast: castProjection(await submitDramaEdit(projectId, { operation: "cast.voice.clear", id, input: { ...baseline, restyleSegments } })) };
}
export async function setDramaCastImage(...args: Parameters<typeof api.setDramaCastImage>): Promise<{ cast: api.DramaCast; affectedSegments?: number; unchanged?: boolean }> {
    if (!platform()) return api.setDramaCastImage(...args);
    const [projectId, id, resourceId, restyleSegments, source, baseline] = args;
    return { cast: castProjection(await submitDramaEdit(projectId, { operation: "cast.image.set", id, input: { ...baseline, ...source, resourceId, restyleSegments } })) };
}
export async function deleteDramaCastLook(projectId: string, lookId: string, restyleSegments: boolean, baseline?: api.DramaEditBaseline & { parentRevision?: number }): Promise<{ affectedSegments?: number }> {
    if (!platform()) return api.deleteDramaCastLook(projectId, lookId, restyleSegments, baseline);
    if (baseline?.expectedRevision === undefined || baseline.parentRevision === undefined) throw new Error("造型或角色读取版本尚未就绪，请重新打开资产");
    await submitDramaWorkspaceCommand(projectId, { operation: "cast.look.delete", id: lookId, input: { ...baseline, parentRevision: baseline.parentRevision, restyleSegments } });
    return {};
}
