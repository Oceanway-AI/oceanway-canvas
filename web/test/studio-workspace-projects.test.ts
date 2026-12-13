import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("Studio project pages use shared project identities and explicit content, material and canvas actions", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/studio-workspace-projects.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("3 pass");
    expect(output).toContain("0 fail");
}, 65000);
