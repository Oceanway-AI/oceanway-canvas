import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("原生创建页的费用预估与预算回填", () => {
    const result = Bun.spawnSync([process.execPath, "test", "--timeout", "15000", "./test/fixtures/drama-create-estimate.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 180000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 180000);
