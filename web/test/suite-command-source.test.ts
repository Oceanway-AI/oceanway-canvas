import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("pending original Drama commands keep their source through navigation and recovery", () => {
    const r = Bun.spawnSync([process.execPath, "test", "./test/fixtures/suite-command-source.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(r.exitCode, r.stdout.toString() + r.stderr.toString()).toBe(0);
});
