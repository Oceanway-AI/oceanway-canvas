import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("real route guard keeps edits on failed save and resumes the original navigation", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-workspace-edit-guard.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("17 pass");
    expect(output).toContain("0 fail");
}, 60000);
