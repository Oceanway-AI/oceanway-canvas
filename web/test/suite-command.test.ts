import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("suite commands preserve intent across uncertain results and account switches", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/suite-command.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("8 pass");
});
