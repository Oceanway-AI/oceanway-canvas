import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("跨工作台导航保留唯一 Agent 的挂载与草稿", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/user-layout-agent-lifecycle.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(result.exitCode, result.stdout.toString() + result.stderr.toString()).toBe(0);
}, 35000);
