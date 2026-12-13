import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("server preview binds each explicit action and recovers its original command", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-action-preview.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("45 pass");
    expect(output).toContain("0 fail");
}, 65000);
