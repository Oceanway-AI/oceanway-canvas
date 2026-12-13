import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("business asset picker keeps current-site results authoritative and switches scope explicitly", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/asset-site-scope.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("1 pass");
    expect(output).toContain("0 fail");
}, 65000);
