import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("asset workspace preserves identity, history previews and guarded editing", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-asset-workspace.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("26 pass");
    expect(output).toContain("0 fail");
}, 65000);
