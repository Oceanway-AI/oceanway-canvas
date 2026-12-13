import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("real source candidate panel preserves explicit confirmation and stale comparison", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/suite-adoption.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("1 pass");
}, 45000);
