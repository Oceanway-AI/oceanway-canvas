import { expect, test } from "bun:test";
import { DramaEditBarrier } from "../src/lib/drama/edit-barrier";

test("navigation and generation await the same pending save", async () => {
    const barrier = new DramaEditBarrier();
    let resolve!: () => void;
    let saves = 0;
    let dirty = true;
    barrier.register("prompt", {
        changed: () => dirty,
        save: async () => {
            saves++;
            await new Promise<void>((done) => {
                resolve = done;
            });
            dirty = false;
        },
        discard: () => {
            dirty = false;
        },
    });
    const first = barrier.flush();
    const second = barrier.flush();
    expect(first).toBe(second);
    expect(saves).toBe(1);
    expect(barrier.discard()).toBe(false);
    resolve();
    await first;
    expect(barrier.changed()).toBe(false);
});

test("failed save keeps dirty input and stops subsequent dependent writes", async () => {
    const barrier = new DramaEditBarrier();
    let second = 0;
    barrier.register("prompt", {
        changed: () => true,
        save: async () => {
            throw new Error("version conflict");
        },
        discard: () => {},
    });
    barrier.register("settings", {
        changed: () => true,
        save: async () => {
            second++;
        },
        discard: () => {},
    });
    await expect(barrier.flush()).rejects.toThrow("version conflict");
    expect(second).toBe(0);
    expect(barrier.changed()).toBe(true);
});

test("stale cleanup cannot remove a newer participant with the same object key", async () => {
    const barrier = new DramaEditBarrier();
    const remove = barrier.register("prompt", { changed: () => true, save: async () => {}, discard: () => {} });
    let saved = false;
    barrier.register("prompt", {
        changed: () => !saved,
        save: async () => {
            saved = true;
        },
        discard: () => {},
    });
    remove();
    await barrier.flush();
    expect(saved).toBe(true);
});

test("explicit discard only resets registered local input", () => {
    const barrier = new DramaEditBarrier();
    let dirty = true;
    let writes = 0;
    barrier.register("settings", {
        changed: () => dirty,
        save: async () => {
            writes++;
        },
        discard: () => {
            dirty = false;
        },
    });
    expect(barrier.discard()).toBe(true);
    expect(barrier.changed()).toBe(false);
    expect(writes).toBe(0);
});

test("generation receives only the revisions returned by this flush's saved editors", async () => {
    const barrier = new DramaEditBarrier();
    let revision = 4;
    let dirty = true;
    barrier.register("prompt", {
        changed: () => dirty,
        save: async () => {
            revision = 6;
            dirty = false;
        },
        discard: () => {},
        savedSegments: () => [{ id: "segment", revision }],
    });
    barrier.register("unchanged", {
        changed: () => false,
        save: async () => {
            throw new Error("must not save");
        },
        discard: () => {},
        savedSegments: () => [{ id: "segment", revision: 99 }],
    });
    expect(await barrier.flush()).toEqual([{ id: "segment", revision: 6 }]);
    expect(await barrier.flush()).toEqual([]);
});
