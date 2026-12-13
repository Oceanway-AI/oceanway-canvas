import { getDrama, getDramaEpisode, previewDramaAction, type DramaShotPatch } from "./api/drama";
import { setDramaCastImage } from "./drama-asset-edit";
import { submitDramaEdit } from "./drama-edit-command";
import { submitDramaWorkspaceCommand } from "./drama-workspace-command";
import { dramaShotRow } from "@/lib/canvas/drama-canvas-projection";
import { createStoryboardRow } from "@/lib/canvas/canvas-project-domain";
import { dramaBindingValue } from "@/lib/canvas/drama-live-binding";
import type { CanvasNodeData, StoryboardRow } from "@/types/canvas";

export function dramaShotRowPatch(before: StoryboardRow, after: StoryboardRow): DramaShotPatch {
    const patch: DramaShotPatch = {};
    for (const [field, key] of [
        ["plotDescription", "action"],
        ["shotSize", "shotSize"],
        ["camera", "camera"],
        ["imageGenerationPrompt", "imagePrompt"],
        ["videoMotionPrompt", "videoPrompt"],
    ] as const) {
        if (before[field] !== after[field]) patch[key] = after[field];
    }
    if (before.durationSeconds !== after.durationSeconds) patch.durationSeconds = after.durationSeconds;
    if (before.dialogue !== after.dialogue) {
        const match = after.dialogue.match(/^([^：:\n]+)[：:]([\s\S]*)$/u);
        patch.speaker = match ? match[1].trim() : "";
        patch.dialogue = match ? match[2] : after.dialogue;
    }
    return patch;
}

/** 与制作页共用原 CAS 编辑命令；保存和切换已有版本不派发模型任务。 */
export type DramaCanvasSaveCheckpoint = { value: string; revision: number; episodeRevision?: number; segmentRevision?: number; rowIdChange?: { from: string; to: string } };
export async function saveDramaCanvasBinding(node: CanvasNodeData, checkpoint: (saved: DramaCanvasSaveCheckpoint) => void = () => {}) {
    const binding = node.metadata?.dramaBinding;
    if (!binding) throw new Error("节点没有作品内容绑定");
    const value = dramaBindingValue(node);
    const projectId = binding.projectId;
    if (binding.field === "imageResourceId") {
        if (!value) throw new Error("参考图尚未保存为可用素材，原作品图片保持不变");
        const result = await setDramaCastImage(projectId, binding.id, value, true, { source: "canvas", taskId: node.metadata?.taskId }, { expectedRevision: binding.revision });
        return { value, revision: result.cast.revision };
    }
    if (binding.field === "videoResourceId") {
        if (!value) throw new Error("视频尚未保存为可用素材，原作品视频保持不变");
        const [summary, detail] = await Promise.all([getDrama(projectId), getDramaEpisode(projectId, binding.episodeId!)]);
        const segment = detail.segments.find((item) => item.id === binding.id);
        if (!segment || segment.revision !== binding.revision) throw new Error("片段已在另一处更新，画布版本仍保留，请重新比较");
        const adopt = { resourceId: value, taskId: node.metadata?.taskId, cascade: false, expectedRevision: binding.revision, expectedSegmentId: binding.id };
        const preview = await previewDramaAction(projectId, {
            operation: "segment.adopt",
            target: { episodeId: binding.episodeId, segments: [segment.index] },
            input: { onlySelected: true, adopt },
            expectedProductionRevision: summary.production.revision,
            expectedEpisodeRevision: detail.episode.revision,
            dispatchPolicy: "selected_only",
        });
        if (!preview.allowed || !preview.previewId) throw new Error(preview.dependencies.map((item) => item.message).join("；") || "当前视频暂时无法设为作品版本");
        const result = await submitDramaWorkspaceCommand(projectId, {
            operation: "segment.video.adopt",
            id: binding.id,
            episodeId: binding.episodeId!,
            index: segment.index,
            input: { ...adopt, previewId: preview.previewId, expectedProductionRevision: summary.production.revision, expectedEpisodeRevision: detail.episode.revision, dispatchPolicy: "selected_only" },
        });
        return { value, revision: result.revision, episodeRevision: result.episodeRevision };
    }
    if (binding.kind === "shots") {
        let before = JSON.parse(binding.baseline) as StoryboardRow[];
        const rows = structuredClone(node.metadata?.storyboard?.rows || []);
        if (!rows.length || new Set(rows.map((row) => row.id)).size !== rows.length) throw new Error("片段至少保留一个镜头，镜头 ID 不能重复。");
        const detail = await getDramaEpisode(projectId, binding.episodeId!);
        if (detail.episode.revision !== binding.revision) throw new Error("本集已在另一处更新，画布修改尚未保存；请比较最新内容后再保存。");
        let revision = binding.revision;
        let segmentRevision = detail.segments.find((item) => item.id === binding.id)?.revision;
        if (segmentRevision == null) throw new Error("片段已变化，画布草稿仍保留");
        const segmentIndex = detail.segments.find((item) => item.id === binding.id)!.index;
        before = detail.shots.filter((shot) => shot.segmentIndex === segmentIndex).map((shot, index) => dramaShotRow(shot, index, new Map()));
        const structureBaseline = () => ({ expectedEpisodeRevision: revision, expectedSegmentRevision: segmentRevision!, expectedSegmentId: binding.id });
        const recordStructure = (episodeRevision?: number, nextSegmentRevision?: number, rowIdChange?: { from: string; to: string }) => {
            revision = episodeRevision ?? revision;
            segmentRevision = nextSegmentRevision ?? segmentRevision;
            checkpoint({ value: JSON.stringify(before), revision, episodeRevision: revision, segmentRevision, rowIdChange });
        };
        const reloadStructure = async (rowIdChange?: { from: string; to: string }) => {
            const current = await getDramaEpisode(projectId, binding.episodeId!);
            const segment = current.segments.find((item) => item.id === binding.id);
            if (!segment || current.episode.revision !== revision || segment.revision !== segmentRevision) throw new Error("片段已在另一处变化，已保存部分和画布草稿均保留");
            before = current.shots.filter((shot) => shot.segmentIndex === segment.index).map((shot, index) => dramaShotRow(shot, index, new Map()));
            checkpoint({ value: JSON.stringify(before), revision, episodeRevision: revision, segmentRevision, rowIdChange });
        };
        for (const row of rows) {
            if (before.some((item) => item.id === row.id)) continue;
            const anchor = before[before.length - 1];
            const result = await submitDramaWorkspaceCommand(projectId, { operation: "shot.insert", id: anchor.id.replace(/^drama-shot:/, ""), input: { ...structureBaseline(), position: "after" } });
            const from = row.id;
            row.id = `drama-shot:${result.objectId}`;
            // Save the acknowledged ID before another read can fail. Retrying
            // must edit this shot, never insert a second copy.
            before.push(createStoryboardRow(before.length + 1, { id: row.id }));
            recordStructure(result.episodeRevision, result.segmentRevision, { from, to: row.id });
            await reloadStructure();
        }
        for (const prior of [...before]) {
            if (rows.some((row) => row.id === prior.id)) continue;
            const result = await submitDramaWorkspaceCommand(projectId, { operation: "shot.delete", id: prior.id.replace(/^drama-shot:/, ""), input: structureBaseline() });
            before = before.filter((row) => row.id !== prior.id);
            recordStructure(result.episodeRevision, result.segmentRevision);
        }
        if (rows.some((row, index) => row.id !== before[index]?.id)) {
            const result = await submitDramaEdit(projectId, {
                operation: "episode.edit",
                id: binding.episodeId!,
                input: { expectedRevision: revision, shotOrder: { segmentId: binding.id, expectedSegmentRevision: segmentRevision, ids: rows.map((row) => row.id.replace(/^drama-shot:/, "")) } },
            });
            before = rows.map((row) => before.find((item) => item.id === row.id)!);
            recordStructure(result.episodeRevision ?? result.receipt.episodeRevision, result.segmentRevision ?? result.receipt.segmentRevision);
        }
        for (const [index, row] of rows.entries()) {
            const patch = dramaShotRowPatch(before[index], row);
            if (!Object.keys(patch).length) continue;
            const result = await submitDramaEdit(projectId, {
                operation: "shot.edit",
                id: row.id.replace(/^drama-shot:/, ""),
                input: { ...patch, expectedEpisodeRevision: revision, expectedSegmentRevision: segmentRevision, expectedSegmentId: binding.id },
            });
            if (result.currentUnavailable || result.supersededSinceApply) throw new Error("镜头保存后又有变化，画布修改仍保留，请重新读取后比较。");
            revision = result.episodeRevision ?? result.receipt.episodeRevision ?? revision;
            segmentRevision = result.segmentRevision ?? result.receipt.segmentRevision ?? segmentRevision;
            before[index] = row;
            checkpoint({ value: JSON.stringify(before), revision, episodeRevision: revision, segmentRevision });
        }
        return { value: JSON.stringify(rows), revision, episodeRevision: revision, segmentRevision };
    }
    const result =
        binding.kind === "segment"
            ? await submitDramaEdit(projectId, { operation: "segment.edit", episodeId: binding.episodeId!, index: binding.index!, input: { expectedRevision: binding.revision, expectedSegmentId: binding.id, videoPromptOverride: value } })
            : binding.kind === "cast"
              ? await submitDramaEdit(projectId, { operation: "cast.edit", id: binding.id, input: { expectedRevision: binding.revision, [binding.field]: value } })
              : binding.kind === "chapter"
                ? await submitDramaEdit(projectId, { operation: "chapter.edit", id: binding.id, input: { expectedRevision: binding.revision, text: value } })
                : await submitDramaEdit(projectId, { operation: "episode.edit", id: binding.id, input: { expectedRevision: binding.revision, title: value } });
    if (result.currentUnavailable || result.supersededSinceApply) throw new Error("修改已提交，但当前内容又有变化；请重新读取作品后比较。");
    const current = result.segment || result.cast || result.chapter || result.episode;
    return { value, revision: current?.revision ?? result.receipt.revision ?? binding.revision };
}
