import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("library joins an explicit Drama project with actor protection", () => {
    const r = Bun.spawnSync([process.execPath, "test", "./test/fixtures/library-project-reference.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(r.exitCode, r.stdout.toString() + r.stderr.toString()).toBe(0);
});
