import { getDrama, getDramaEpisode, listDramaCast, type DramaActionPreviewInput, type DramaModelChoice } from "./api/drama";
import type { DramaSavedSegmentVersion } from "@/lib/drama/edit-barrier";
import { episodeAssetBlockReason } from "@/lib/drama/episode-asset-readiness";

export function savedDramaGenerationGuard(currentKey: () => string) {
    const clickedKey = currentKey();
    let savedKey = clickedKey;
    const assertCurrent = () => {
        const key = currentKey();
        if (key !== clickedKey && key !== savedKey) throw new Error("编辑内容已变化，本次未提交生成");
    };
    return {
        assertCurrent,
        acceptSaved: (key: string) => {
            savedKey = key;
            assertCurrent();
        },
    };
}

export async function readSavedDramaCastGeneration(projectId: string, castId: string, revision: number, restyleSegments: boolean, assertCurrent: () => void): Promise<DramaActionPreviewInput> {
    assertCurrent();
    const summary = await getDrama(projectId);
    assertCurrent();
    const { cast } = await listDramaCast(projectId);
    assertCurrent();
    const current = cast.find((item) => item.id === castId && item.projectId === projectId);
    if (summary.project.id !== projectId || !current || current.revision !== revision) throw new Error("资产已变化，本次未提交生成，请重新打开当前资产");
    return { operation: "cast.regenerate", target: { castId }, input: { onlySelected: true, restyleSegments }, expectedProductionRevision: summary.production.revision, expectedRevision: current.revision, dispatchPolicy: "selected_only" };
}

export async function readSavedDramaSegmentGeneration(
    projectId: string,
    episodeId: string,
    selected: Array<{ id: string; index: number; revision: number }>,
    videoModel: DramaModelChoice | undefined,
    assertCurrent: () => void,
    savedSegments: DramaSavedSegmentVersion[] = [],
): Promise<DramaActionPreviewInput> {
    assertCurrent();
    const summary = await getDrama(projectId);
    assertCurrent();
    const detail = await getDramaEpisode(projectId, episodeId);
    assertCurrent();
    if (summary.project.id !== projectId || detail.episode.id !== episodeId || detail.episode.projectId !== projectId || !selected.length) throw new Error("制作对象已变化，本次未提交生成");
    const assetsBlocked = episodeAssetBlockReason(detail.assetReadiness);
    if (assetsBlocked) throw new Error(assetsBlocked);
    const savedVersions = new Map(savedSegments.map(({ id, revision }) => [id, revision]));
    const expectedSegments = selected.map(({ id, index, revision }) => {
        const current = detail.segments.find((item) => item.id === id && item.index === index);
        if (!current) throw new Error("片段已重新拆分，本次未提交生成，请重新选择");
        const expected = savedVersions.get(id) ?? revision;
        if (!Number.isSafeInteger(expected) || current.revision !== expected) throw new Error("片段已被修改，本次未提交生成，请核对当前内容");
        return { id, index, revision: expected };
    });
    return dramaSegmentGenerationInput(summary.production.revision, episodeId, detail.episode.revision, expectedSegments, videoModel);
}

export function dramaSegmentGenerationInput(productionRevision: number, episodeId: string, episodeRevision: number, selected: Array<{ id: string; index: number; revision: number }>, videoModel?: DramaModelChoice): DramaActionPreviewInput {
    return {
        operation: "segment.generate",
        target: { episodeId, segments: selected.map(({ index }) => index) },
        input: { onlySelected: true, ...(videoModel ? { videoModel } : {}) },
        expectedProductionRevision: productionRevision,
        expectedEpisodeRevision: episodeRevision,
        expectedSegments: selected.map(({ id, index, revision }) => ({ id, index, revision })),
        dispatchPolicy: "selected_only",
    };
}
