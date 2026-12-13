import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("the actual cut hook refuses late reads and edits after workspace reentry", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-cut-editor-scope.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("4 pass");
    expect(output).toContain("0 fail");
});
