import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("file picker keeps authorized results separate from professional assets and local caches", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/asset-site-scope.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("3 pass");
    expect(output).toContain("0 fail");
}, 65000);
