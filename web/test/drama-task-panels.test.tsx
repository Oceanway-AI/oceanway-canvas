import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("制作任务面板的分集、等待、结算、历史失败与操作范围", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-task-panels.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(result.exitCode, result.stdout.toString() + result.stderr.toString()).toBe(0);
}, 35000);
