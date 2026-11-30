// Run with the private product capture and packet produced by the Platform
// parity probe. Only compare draft compilation; no quote or generation POST.
import assert from "node:assert/strict";
import { applyStudioPicker, studioPickerRows } from "../src/services/api/personal-media-picker";
import { systemChannelModelChannels } from "../src/lib/user-session";
import { nativeCreationSettings } from "../src/lib/platform-native-media";
import { backendProviderConfig } from "../src/services/api/generation-provider-config";
import { defaultConfig } from "../src/stores/use-config-store";
import type { PublicChannelModel } from "../src/services/api/logical-models";

const [capture, packet] = process.argv.slice(2);
const { items } = await Bun.file(capture).json();
const rows = studioPickerRows(await applyStudioPicker((await Bun.file(packet).json()).data));
let cases = 0;
for (const row of rows) {
    const baseline = items.find((i: { row: { id: number } }) => String(i.row.id) === row.id);
    assert.ok(baseline);
    const make = (m: PublicChannelModel) => {
        const channels = systemChannelModelChannels([{ id: "oceanway-platform", displayName: "OceanWay", name: "OceanWay", models: [m] }]);
        return { ...defaultConfig, channels, model: "oceanway-platform::" + m.modelKey };
    };
    const old = make({ ...row, platform: { ...baseline.row, state: "detail", media_generation_profile: baseline.native } });
    const current = make(row);
    for (const inputs of [{ reference_image: 0 }, { reference_image: 1 }]) {
        const project = (cfg: typeof old) => {
            const { settings } = nativeCreationSettings(cfg, cfg.model, {}, inputs);
            try {
                return { settings, request: backendProviderConfig({ ...cfg, ...settings }, row.capability === "video" ? "video" : "image", inputs) };
            } catch {
                return { settings, unavailable: true };
            }
        };
        const a = project(old),
            b = project(current);
        assert.ok(JSON.stringify(a) === JSON.stringify(b), `draft mismatch in ${row.capability} at case ${cases}`);
        cases++;
    }
}
console.log(`${rows.length} product models / ${cases} matching native draft configurations; zero submissions`);
