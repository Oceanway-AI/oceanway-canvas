import { expect, test } from "bun:test";
import { Window } from "happy-dom";
Object.defineProperty(globalThis, "window", { value: new Window({ url: "https://test.example/studio" }), configurable: true });
const saved = new Map<string, unknown>();
let afterWrite: (() => void) | undefined;
const lf = (await import("localforage")).default;
lf.createInstance = () =>
    ({
        getItem: async (k: string) => structuredClone(saved.get(k) ?? null),
        setItem: async (k: string, v: unknown) => {
            saved.set(k, structuredClone(v));
            afterWrite?.();
            return v;
        },
        removeItem: async (k: string) => {
            saved.delete(k);
        },
        iterate: async () => {},
    }) as LocalForage;
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { bindSuiteSourceContext } = await import("@/services/suite-source-context");
const { submitDramaWorkspaceCommand, recoverDramaWorkspaceCommand } = await import("@/services/drama-workspace-command");
const { submitDramaEdit, recoverDramaEdit } = await import("@/services/drama-edit-command");
const { apiClient } = await import("@/services/api/request");
const source = { ref: { ownerProduct: "drama", projectId: "film", workspaceId: "space_101" }, sourceUrl: "https://test.example/drama/projects/film", slots: [], title: "film", revision: 1, actions: ["project:read"], truncated: false } as const;
setActiveUserScope("101");
useUserStore.setState({ features: { dramaEditor: { commandOperations: ["episode.delete", "episode.edit"] } } as never });
for (const kind of ["workspace", "edit"] as const)
    test(`${kind}: navigation during persistence never retargets a pending source command`, async () => {
        saved.clear();
        let calls = 0;
        apiClient.defaults.adapter = async (config) => {
            calls++;
            return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { command: { state: "applied" }, state: "applied" } } };
        };
        const unbind = bindSuiteSourceContext("canonical", source as never);
        afterWrite = unbind;
        const work =
            kind === "workspace"
                ? submitDramaWorkspaceCommand("film", { operation: "episode.delete", id: "ep", input: { expectedRevision: 1 } as never })
                : submitDramaEdit("film", { operation: "episode.edit", id: "ep", input: { title: "fixed", expectedRevision: 1 } });
        await expect(work).rejects.toThrow();
        expect(calls).toBe(0);
        afterWrite = undefined;
        const record = [...saved.values()][0];
        expect(record).toBeTruthy();
        const other = bindSuiteSourceContext("another-canvas", source as never);
        await expect(kind === "workspace" ? recoverDramaWorkspaceCommand(record as never, true) : recoverDramaEdit(record as never, true)).rejects.toThrow();
        expect(calls).toBe(0);
        other();
        const original = bindSuiteSourceContext("canonical", source as never);
        await (kind === "workspace" ? recoverDramaWorkspaceCommand(record as never, true) : recoverDramaEdit(record as never, true));
        expect(calls).toBe(1);
        original();
    });
