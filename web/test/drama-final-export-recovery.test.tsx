import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("原生成片页重开恢复导出和原登记", () => {
    const result = Bun.spawnSync([process.execPath, "test", "--timeout", "15000", "./test/fixtures/drama-final-export-recovery.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 180000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 180000);
