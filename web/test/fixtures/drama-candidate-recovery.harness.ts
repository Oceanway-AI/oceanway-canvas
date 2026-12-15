import { afterEach, expect, spyOn, mock, test } from "bun:test";
import { Window } from "happy-dom";
const dom = new Window({ url: "http://localhost" });
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
const data = new Map<string, unknown>();
let failStorage = false;
let failRead = false;
let afterStorageWrite: (() => void) | undefined;
const localforage = (await import("localforage")).default;
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => {
            if (failRead) throw new Error("read failed");
            return data.get(key) ?? null;
        },
        setItem: async (key: string, value: unknown) => {
            if (failStorage) throw new Error("quota");
            data.set(key, value);
            await Promise.resolve();
            afterStorageWrite?.();
            return value;
        },
        removeItem: async (key: string) => {
            data.delete(key);
        },
        iterate: async (callback: (value: unknown, key: string) => void) => {
            for (const [key, value] of data) callback(value, key);
        },
    }) as LocalForage;
const { captureUserSession, setActiveUserScope } = await import("../../src/lib/user-scope");
const api = await import("../../src/services/api/drama");
const svc = await import("../../src/services/drama-prompt-rewrite");
const creation = await import("../../src/services/drama-creation-command");
const edits = await import("../../src/services/drama-edit-command");
const assets = await import("../../src/services/drama-asset-edit");
const workspace = await import("../../src/services/drama-workspace-command");
const videoRecovery = await import("../../src/services/drama-video-reprocess");
const { ApiError } = await import("../../src/services/api/request");
const { useUserStore } = await import("../../src/stores/use-user-store");
const segment = { id: "seg1", index: 2, revision: 3 } as api.DramaSegment;
function fixture() {
    useUserStore.setState({
        workspaceContext: { userId: "alice", workspaceId: "personal", workspaceKind: "personal", workspaceName: "", membershipGeneration: 1, supported: true },
        features: {
            ...useUserStore.getState().features,
            dramaEditor: {
                ...useUserStore.getState().features.dramaEditor!,
                commandOperations: ["segment.edit", "shot.edit", "chapter.edit", "episode.edit", "cast.edit", "settings.edit", "cast.look.create", "cast.look.edit", "cast.voice.set", "cast.voice.clear", "cast.image.set"],
                previewOperations: [],
            },
        },
    });
    setActiveUserScope("alice");
    const session = captureUserSession();
    const key = svc.dramaPromptCandidateKey(session, "personal", "p", "seg1")!;
    const record = svc.createDramaPromptCandidate({ projectId: "p", episodeId: "e", segment, prompt: "原正文", instruction: "改为对峙", model: { modelKey: "text" }, source: "source" });
    return { session, key, record, signal: new AbortController().signal };
}
afterEach(() => {
    mock.restore();
    data.clear();
    failStorage = false;
    failRead = false;
    afterStorageWrite = undefined;
    useUserStore.setState({ platformIdentity: false });
});
test("intent is stored before submission; accepted job survives reopening", async () => {
    const { session, key, record, signal } = fixture();
    const send = spyOn(api, "requestDramaPromptCandidate").mockImplementation(async (_p, _e, _i, input) => {
        expect(data.get(key)).toEqual(record);
        expect(input.commandId).toBe(record.input.commandId);
        return { jobId: "job1", command: { state: "accepted" } as api.DramaCommandReceipt };
    });
    await svc.submitDramaPromptCandidate(key, session, record, signal);
    expect((await svc.readDramaPromptCandidate(key, session))?.jobId).toBe("job1");
    expect(send).toHaveBeenCalledTimes(1);
});
test("unknown response preserves the same command, recovery only reads its receipt", async () => {
    const { session, key, record, signal } = fixture();
    const send = spyOn(api, "requestDramaPromptCandidate").mockRejectedValue(new Error("network unknown"));
    await expect(svc.submitDramaPromptCandidate(key, session, record, signal)).rejects.toThrow("network unknown");
    const saved = await svc.readDramaPromptCandidate(key, session);
    expect(saved?.input.commandId).toBe(record.input.commandId);
    const query = spyOn(api, "getDramaCommand").mockResolvedValue({ state: "accepted", result: { jobId: "original-job" } } as api.DramaCommandReceipt);
    const recovered = await svc.recoverDramaPromptCandidate(key, session, saved!, signal);
    expect(recovered.jobId).toBe("original-job");
    expect(send).toHaveBeenCalledTimes(1);
    expect(query).toHaveBeenCalledWith(record.input.commandId, "p", signal);
});
test("storage failure prevents a billable submission", async () => {
    const { session, key, record, signal } = fixture();
    failStorage = true;
    const send = spyOn(api, "requestDramaPromptCandidate");
    await expect(svc.submitDramaPromptCandidate(key, session, record, signal)).rejects.toThrow("quota");
    expect(send).not.toHaveBeenCalled();
});
test("account switching rejects old recovery and new account gets another key", async () => {
    const { session, key, record, signal } = fixture();
    setActiveUserScope("bob");
    expect(svc.dramaPromptCandidateKey(captureUserSession(), "personal", "p", "seg1")).not.toBe(key);
    const send = spyOn(api, "getDramaCommand");
    await expect(svc.recoverDramaPromptCandidate(key, session, record, signal)).rejects.toThrow("账号已切换");
    expect(send).not.toHaveBeenCalled();
});
test("new draft command is persisted before request and unknown create recovers without project ID", async () => {
    const { session, signal } = fixture();
    const key = creation.dramaCreationCommandKey(session, "personal", "")!;
    const record = creation.makeDramaCreationCommand("", "personal", {
        commandId: "draft-cmd",
        name: "合成草稿",
        chapters: [{ title: "一", text: "正文" }],
        settings: {},
        budgetMicrocredits: 1,
        start: false,
        sourceFormat: "script",
        episodeMode: "chapter",
    });
    const send = spyOn(api, "createDrama").mockImplementation(async (input, contract) => {
        expect(data.get(key)).toEqual(record);
        expect(contract).toBe(true);
        expect(input.commandId).toBe("draft-cmd");
        throw new Error("unknown");
    });
    await expect(creation.submitDramaCreationCommand(key, session, record)).rejects.toThrow("unknown");
    expect(await creation.readDramaCreationCommand(key, session, "personal")).toEqual(record);
    const query = spyOn(api, "getDramaCommand").mockResolvedValue({ commandId: "draft-cmd", operation: "draft.create", workspaceId: "personal", state: "applied", projectId: "created-project" } as api.DramaCommandReceipt);
    const summary = { project: { id: "created-project" } } as api.DramaSummary;
    spyOn(api, "getDrama").mockResolvedValue(summary);
    expect((await creation.recoverDramaCreationCommand(key, session, record, signal)).summary).toBe(summary);
    expect(query).toHaveBeenCalledWith("draft-cmd", undefined, signal);
    expect(send).toHaveBeenCalledTimes(1);
    expect(await creation.readDramaCreationCommand(key, session, "personal")).toBeNull();
});
test("unknown draft save retains the original body and revision on a mismatched receipt", async () => {
    const { session } = fixture();
    const key = creation.dramaCreationCommandKey(session, "personal", "p")!;
    const record = creation.makeDramaCreationCommand("p", "personal", { commandId: "save-cmd", expectedRevision: 7, name: "合成草稿", chapters: [], settings: {}, budgetMicrocredits: 1, start: false, sourceFormat: "script", episodeMode: "chapter" });
    const send = spyOn(api, "saveDramaDraft")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ project: { id: "p" } } as api.DramaSummary);
    await expect(creation.submitDramaCreationCommand(key, session, record)).rejects.toThrow("unknown");
    const receipt = { commandId: "save-cmd", operation: "draft.save", workspaceId: "personal", state: "applied" };
    const read = spyOn(api, "getDramaCommand")
        .mockResolvedValueOnce({ ...receipt, projectId: "other" } as api.DramaCommandReceipt)
        .mockResolvedValue({ ...receipt, projectId: "p" } as api.DramaCommandReceipt);
    const readProject = spyOn(api, "getDrama").mockResolvedValue({ project: { id: "other" } } as api.DramaSummary);
    expect(await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0, 0] })).toBeNull();
    expect(read).toHaveBeenCalledTimes(2);
    expect(readProject).toHaveBeenCalledTimes(1);
    expect(send).toHaveBeenCalledTimes(1);
    expect(await creation.readDramaCreationCommand(key, session, "personal")).toEqual(record);
});
function creationFixture() {
    const { session } = fixture();
    const key = creation.dramaCreationCommandKey(session, "personal", "")!;
    const record = creation.makeDramaCreationCommand("", "personal", { commandId: "original-start", name: "合成验证", chapters: [], settings: {}, budgetMicrocredits: 10, start: true, sourceFormat: "script", episodeMode: "chapter" });
    data.set(key, record);
    const receipt = { commandId: "original-start", operation: "production.start", workspaceId: "personal" };
    return { session, key, record, receipt };
}
test("creation background recovery is bounded and never replays a missing command", async () => {
    const { session, key, record } = creationFixture();
    const query = spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("missing", { status: 404 }));
    const send = spyOn(api, "createDrama");
    expect(await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0, 0, 0] })).toBeNull();
    expect(query).toHaveBeenCalledTimes(3);
    expect(query.mock.calls.every((call) => call[0] === "original-start")).toBe(true);
    expect(send).not.toHaveBeenCalled();
    expect(data.get(key)).toEqual(record);
});
test("creation recovery silently follows admitting to accepted without another start", async () => {
    const { session, key, record, receipt } = creationFixture();
    const query = spyOn(api, "getDramaCommand")
        .mockResolvedValueOnce({ ...receipt, state: "admitting" } as api.DramaCommandReceipt)
        .mockResolvedValue({ ...receipt, state: "accepted", projectId: "p" } as api.DramaCommandReceipt);
    const summary = { project: { id: "p" } } as api.DramaSummary;
    spyOn(api, "getDrama").mockResolvedValue(summary);
    const send = spyOn(api, "createDrama");
    expect((await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0, 0, 0] }))?.summary).toBe(summary);
    expect(query).toHaveBeenCalledTimes(2);
    expect(send).not.toHaveBeenCalled();
    expect(data.has(key)).toBe(false);
});
test("confirmed creation rejection automatically releases only the matching pending record", async () => {
    const { session, key, record, receipt } = creationFixture();
    spyOn(api, "getDramaCommand").mockResolvedValue({ ...receipt, state: "rejected", result: { message: "作品名称已存在" } } as api.DramaCommandReceipt);
    const result = await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0] });
    expect(result?.receipt.state).toBe("rejected");
    expect(data.has(key)).toBe(false);
});
test("mismatched creation receipt cannot clear a possibly accepted original command", async () => {
    const { session, key, record, receipt } = creationFixture();
    spyOn(api, "getDramaCommand").mockResolvedValue({ ...receipt, commandId: "other", state: "rejected" } as api.DramaCommandReceipt);
    expect(await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0] })).toBeNull();
    expect(data.get(key)).toEqual(record);
});
test("typed persisted creation rejection clears local pending while unproven refusal does not", async () => {
    const { session, key, record } = creationFixture();
    const send = spyOn(api, "createDrama")
        .mockRejectedValueOnce(new ApiError("名称已存在", { status: 409, details: { commandId: "original-start", operation: "production.start", commandState: "rejected", admitted: false } }))
        .mockRejectedValue(new ApiError("unknown", { status: 503 }));
    await expect(creation.submitDramaCreationCommand(key, session, record)).rejects.toThrow("名称已存在");
    expect(data.has(key)).toBe(false);
    await expect(creation.submitDramaCreationCommand(key, session, record)).rejects.toThrow("unknown");
    expect(data.get(key)).toEqual(record);
    expect(send.mock.calls[0][0]).toEqual(send.mock.calls[1][0]);
});
test("creation observation stops after a timed out read and keeps its original command", async () => {
    const { session, key, record } = creationFixture();
    const query = spyOn(api, "getDramaCommand").mockImplementation(() => new Promise(() => {}));
    expect(await creation.observeDramaCreationCommand(key, session, record, { retryDelays: [0, 0], timeoutMs: 1 })).toBeNull();
    expect(query).toHaveBeenCalledTimes(2);
    expect(data.get(key)).toEqual(record);
});
test("switching workspace while persisting an unsent creation removes only that original record", async () => {
    const { session, key, record } = creationFixture();
    const send = spyOn(api, "createDrama");
    afterStorageWrite = () => useUserStore.setState({ workspaceContext: { ...useUserStore.getState().workspaceContext!, workspaceId: "another" } });
    await expect(creation.submitDramaCreationCommand(key, session, record)).rejects.toThrow("付款空间已切换");
    expect(send).not.toHaveBeenCalled();
    expect(data.has(key)).toBe(false);
});
test("unknown edit freezes body and original revision until same-command recovery", async () => {
    fixture();
    const intent = { operation: "segment.edit" as const, episodeId: "e", index: 2, input: { expectedRevision: 3, expectedSegmentId: "seg1", videoPromptOverride: "new" } };
    const send = spyOn(api, "updateDramaSegmentCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, supersededSinceApply: false, segment: { id: "seg1", revision: 4 } } as api.DramaEditCommandResult);
    await expect(edits.submitDramaEdit("p", intent)).rejects.toThrow("unknown");
    const rows = await edits.listPendingDramaEdits("p");
    expect(rows.length).toBe(1);
    await expect(edits.submitDramaEdit("p", { ...intent, input: { ...intent.input, videoPromptOverride: "different" } })).rejects.toThrow("上次保存的结果尚未确认");
    await edits.recoverDramaEdit(rows[0], true);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
});
test("applied edit superseded by another writer is not rebound as the user's saved draft", () => {
    expect(() => edits.requireCurrentEditResult({ command: { state: "applied" }, supersededSinceApply: true, receipt: { revision: 4 }, segment: { revision: 5, videoPrompt: "another writer" } } as api.DramaEditCommandResult)).toThrow("内容随后再次变化");
});
test("reopening an applied edit queries original receipt and replays only that command for current projection", async () => {
    fixture();
    const intent = { operation: "chapter.edit" as const, id: "c", input: { expectedRevision: 3, text: "changed" } };
    const send = spyOn(api, "updateDramaChapterCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, supersededSinceApply: true, chapter: { id: "c", revision: 5 } } as api.DramaEditCommandResult);
    await expect(edits.submitDramaEdit("p", intent)).rejects.toThrow("unknown");
    const [record] = await edits.listPendingDramaEdits("p");
    const query = spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    expect((await edits.recoverDramaEdit(record, false))?.supersededSinceApply).toBe(true);
    expect(query).toHaveBeenCalledWith(record.commandId, "p");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
});
test("all asset and settings controls use durable commands with the original baseline", async () => {
    fixture();
    useUserStore.setState({ platformIdentity: true });
    const cast = { id: "asset", revision: 8 } as api.DramaCast;
    const summary = { project: { id: "p" }, production: { revision: 8 } } as api.DramaSummary;
    const response = { saved: true, command: { state: "applied" }, cast, summary, supersededSinceApply: false } as api.DramaEditCommandResult;
    const wrappers = ["updateDramaCastCommand", "updateDramaSettingsCommand", "addDramaCastLookCommand", "updateDramaCastLookCommand", "setDramaCastVoiceCommand", "clearDramaCastVoiceCommand", "setDramaCastImageCommand"] as const;
    const spies = wrappers.map((name) =>
        spyOn(api, name).mockImplementation(async (...args: unknown[]) => {
            const input = args[name === "updateDramaSettingsCommand" ? 1 : 2] as { commandId: string; expectedRevision?: number; parentRevision?: number };
            const saved = [...data.values()].find((value) => (value as edits.PendingDramaEdit).commandId === input.commandId) as edits.PendingDramaEdit;
            expect(saved.intent.input).toMatchObject({ ...(name === "addDramaCastLookCommand" ? { parentRevision: 7 } : { expectedRevision: 7 }) });
            return response;
        }),
    );
    expect((await assets.updateDramaCast("p", "asset", { appearance: "changed", expectedRevision: 7 })).cast).toBe(cast);
    expect(await assets.updateDramaSettings("p", { settings: {} as api.DramaSettings, expectedRevision: 7 })).toBe(summary);
    expect((await assets.addDramaCastLook("p", "asset", { lookName: "look", appearance: "coat", parentRevision: 7 })).look).toBe(cast);
    expect((await assets.updateDramaCastLook("p", "asset", { lookName: "look", appearance: "coat", expectedRevision: 7 })).look).toBe(cast);
    expect((await assets.setDramaCastVoice("p", "asset", { voiceProfileId: "voice", expectedRevision: 7 })).cast).toBe(cast);
    expect((await assets.clearDramaCastVoice("p", "asset", true, { expectedRevision: 7 })).cast).toBe(cast);
    const image = await assets.setDramaCastImage("p", "asset", "resource", true, { source: "canvas", taskId: "task" }, { expectedRevision: 7 });
    expect(image.cast).toBe(cast);
    expect(image.affectedSegments).toBeUndefined();
    expect(image.unchanged).toBeUndefined();
    for (const spy of spies) expect(spy).toHaveBeenCalledTimes(1);
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
});
test("unknown adopted image retains resource and command, and cannot be replaced by another selection", async () => {
    fixture();
    useUserStore.setState({ platformIdentity: true });
    const send = spyOn(api, "setDramaCastImageCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, cast: { id: "asset", revision: 8 } } as api.DramaEditCommandResult);
    await expect(assets.setDramaCastImage("p", "asset", "original-resource", true, undefined, { expectedRevision: 7 })).rejects.toThrow("unknown");
    await expect(assets.setDramaCastImage("p", "asset", "different-resource", false, undefined, { expectedRevision: 8 })).rejects.toThrow("上次保存的结果尚未确认");
    const [original] = await edits.listPendingDramaEdits("p");
    await edits.recoverDramaEdit(original, true);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1][2]).toMatchObject({ resourceId: "original-resource", restyleSegments: true, expectedRevision: 7 });
});
test("superseded settings and look creation do not bind current revisions to the submitted draft", async () => {
    fixture();
    useUserStore.setState({ platformIdentity: true });
    const result = { command: { state: "applied" }, supersededSinceApply: true, cast: { revision: 10 }, summary: { production: { revision: 10 } } } as api.DramaEditCommandResult;
    spyOn(api, "updateDramaSettingsCommand").mockResolvedValue(result);
    spyOn(api, "addDramaCastLookCommand").mockResolvedValue(result);
    await expect(assets.updateDramaSettings("p", { settings: {} as api.DramaSettings, expectedRevision: 7 })).rejects.toThrow("内容随后再次变化");
    await expect(assets.addDramaCastLook("p", "asset", { lookName: "look", appearance: "coat", parentRevision: 7 })).rejects.toThrow("内容随后再次变化");
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
});
test("only a matching persisted rejection clears an asset edit; missing operation keeps original intent", async () => {
    fixture();
    const intent = { operation: "cast.edit" as const, id: "asset", input: { expectedRevision: 7, name: "changed" } };
    const send = spyOn(api, "updateDramaCastCommand").mockImplementation(async (_project, _id, input) => {
        throw new ApiError("conflict", { status: 409, details: { admitted: false, commandState: "rejected", commandId: input.commandId } });
    });
    await expect(edits.submitDramaEdit("p", intent)).rejects.toThrow("conflict");
    const [record] = await edits.listPendingDramaEdits("p");
    expect(record).toBeDefined();
    send.mockRejectedValue(new ApiError("rejected", { status: 409, details: { admitted: false, commandState: "rejected", commandId: record.commandId, operation: "cast.edit" } }));
    await expect(edits.recoverDramaEdit(record, true)).rejects.toThrow("rejected");
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
});
test("missing asset command capability stays protected without using the legacy route", async () => {
    fixture();
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: [] } } });
    const legacy = spyOn(api, "updateDramaCast");
    const command = spyOn(api, "updateDramaCastCommand");
    await expect(assets.updateDramaCast("p", "asset", { expectedRevision: 7, locked: false })).rejects.toThrow("暂时无法保存此修改");
    expect(legacy).not.toHaveBeenCalled();
    expect(command).not.toHaveBeenCalled();
});
function workspaceFixture() {
    fixture();
    useUserStore.setState({
        platformIdentity: true,
        features: {
            ...useUserStore.getState().features,
            dramaEditor: {
                ...useUserStore.getState().features.dramaEditor!,
                commandOperations: [
                    "episode.create",
                    "episode.delete",
                    "chapters.produce",
                    "shot.insert",
                    "shot.delete",
                    "cast.look.delete",
                    "production.mode",
                    "media.release",
                    "retry_failed",
                    "cast.import",
                    "job.cancel",
                    "bible.regenerate_truncated",
                    "project.delete",
                    "segment.take.restore",
                    "segment.video.adopt",
                    "segment.video.reprocess",
                ],
            },
        },
    });
}
test("workspace command routes persist every operation before the original domain request", async () => {
    workspaceFixture();
    const cases = [
        ["episode.create", "addDramaEpisodeCommand", { title: "new", text: "body", sourceFormat: "script", expectedProductionRevision: 3 }],
        ["episode.delete", "deleteDramaEpisodeCommand", { expectedProductionRevision: 3, expectedRevision: 4, confirm: "第 2 集" }],
        ["chapters.produce", "produceDramaChaptersCommand", { chapterIds: ["c"], expectedProductionRevision: 3, expectedChapters: [{ id: "c", revision: 5 }] }],
        ["shot.insert", "insertDramaShotCommand", { position: "after", expectedEpisodeRevision: 4, expectedSegmentRevision: 5, expectedSegmentId: "s" }],
        ["shot.delete", "deleteDramaShotCommand", { expectedEpisodeRevision: 4, expectedSegmentRevision: 5, expectedSegmentId: "s" }],
        ["cast.look.delete", "deleteDramaCastLookCommand", { expectedRevision: 4, parentRevision: 5, restyleSegments: true }],
        ["production.mode", "setDramaModeCommand", { expectedProductionRevision: 3, mode: "manual" }],
        ["production.mode", "setDramaModeCommand", { expectedProductionRevision: 3, mode: "auto", episodeIds: ["e"], expectedEpisodes: [{ id: "e", revision: 4 }] }],
        ["media.release", "releaseDramaMediaCommand", { previewId: "preview", expectedProductionRevision: 3, target: "episodes", episodeIds: ["e"], expectedEpisodes: [{ id: "e", revision: 4 }], dispatchPolicy: "selected_only" }],
        ["retry_failed", "retryFailedDramaCommand", { previewId: "preview", expectedProductionRevision: 3, scope: "videos", dispatchPolicy: "selected_only" }],
        ["cast.import", "importDramaCastCommand", { sourceProjectId: "source", castIds: ["c"], matchByName: true, replaceExisting: false, expectedProductionRevision: 3 }],
        ["job.cancel", "cancelDramaJobCommand", { expectedProductionRevision: 3, expectedJobStatus: "queued", expectedTaskId: "" }],
        ["bible.regenerate_truncated", "regenerateTruncatedBibleCommand", { expectedProductionRevision: 3, expectedJobId: "bible", expectedTaskId: "original-task", dispatchPolicy: "selected_only" }],
        ["project.delete", "deleteDramaCommand", { expectedProductionRevision: 3 }],
    ] as const;
    for (const [operation, method, input] of cases) {
        const send = spyOn(api, method).mockImplementation(async (...args: unknown[]) => {
            const payload = args.find((arg) => Boolean(arg && typeof arg === "object" && "commandId" in arg)) as { commandId: string };
            const pending = (await workspace.listPendingDramaWorkspaceCommands("p"))[0];
            expect(pending.intent.operation).toBe(operation);
            expect(pending.intent.input).toEqual(input);
            expect(payload.commandId).toBe(pending.commandId);
            const receipt = { state: "applied", commandId: payload.commandId } as api.DramaCommandReceipt;
            return operation.startsWith("production.") || ["media.release", "episode.approve", "retry_failed", "cast.import", "job.cancel", "bible.regenerate_truncated", "project.delete"].includes(operation)
                ? receipt
                : ({ command: receipt, objectId: "original" } as api.DramaStructureCommandResult);
        });
        await workspace.submitDramaWorkspaceCommand("p", { operation, id: "target", input } as never);
        expect(send).toHaveBeenCalledTimes(1);
        expect(await workspace.listPendingDramaWorkspaceCommands("p")).toEqual([]);
        send.mockRestore();
    }
});
test("unknown episode creation recovers its original object and refuses changed text", async () => {
    workspaceFixture();
    const intent = { operation: "episode.create" as const, id: "p", input: { title: "original", text: "original-body", sourceFormat: "script" as const, expectedProductionRevision: 3 } };
    const send = spyOn(api, "addDramaEpisodeCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, objectId: "original-episode" } as api.DramaStructureCommandResult);
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("unknown");
    await expect(workspace.submitDramaWorkspaceCommand("p", { ...intent, input: { ...intent.input, text: "changed" } })).rejects.toThrow("上次操作的结果尚未确认");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    expect(await workspace.recoverDramaWorkspaceCommand(record, false)).toMatchObject({ objectId: "original-episode" });
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
});
test("confirmed delete uses a new command only after matching durable refusal", async () => {
    workspaceFixture();
    const intent = { operation: "episode.delete" as const, id: "e", input: { expectedProductionRevision: 3, expectedRevision: 4 } };
    const send = spyOn(api, "deleteDramaEpisodeCommand")
        .mockImplementationOnce(async (_p, _id, input) => {
            throw new ApiError("请确认", { status: 409, reason: api.DRAMA_ERROR_REASON.episodeConfirmRequired, details: { admitted: false, commandState: "rejected", commandId: input.commandId, operation: "episode.delete", confirmText: "第 2 集" } });
        })
        .mockResolvedValue({ command: { state: "applied" }, deleted: true } as api.DramaStructureCommandResult);
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("请确认");
    expect(await workspace.listPendingDramaWorkspaceCommands("p")).toEqual([]);
    await workspace.submitDramaWorkspaceCommand("p", { ...intent, input: { ...intent.input, confirm: "第 2 集" } });
    expect(send.mock.calls[0][2].commandId).not.toBe(send.mock.calls[1][2].commandId);
    expect(send.mock.calls[1][2]).toMatchObject({ expectedProductionRevision: 3, expectedRevision: 4, confirm: "第 2 集" });
});
test("workspace command storage failures and account changes cannot dispatch", async () => {
    workspaceFixture();
    const send = spyOn(api, "setDramaModeCommand");
    const intent = { operation: "production.mode" as const, id: "p", input: { expectedProductionRevision: 3, mode: "manual" as const } };
    failRead = true;
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("read failed");
    failRead = false;
    failStorage = true;
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("quota");
    expect(send).not.toHaveBeenCalled();
    failStorage = false;
    send.mockRejectedValue(new Error("unknown"));
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("unknown");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    setActiveUserScope("bob");
    await expect(workspace.recoverDramaWorkspaceCommand(record, true)).rejects.toThrow("请切回提交时使用的账号和空间");
    expect(send).toHaveBeenCalledTimes(1);
});
test("unknown cancellation keeps the original job state and task instead of cancelling a replacement", async () => {
    workspaceFixture();
    const intent = { operation: "job.cancel" as const, id: "job", input: { expectedProductionRevision: 3, expectedJobStatus: "running", expectedTaskId: "original-task" } };
    const send = spyOn(api, "cancelDramaJobCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("unknown");
    await expect(workspace.submitDramaWorkspaceCommand("p", { ...intent, input: { ...intent.input, expectedTaskId: "new-task" } })).rejects.toThrow("上次操作的结果尚未确认");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    await workspace.recoverDramaWorkspaceCommand(record, true);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1][2].expectedTaskId).toBe("original-task");
});
test("deleted projects remain recoverable from the scoped project list without fetching the missing object", async () => {
    workspaceFixture();
    const send = spyOn(api, "deleteDramaCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ state: "applied", projectId: "deleted" } as api.DramaCommandReceipt);
    await expect(workspace.submitDramaWorkspaceCommand("deleted", { operation: "project.delete", id: "deleted", input: { expectedProductionRevision: 4 } })).rejects.toThrow("unknown");
    const records = await workspace.listPendingDramaWorkspaceCommands("");
    expect(records.length).toBe(1);
    expect(records[0].projectId).toBe("deleted");
    const getObject = spyOn(api, "getDrama");
    const getCommand = spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied", projectId: "deleted" } as api.DramaCommandReceipt);
    await workspace.recoverDramaWorkspaceCommand(records[0], false);
    expect(getObject).not.toHaveBeenCalled();
    expect(getCommand).toHaveBeenCalledWith(records[0].commandId, "deleted");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(await workspace.listPendingDramaWorkspaceCommands("")).toEqual([]);
});
test("take restore persists selected take and frozen segment identity across unknown replay", async () => {
    workspaceFixture();
    const intent = { operation: "segment.take.restore" as const, id: "segment", episodeId: "episode", index: 1, input: { takeId: "take-2", expectedSegmentId: "segment", expectedRevision: 3, expectedEpisodeRevision: 5 } };
    const send = spyOn(api, "restoreDramaSegmentTakeCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ restored: true, unchanged: false, resourceId: "old-video", segmentId: "segment", command: { state: "applied" } } as api.DramaAdoptionCommandResult);
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("unknown");
    await expect(workspace.submitDramaWorkspaceCommand("p", { ...intent, input: { ...intent.input, takeId: "another-take" } })).rejects.toThrow("上次操作的结果尚未确认");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    await workspace.recoverDramaWorkspaceCommand(record, true);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1].slice(0, 3)).toEqual(["p", "episode", 1]);
});
test("single video adoption retains original resource and selected-only dispatch through recovery", async () => {
    workspaceFixture();
    const intent = {
        operation: "segment.video.adopt" as const,
        id: "segment",
        episodeId: "episode",
        index: 1,
        input: { resourceId: "canvas-result", taskId: "canvas-task", cascade: false, expectedSegmentId: "segment", expectedRevision: 3, expectedEpisodeRevision: 5, dispatchPolicy: "selected_only" as const },
    };
    const send = spyOn(api, "adoptDramaSegmentVideoCommand")
        .mockImplementationOnce(async (_p, _e, _i, input) => {
            expect((await workspace.listPendingDramaWorkspaceCommands("p"))[0].commandId).toBe(input.commandId);
            throw new Error("unknown");
        })
        .mockResolvedValue({ adopted: true, resourceId: "canvas-result", segmentId: "segment", command: { state: "applied" } } as api.DramaAdoptionCommandResult);
    await expect(workspace.submitDramaWorkspaceCommand("p", intent)).rejects.toThrow("unknown");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    await workspace.recoverDramaWorkspaceCommand(record, false);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1][3]).toMatchObject({ resourceId: "canvas-result", dispatchPolicy: "selected_only", cascade: false });
});
function savePreviewFixture() {
    fixture();
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["segment.edit", "shot.edit", "chapter.edit", "cast.edit", "settings.edit"] } } });
}
test("save impact preflight binds the exact five edit DTOs before durable mutation", async () => {
    savePreviewFixture();
    const intents = [
        { operation: "segment.edit", episodeId: "e", index: 1, input: { expectedRevision: 3, expectedSegmentId: "s", videoPromptOverride: "new" } },
        { operation: "shot.edit", id: "shot", input: { dialogue: "new", expectedEpisodeRevision: 4, expectedSegmentId: "s", expectedSegmentRevision: 3 } },
        { operation: "chapter.edit", id: "chapter", input: { text: "new", expectedRevision: 4 } },
        { operation: "cast.edit", id: "cast", input: { appearance: "new", expectedRevision: 5 } },
        { operation: "settings.edit", id: "p", input: { settings: { models: {}, planSkill: { skillId: "mine", path: "chosen.md" } }, expectedRevision: 6 } },
    ];
    const methods = ["updateDramaSegmentCommand", "updateDramaShotCommand", "updateDramaChapterCommand", "updateDramaCastCommand", "updateDramaSettingsCommand"] as const;
    const preview = spyOn(api, "previewDramaSaveImpact").mockImplementation(async (_p, input) => {
        expect(data.size).toBe(0);
        expect(input.dispatchPolicy).toBe("selected_only");
        expect("expectedProductionRevision" in input).toBe(false);
        return { allowed: true, previewId: `preview:${input.operation}`, dependencies: [] } as unknown as api.DramaActionPreview;
    });
    for (let i = 0; i < intents.length; i++) {
        const send = spyOn(api, methods[i]).mockImplementation(async (...args: unknown[]) => {
            const body = args.find((item) => item && typeof item === "object" && "commandId" in item) as { previewId: string };
            expect(body.previewId).toBe(`preview:${intents[i].operation}`);
            expect((await edits.listPendingDramaEdits("p"))[0].previewId).toBe(body.previewId);
            return { command: { state: "applied" }, receipt: {} } as api.DramaEditCommandResult;
        });
        await edits.submitDramaEdit("p", intents[i] as never);
        expect(preview.mock.calls[i][1].input.edit).toEqual({ [intents[i].operation.split(".")[0]]: intents[i].input });
        send.mockRestore();
    }
});
test("external original command archives its first token until caller durably acknowledges", async () => {
    savePreviewFixture();
    const intent = { operation: "cast.edit" as const, id: "cast", input: { appearance: "new", expectedRevision: 3 } };
    const preview = spyOn(api, "previewDramaSaveImpact").mockResolvedValue({ allowed: true, previewId: "first-token", dependencies: [] } as unknown as api.DramaActionPreview);
    const send = spyOn(api, "updateDramaCastCommand").mockResolvedValue({ command: { state: "applied" }, receipt: { objectId: "cast", revision: 4 } } as api.DramaEditCommandResult);
    await edits.submitDramaEdit("p", intent, "zip-stable-command");
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
    preview.mockResolvedValue({ allowed: true, previewId: "must-not-replace", dependencies: [] } as unknown as api.DramaActionPreview);
    await edits.submitDramaEdit("p", intent, "zip-stable-command");
    expect(preview).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    await edits.acknowledgeDramaEdit("p", "zip-stable-command");
    expect(data.size).toBe(0);
});
test("external unknown edit replays original token and cannot be acknowledged early", async () => {
    savePreviewFixture();
    const intent = { operation: "chapter.edit" as const, id: "chapter", input: { text: "new", expectedRevision: 3 } };
    const preview = spyOn(api, "previewDramaSaveImpact").mockResolvedValue({ allowed: true, previewId: "original-token", dependencies: [] } as unknown as api.DramaActionPreview);
    const send = spyOn(api, "updateDramaChapterCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, receipt: {} } as api.DramaEditCommandResult);
    await expect(edits.submitDramaEdit("p", intent, "stable")).rejects.toThrow("unknown");
    await expect(edits.acknowledgeDramaEdit("p", "stable")).rejects.toThrow("保存结果尚未确认");
    await edits.submitDramaEdit("p", intent, "stable");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(preview).toHaveBeenCalledTimes(1);
    await edits.acknowledgeDramaEdit("p", "stable");
    expect(data.size).toBe(0);
});
test("preflight denial is retained as explicit replan state for external command without any save", async () => {
    savePreviewFixture();
    const intent = { operation: "cast.edit" as const, id: "cast", input: { appearance: "new", expectedRevision: 3 } };
    const preview = spyOn(api, "previewDramaSaveImpact").mockResolvedValue({ allowed: false, dependencies: [{ message: "对象已变化" }] } as unknown as api.DramaActionPreview);
    const send = spyOn(api, "updateDramaCastCommand");
    try {
        await edits.submitDramaEdit("p", intent, "rejected-cmd");
        throw new Error("must reject");
    } catch (error) {
        expect((error as ApiError).details).toMatchObject({ commandId: "rejected-cmd", commandState: "rejected", admitted: false, rejectionStage: "preview", canReplan: true });
    }
    await expect(edits.submitDramaEdit("p", intent, "rejected-cmd")).rejects.toThrow("对象已变化");
    expect(preview).toHaveBeenCalledTimes(1);
    expect(send).not.toHaveBeenCalled();
    expect(await edits.listPendingDramaEdits("p")).toEqual([]);
    await edits.acknowledgeDramaEdit("p", "rejected-cmd");
    expect(data.size).toBe(0);
});
test("pre-preview unknown records keep their original body and do not gain a replacement token", async () => {
    fixture();
    const intent = { operation: "segment.edit" as const, episodeId: "e", index: 0, input: { expectedRevision: 3, expectedSegmentId: "s", videoPromptOverride: "new" } };
    const send = spyOn(api, "updateDramaSegmentCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ command: { state: "applied" }, receipt: {} } as api.DramaEditCommandResult);
    await expect(edits.submitDramaEdit("p", intent)).rejects.toThrow("unknown");
    savePreviewFixture();
    const preview = spyOn(api, "previewDramaSaveImpact");
    await edits.submitDramaEdit("p", intent);
    expect(preview).not.toHaveBeenCalled();
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1][3].previewId).toBeUndefined();
});
test("external command archive cannot be acknowledged or reused by a different workspace", async () => {
    savePreviewFixture();
    const intent = { operation: "cast.edit" as const, id: "cast", input: { expectedRevision: 3, appearance: "new" } };
    spyOn(api, "previewDramaSaveImpact").mockResolvedValue({ allowed: true, previewId: "original-token", dependencies: [] } as unknown as api.DramaActionPreview);
    spyOn(api, "updateDramaCastCommand").mockResolvedValue({ command: { state: "applied" }, receipt: {} } as api.DramaEditCommandResult);
    await edits.submitDramaEdit("p", intent, "original-command");
    const before = data.size;
    useUserStore.setState({ workspaceContext: { ...useUserStore.getState().workspaceContext!, workspaceId: "other" } });
    await edits.acknowledgeDramaEdit("p", "original-command");
    expect(data.size).toBe(before);
    useUserStore.setState({ workspaceContext: { ...useUserStore.getState().workspaceContext!, workspaceId: "personal" } });
    await edits.acknowledgeDramaEdit("p", "original-command");
    expect(data.size).toBe(0);
});
function videoRecoveryBasis(withJob = true) {
    const job = { id: "original-job", kind: "segment_video", status: "failed", episodeId: "e", shotId: "original-segment", taskId: "original-task", createdAt: "2026-12-01T00:00:00Z" } as api.DramaJob;
    const segment = { id: "original-segment", index: 1, revision: 3, videoStatus: "failed", videoResourceId: "original-video", videoReprocessable: true, ...(withJob ? { videoJob: job } : {}) } as api.DramaSegment;
    return { productionRevision: 7, segment, detail: { episode: { id: "e", revision: 4 }, segments: [segment], jobs: withJob ? [job] : [] } as unknown as api.DramaEpisodeDetail };
}
test("video postprocessing uses current original job task and all frozen read versions without preview or generation", async () => {
    workspaceFixture();
    const basis = videoRecoveryBasis();
    basis.detail.jobs.push({ ...basis.segment.videoJob!, id: "unrelated-job", shotId: "other-segment", taskId: "other-task", createdAt: "2026-12-02T00:00:00Z" });
    const read = spyOn(api, "getDramaEpisode"),
        preview = spyOn(api, "previewDramaAction"),
        generate = spyOn(api, "generateDramaSegments");
    const send = spyOn(api, "reprocessDramaSegmentVideoCommand").mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    await videoRecovery.reprocessStudioDramaVideo("p", basis);
    expect(send.mock.calls[0].slice(0, 3)).toEqual(["p", "e", 1]);
    expect(send.mock.calls[0][3]).toMatchObject({ expectedProductionRevision: 7, expectedEpisodeRevision: 4, expectedSegmentId: "original-segment", expectedRevision: 3, expectedJobId: "original-job", expectedTaskId: "original-task" });
    expect(read).not.toHaveBeenCalled();
    expect(preview).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
});
test("missing video job reads only the same segment and never adopts a replacement at the old index", async () => {
    workspaceFixture();
    const basis = videoRecoveryBasis(false);
    spyOn(api, "getDramaEpisode").mockResolvedValue({ ...basis.detail, segments: [{ ...basis.segment, id: "replacement" }], jobs: [{ ...videoRecoveryBasis().segment.videoJob!, shotId: "replacement" }] } as api.DramaEpisodeDetail);
    const send = spyOn(api, "reprocessDramaSegmentVideoCommand");
    await expect(videoRecovery.reprocessStudioDramaVideo("p", basis)).rejects.toThrow("原视频或分集已变化");
    expect(send).not.toHaveBeenCalled();
});
test("unknown reprocess restores the same original command and succeeded video task", async () => {
    workspaceFixture();
    const basis = videoRecoveryBasis(false),
        full = videoRecoveryBasis();
    spyOn(api, "getDramaEpisode").mockResolvedValue(full.detail);
    const send = spyOn(api, "reprocessDramaSegmentVideoCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    await expect(videoRecovery.reprocessStudioDramaVideo("p", basis)).rejects.toThrow("unknown");
    const [record] = await workspace.listPendingDramaWorkspaceCommands("p");
    expect(record.intent.operation).toBe("segment.video.reprocess");
    await workspace.recoverDramaWorkspaceCommand(record, true);
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[1][3].expectedTaskId).toBe("original-task");
});
test("workspace change during original job lookup prevents postprocessing submission", async () => {
    workspaceFixture();
    const basis = videoRecoveryBasis(false);
    spyOn(api, "getDramaEpisode").mockImplementation(async () => {
        useUserStore.setState({ workspaceContext: { ...useUserStore.getState().workspaceContext!, workspaceId: "other" } });
        return videoRecoveryBasis().detail;
    });
    const send = spyOn(api, "reprocessDramaSegmentVideoCommand");
    await expect(videoRecovery.reprocessStudioDramaVideo("p", basis)).rejects.toThrow("付款空间已切换");
    expect(send).not.toHaveBeenCalled();
});
