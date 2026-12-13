import { afterEach, expect, spyOn, test } from "bun:test";
import * as api from "../src/services/api/drama";
import { dramaSegmentGenerationInput, readSavedDramaCastGeneration, readSavedDramaSegmentGeneration, savedDramaGenerationGuard } from "../src/services/drama-generation-input";
import { resolveVideoImageReferences } from "../src/services/api/video-reference-roles";

const summary = { project: { id: "p" }, production: { revision: 12 } } as api.DramaSummary;
const cast = { id: "c", projectId: "p", revision: 8 } as api.DramaCast;
const detail = { episode: { id: "e", projectId: "p", revision: 9 }, assetReadiness: { ready: true, total: 1, readyCount: 1, missing: [] }, segments: [{ id: "s", index: 0, revision: 10 }] } as api.DramaEpisodeDetail;
const spies: Array<{ mockRestore: () => void }> = [];
afterEach(() => {
    for (const spy of spies.splice(0)) spy.mockRestore();
});
function reads() {
    const project = spyOn(api, "getDrama").mockResolvedValue(summary);
    const assets = spyOn(api, "listDramaCast").mockResolvedValue({ cast: [cast] });
    const episode = spyOn(api, "getDramaEpisode").mockResolvedValue(detail);
    spies.push(project, assets, episode);
    return { project, assets, episode };
}

test("saved asset uses current server production and returned asset revisions", async () => {
    const { project, assets } = reads();
    const input = await readSavedDramaCastGeneration("p", "c", 8, true, () => {});
    expect(project).toHaveBeenCalledTimes(1);
    expect(assets).toHaveBeenCalledTimes(1);
    expect(input).toMatchObject({ operation: "cast.regenerate", target: { castId: "c" }, expectedProductionRevision: 12, expectedRevision: 8, input: { restyleSegments: true } });
});

test("asset updated again after save cannot silently use a different input", async () => {
    const { assets } = reads();
    assets.mockResolvedValue({ cast: [{ ...cast, revision: 9 }] });
    await expect(readSavedDramaCastGeneration("p", "c", 8, false, () => {})).rejects.toThrow("资产已变化");
});

test("drama preview shares the saved request and never forwards draft frames or prompts", async () => {
    reads();
    const selected = [{ id: "s", index: 0, revision: 10, videoPrompt: "draft", videoStartFrameNodeId: "stale" }];
    for (const model of [undefined, { modelKey: "different", channelId: "platform" }]) {
        const preview = dramaSegmentGenerationInput(12, "e", 9, selected, model);
        expect(preview).toEqual(await readSavedDramaSegmentGeneration("p", "e", selected, model, () => {}));
        expect(preview.expectedSegments).toEqual([{ id: "s", index: 0, revision: 10 }]);
        expect(preview.dispatchPolicy).toBe("selected_only");
        expect(preview.input).toEqual(model ? { onlySelected: true, videoModel: model } : { onlySelected: true });
    }
});

test("native video controls keep multi references separate from explicit frame slots", () => {
    const images = ["tail", "cast"].map((id) => ({ id, name: id, type: "image/png", dataUrl: "" }));
    const frames = { videoStartFrameNodeId: "tail", videoEndFrameNodeId: "cast" };
    expect(resolveVideoImageReferences(images, { ...frames, videoEditOperation: "reference_to_video" }).map((r) => r.role)).toEqual(["reference_image", "reference_image"]);
    expect(resolveVideoImageReferences(images, frames).map((r) => r.role)).toEqual(["first_frame", "last_frame"]);
});

test("saved selected segment keeps stable identity and reads all new versions", async () => {
    reads();
    const model = { modelKey: "selected-video", channelId: "platform" };
    const input = await readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], model, () => {});
    expect(input).toMatchObject({
        operation: "segment.generate",
        target: { episodeId: "e", segments: [0] },
        expectedProductionRevision: 12,
        expectedEpisodeRevision: 9,
        expectedSegments: [{ id: "s", index: 0, revision: 10 }],
        input: { onlySelected: true, videoModel: model },
    });
});

test("same index after segment replacement does not select the new object", async () => {
    const { episode } = reads();
    episode.mockResolvedValue({ ...detail, segments: [{ ...detail.segments[0]!, id: "replacement" }] });
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], undefined, () => {})).rejects.toThrow("片段已重新拆分");
});
test("assets becoming incomplete after prompt save stop preparation using the fresh episode response", async () => {
    const { episode } = reads();
    episode.mockResolvedValue({ ...detail, assetReadiness: { ready: false, total: 1, readyCount: 0, missing: [{ castId: "c", kind: "character", name: "角色", status: "failed" }] } });
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], undefined, () => {})).rejects.toThrow("先完成本集资产");
    episode.mockResolvedValue({ ...detail, assetReadiness: undefined });
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], undefined, () => {})).rejects.toThrow("正在核对本集资产");
});

test("switching object or editing during server reads stops preparation", async () => {
    const { project, episode } = reads();
    let active = true;
    project.mockImplementation(async () => {
        active = false;
        return summary;
    });
    await expect(
        readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], undefined, () => {
            if (!active) throw new Error("changed");
        }),
    ).rejects.toThrow("changed");
    expect(episode).not.toHaveBeenCalled();
});

test("failed read is propagated without producing a generation input", async () => {
    const { episode } = reads();
    episode.mockRejectedValue(new Error("unavailable"));
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 10 }], undefined, () => {})).rejects.toThrow("unavailable");
});

test("generation continues using this save receipt rather than guessing the revision", async () => {
    reads();
    const input = await readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 8 }], undefined, () => {}, [{ id: "s", revision: 10 }]);
    expect(input.expectedSegments).toEqual([{ id: "s", index: 0, revision: 10 }]);
});

test("same segment changed by another tab after saving cannot be generated", async () => {
    const { episode } = reads();
    episode.mockResolvedValue({ ...detail, segments: [{ ...detail.segments[0]!, revision: 11, videoPrompt: "different tab" }] });
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 8 }], undefined, () => {}, [{ id: "s", revision: 10 }])).rejects.toThrow("片段已被修改");
});

test("without a saved receipt the clicked segment version remains authoritative", async () => {
    reads();
    await expect(readSavedDramaSegmentGeneration("p", "e", [{ id: "s", index: 0, revision: 8 }], undefined, () => {}, [{ id: "other", revision: 10 }])).rejects.toThrow("片段已被修改");
});

test("server-normalized save can render before preparation continues", () => {
    let key = " name with spaces ";
    const guard = savedDramaGenerationGuard(() => key);
    key = "name with spaces";
    expect(() => guard.acceptSaved(key)).not.toThrow();
    expect(() => guard.assertCurrent()).not.toThrow();
});

test("user edit while saving or reading cannot be mistaken for normalization", () => {
    let key = "original edit";
    const guard = savedDramaGenerationGuard(() => key);
    key = "new user edit";
    expect(() => guard.acceptSaved("original edit trimmed")).toThrow("编辑内容已变化");
    expect(() => guard.assertCurrent()).toThrow("编辑内容已变化");
});
