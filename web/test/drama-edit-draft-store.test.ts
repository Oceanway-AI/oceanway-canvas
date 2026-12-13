import { expect, test } from "bun:test";
import { createDramaEditDraftStore, dramaEditDraftKey, type DramaDraftStorage } from "../src/lib/drama/edit-draft-store";

test("draft keys isolate user, workspace, project and stable object", () => {
    expect(dramaEditDraftKey("guest", "", "p", "s")).toBeNull();
    const keys = [dramaEditDraftKey("a", "one", "p", "s"), dramaEditDraftKey("b", "one", "p", "s"), dramaEditDraftKey("a", "two", "p", "s"), dramaEditDraftKey("a", "one", "q", "s"), dramaEditDraftKey("a", "one", "p", "t")];
    expect(new Set(keys).size).toBe(5);
});

function fixture() {
    const data = new Map<string, unknown>();
    const storage = {
        getItem: async (key: string) => data.get(key) ?? null,
        setItem: async (key: string, value: unknown) => {
            data.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            data.delete(key);
        },
    } as DramaDraftStorage;
    return { data, storage, store: createDramaEditDraftStore(storage) };
}
test("read waits for ordered writes and preserves the user's original baseline", async () => {
    const { store } = fixture();
    const first = store.write("key", { revision: 3, text: "original" }, { revision: 3, text: "first" });
    const second = store.write("key", { revision: 3, text: "original" }, { revision: 3, text: "latest" });
    const read = await store.read<{ revision: number; text: string }>("key");
    await Promise.all([first, second]);
    expect(read?.baseline).toEqual({ revision: 3, text: "original" });
    expect(read?.value.text).toBe("latest");
});
test("explicit discard is ordered after any earlier writes", async () => {
    const { store } = fixture();
    const write = store.write("key", "old", "draft");
    const remove = store.remove("key");
    await Promise.all([write, remove]);
    expect(await store.read("key")).toBeNull();
});
test("a quota failure rejects preservation but does not poison later retry", async () => {
    const { data, storage } = fixture();
    let fail = true;
    storage.setItem = async <T>(key: string, value: T): Promise<T> => {
        if (fail) throw new DOMException("quota", "QuotaExceededError");
        data.set(key, value);
        return value;
    };
    const store = createDramaEditDraftStore(storage);
    await expect(store.write("key", "old", "draft")).rejects.toThrow("quota");
    fail = false;
    await store.write("key", "old", "retry");
    expect((await store.read<string>("key"))?.value).toBe("retry");
});
test("malformed or future format records are not presented as restorable", async () => {
    const { data, store } = fixture();
    data.set("key", { version: 2, baseline: "old", value: "new", updatedAt: 1 });
    expect(await store.read("key")).toBeNull();
    data.set("key", { version: 1, updatedAt: 1 });
    expect(await store.read("key")).toBeNull();
});
