import assert from "node:assert/strict";
import { test } from "node:test";

import { dramaResolutionAfterModelChange, dramaVideoOptionFits, dramaVideoResolutionTiers, dramaVideoResolutionValue } from "./model-choice";
import type { DramaModelOption } from "@/services/api/drama";

function videoOption(resolutions: string[], defaultVideoResolution?: string) {
    return { capability: "video", choice: {}, label: "", videoResolutions: resolutions, defaultVideoResolution, maxAudios: 0 } as DramaModelOption;
}

test("resolution tiers follow the selected model only, including absent or empty contracts", () => {
    assert.deepEqual(dramaVideoResolutionTiers(videoOption(["1080p", "480p", "720P"])), ["480p", "720P", "1080p"]);
    assert.deepEqual(dramaVideoResolutionTiers(videoOption(["4k"])), ["4k"]);
    assert.deepEqual(dramaVideoResolutionTiers(videoOption([])), []);
    assert.deepEqual(dramaVideoResolutionTiers(), []);
});

test("resolution tiers keep 720p and 768p apart and dedupe case aliases", () => {
    const tiers = dramaVideoResolutionTiers(videoOption(["720P", "720p", "768p"]));
    assert.deepEqual(tiers, ["720P", "768p"]);
});

test("a model value is matched by tier, not by original casing", () => {
    assert.equal(dramaVideoResolutionValue(videoOption(["480P", "720P"]), "720p"), "720P");
    assert.equal(dramaVideoResolutionValue(videoOption(["480P", "720P"]), "768p"), "");
    assert.equal(dramaVideoResolutionValue(undefined, "720p"), "");
});

test("switching models keeps a supported resolution and otherwise falls back to the model default", () => {
    assert.equal(dramaResolutionAfterModelChange(undefined, "720p"), undefined);
    assert.equal(dramaResolutionAfterModelChange(videoOption(["480P", "720P"]), "720p"), "720P");
    assert.equal(dramaResolutionAfterModelChange(videoOption(["480P", "720P"]), "768p"), undefined);
    assert.equal(dramaResolutionAfterModelChange(videoOption(["480P", "720P"]), undefined), undefined);
});

test("a model with opening references can continue a scene without dedicated frame slots", () => {
    const option = { ...videoOption(["480p", "720p"]), videoRatios: ["9:16"], tailFrameChain: true };
    assert.equal(dramaVideoOptionFits(option, "9:16", "scene_tail"), true);
    assert.equal(dramaVideoOptionFits(option, "16:9", "scene_tail"), false);
    assert.equal(dramaVideoOptionFits({ ...option, tailFrameChain: false }, "9:16", "scene_tail"), false);
    assert.equal(dramaVideoOptionFits({ ...option, tailFrameChain: false }, "9:16", "parallel"), true);
});
