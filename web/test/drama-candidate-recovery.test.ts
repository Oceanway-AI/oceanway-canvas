import { expect, test } from "bun:test";
import { resolve } from "node:path";
test("prompt candidates preserve their original command and recover through domain jobs", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-candidate-recovery.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("39 pass");
    expect(output).toContain("0 fail");
});
