import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { test } from "node:test";

import { composeDramaStyleId, DEFAULT_DRAMA_STYLE_ID, DRAMA_STYLE_CATEGORIES, DRAMA_STYLE_FORMS, DRAMA_STYLE_THEMES, DRAMA_STYLES, filterDramaStyles, findDramaStyle } from "./drama-styles";

test("all presets and free combinations have a bundled visual sample shared with the form selector", () => {
    const samples = new Set<string>();
    for (const form of DRAMA_STYLE_FORMS) {
        for (const theme of DRAMA_STYLE_THEMES) {
            const sample = findDramaStyle(composeDramaStyleId(form.id, theme.id))!.cover;
            assert.equal(sample, form.cover);
            samples.add(sample);
        }
    }
    assert.equal(samples.size, DRAMA_STYLE_FORMS.length);
    for (const style of DRAMA_STYLES) samples.add(style.cover);
    for (const sample of samples) {
        assert.match(sample, /\/short-drama-styles\/[\w-]+\.jpg$/);
        assert.ok(existsSync(new URL("../../../public" + sample.slice(sample.lastIndexOf("/short-drama-styles/")), import.meta.url)), sample);
    }
});

test("style ids are unique and the default exists", () => {
    assert.equal(new Set(DRAMA_STYLES.map((style) => style.id)).size, DRAMA_STYLES.length);
    assert.ok(findDramaStyle(DEFAULT_DRAMA_STYLE_ID));
});

test("every category has styles and prompts fit the server limit", () => {
    for (const category of DRAMA_STYLE_CATEGORIES) assert.ok(filterDramaStyles(category.key, "").length > 0, category.label);
    for (const style of DRAMA_STYLES) {
        assert.ok(style.prompt.length <= 1200, style.name);
        for (const example of [style.detail.world, style.detail.wardrobe, style.detail.forbid]) assert.ok(!style.prompt.includes(example), style.name);
    }
});

test("the palace preset carries its photographic look into production while scene and wardrobe stay in the picker", () => {
    const style = findDramaStyle("live-palace")!;
    assert.match(style.detail.world, /朱红宫墙/);
    assert.match(style.detail.wardrobe, /织锦华服/);
    assert.match(style.prompt, /真人实拍/);
    assert.match(style.prompt, /墨绿/);
    assert.doesNotMatch(style.prompt, /宫墙|琉璃瓦|帷幔|烛台|华服|步摇|头冠|禁止/);
    assert.doesNotMatch(findDramaStyle("3d-mecha")!.prompt, /机甲|推进器/);
});

test("search matches names and tags across categories", () => {
    assert.ok(filterDramaStyles("hot", "仙侠").some((style) => style.id === "3d-guoman"));
    assert.ok(filterDramaStyles("all", "霸总").length >= 2);
});
