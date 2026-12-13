import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("cross-product materials preserve fixed files and local asset identities", () => {
    const r = Bun.spawnSync([process.execPath, "test", "./test/fixtures/suite-resource-transfer.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(r.exitCode, r.stdout.toString() + r.stderr.toString()).toBe(0);
});
