import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("asset ZIP imports retain versions and resume original uploads and commands", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-asset-import-recovery.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 120000 });
    expect(run.exitCode, new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr)).toBe(0);
});
