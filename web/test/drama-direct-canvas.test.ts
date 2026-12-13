import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("Drama opens its project canvas directly and keeps the same ID in Studio", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-direct-canvas.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    expect(result.exitCode, result.stdout.toString() + result.stderr.toString()).toBe(0);
}, 35000);
