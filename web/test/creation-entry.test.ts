import { expect, test } from "bun:test";
import { creationEntry, rememberCreationModelDraft } from "@/pages/create/creation-conversations";
import type { CreationConversation } from "@/pages/create/creation-types";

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

test("each task keeps image and video parameter drafts by exact model without sharing schemas", () => {
    let task: CreationConversation = { id: "draft", title: "Draft", updatedAt: "now", messages: [] };
    task = rememberCreationModelDraft(task, "image", "a", { nativeParameters: '{"/size":"1024x1024","/n":2}' });
    task = rememberCreationModelDraft(task, "video", "a", { nativeParameters: '{"/duration":10}' });
    task = rememberCreationModelDraft(task, "video", "b", { nativeParameters: '{"/seconds":6}' });
    expect(task.modelDrafts?.image?.a.nativeParameters).toBe('{"/size":"1024x1024","/n":2}');
    expect(task.modelDrafts?.video?.a.nativeParameters).toBe('{"/duration":10}');
    expect(task.modelDrafts?.video?.b.nativeParameters).toBe('{"/seconds":6}');
    expect(creationEntry([task], "draft", { ...task, id: "new", modelDrafts: undefined }).active.modelDrafts).toEqual(task.modelDrafts);
    expect(creationEntry([task], null, { ...task, id: "new", modelDrafts: undefined }).active.modelDrafts).toBeUndefined();
});
