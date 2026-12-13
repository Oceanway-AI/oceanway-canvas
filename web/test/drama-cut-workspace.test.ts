import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("local cuts isolate workspace and copy legacy files only after explicit recovery", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-cut-workspace.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("6 pass");
    expect(output).toContain("0 fail");
});
