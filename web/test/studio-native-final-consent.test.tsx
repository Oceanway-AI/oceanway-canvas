import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("native and historical Task bills use the existing confirmation control", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/studio-native-final-consent.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 35000);
