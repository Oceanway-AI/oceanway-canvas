import { expect, test } from "bun:test";
import { resolve } from "node:path";

for (const product of ["drama", "studio", "commerce"]) {
    test(`TC-DR-LAUNCH-01/06: real ${product} routes host the existing pages`, () => {
        const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-launch-routing.harness.tsx"], {
            cwd: resolve(import.meta.dir, ".."),
            env: { ...process.env, DRAMA_TEST_PRODUCT: product },
            timeout: 30000,
        });
        expect(result.exitCode, result.stdout.toString() + result.stderr.toString()).toBe(0);
    }, 35000);
}
