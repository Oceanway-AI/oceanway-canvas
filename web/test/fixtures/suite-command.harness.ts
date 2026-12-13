import { beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
Object.defineProperty(globalThis, "window", { configurable: true, value: new Window({ url: "https://test.example" }) });
const data = new Map<string, unknown>();
let failWrite = false;
let afterWrite: (() => void) | undefined;
const localforage = (await import("localforage")).default;
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => structuredClone(data.get(key) ?? null),
        setItem: async (key: string, value: unknown) => {
            if (failWrite) throw new Error("quota");
            data.set(key, structuredClone(value));
            afterWrite?.();
            return value;
        },
        removeItem: async (key: string) => {
            data.delete(key);
        },
    }) as LocalForage;
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { submitSuiteCommand, readSuiteCommand } = await import("../../src/services/suite-command");
const { ApiError } = await import("../../src/services/api/request");
function scope(user: string, workspace = "space_a") {
    setActiveUserScope(user);
    useUserStore.setState({ workspaceContext: { userId: user, workspaceId: workspace, workspaceKind: "personal", workspaceName: "", membershipGeneration: 1, supported: true } });
}
beforeEach(() => {
    data.clear();
    failWrite = false;
    afterWrite = undefined;
    scope("alice");
});
test("unknown reply reuses persisted command and changed intent cannot replace it", async () => {
    let first = "";
    await expect(
        submitSuiteCommand("open", "p", { project: "p" }, async (input) => {
            first = input.commandId;
            expect(data.size).toBe(1);
            throw new Error("lost reply");
        }),
    ).rejects.toThrow("lost reply");
    await expect(submitSuiteCommand("open", "p", { project: "other" }, async () => "bad")).rejects.toThrow("上次操作");
    expect(
        await submitSuiteCommand("open", "p", { project: "p" }, async (input) => {
            expect(input.commandId).toBe(first);
            return "canvas-a";
        }),
    ).toBe("canvas-a");
    expect(data.size).toBe(0);
});
test("persistence failure prevents submission", async () => {
    failWrite = true;
    let sent = 0;
    await expect(submitSuiteCommand("open", "p", {}, async () => ++sent)).rejects.toThrow("quota");
    expect(sent).toBe(0);
});
test("reopened editor reads the original input only in its account and workspace", async () => {
    const input = { candidateId: "a", expectedVersion: 1, media: { versionId: "v1" } };
    await expect(
        submitSuiteCommand("save", "c", input, async () => {
            throw new Error("lost");
        }),
    ).rejects.toThrow();
    expect(await readSuiteCommand("save", "c")).toEqual(input);
    scope("bob");
    expect(await readSuiteCommand("save", "c")).toBeNull();
    scope("alice", "space_b");
    expect(await readSuiteCommand("save", "c")).toBeNull();
    scope("alice");
    expect(await readSuiteCommand("save", "c")).toEqual(input);
});
test("definitive conflict permits a fresh comparison while unknown and unauthorized outcomes remain recoverable", async () => {
    await expect(
        submitSuiteCommand("adopt", "p", { version: 1 }, async () => {
            throw new ApiError("stale", { status: 409 });
        }),
    ).rejects.toThrow("stale");
    expect(await readSuiteCommand("adopt", "p")).toBeNull();
    await expect(
        submitSuiteCommand("adopt", "p", { version: 2 }, async () => {
            throw new ApiError("denied", { status: 403 });
        }),
    ).rejects.toThrow("denied");
    expect(await readSuiteCommand("adopt", "p")).toEqual({ version: 2 });
});
test("account and workspace switches during persistence prevent sending", async () => {
    for (const change of [() => scope("bob"), () => scope("alice", "space_b")]) {
        scope("alice");
        afterWrite = change;
        let sent = 0;
        await expect(submitSuiteCommand("open", "p", {}, async () => ++sent)).rejects.toThrow();
        expect(sent).toBe(0);
    }
});
test("late success after account switch cannot navigate or erase original recovery", async () => {
    let first = "";
    await expect(
        submitSuiteCommand("open", "p", {}, async (input) => {
            first = input.commandId;
            scope("bob");
            return "canvas-a";
        }),
    ).rejects.toThrow();
    expect(data.size).toBe(1);
    await submitSuiteCommand("open", "p", {}, async (input) => {
        expect(input.commandId).not.toBe(first);
        return "canvas-b";
    });
    scope("alice");
    await submitSuiteCommand("open", "p", {}, async (input) => {
        expect(input.commandId).toBe(first);
        return "canvas-a";
    });
    expect(data.size).toBe(0);
});
test("concurrent duplicate sends are suppressed until the first settles", async () => {
    let finish!: () => void;
    let started!: () => void;
    const ready = new Promise<void>((resolve) => {
        started = resolve;
    });
    const response = new Promise<void>((resolve) => {
        finish = resolve;
    });
    const one = submitSuiteCommand("open", "p", {}, async () => {
        started();
        await response;
        return "canvas";
    });
    await ready;
    await expect(submitSuiteCommand("open", "p", {}, async () => "bad")).rejects.toThrow("正在提交");
    finish();
    await one;
});
test("confirmed unwritten missing target releases editor while source access uncertainty preserves recovery", async () => {
    await expect(
        submitSuiteCommand("save", "canvas", { shot: "gone" }, async () => {
            throw new ApiError("target gone", { status: 404, reason: "suite_target_unavailable" });
        }),
    ).rejects.toThrow();
    expect(await readSuiteCommand("save", "canvas")).toBeNull();
    await expect(
        submitSuiteCommand("save", "canvas", { shot: "other" }, async () => {
            throw new ApiError("source denied", { status: 404, reason: "suite_source_unavailable" });
        }),
    ).rejects.toThrow();
    expect(await readSuiteCommand("save", "canvas")).toEqual({ shot: "other" });
});
