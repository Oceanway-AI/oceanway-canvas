import { expect, test } from "bun:test";
import { creationEntry } from "@/pages/create/creation-conversations";

test("a bare create navigation never resumes the latest model, while a named task restores its choice", () => {
    const recent = { id: "b", model: "manual-b" },
        earlier = { id: "a", model: "manual-a" },
        fresh = { id: "new", model: "" };
    const history = [recent, earlier];
    expect(creationEntry(history, null, fresh)).toEqual({ active: fresh, rows: [fresh, ...history] });
    expect(creationEntry(history, "a", fresh)).toEqual({ active: earlier, rows: history });
    expect(creationEntry(history, "missing", fresh).active).toBe(fresh);
    const edited = { id: "new", model: "manual-c" };
    expect(creationEntry([recent, edited], null, fresh).active).toBe(edited);
});
