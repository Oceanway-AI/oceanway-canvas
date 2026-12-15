import { describe, expect, test } from "bun:test";
import { applyRecreationTemplate, changeRecreationMode, missingRecreationMentions, newRecreationDraft, reorderRecreationImages, reviseRecreationDraft, serializeRecreationDraft } from "../src/lib/viral-recreation/draft";
import type { RecreationTemplate } from "../src/services/api/viral-recreations";

describe("复刻草稿和提交意图", () => {
    test("云端调整 JSON 字段顺序和保存版本不产生草稿冲突或新提交", () => {
        const local = newRecreationDraft("video-model");
        local.input.template = { id: "stadium", version: "v1" };
        local.input.parameters = { "/resolution": "720p", "/duration": 5 };
        local.modes.object_swap = { prompt: "只替换人物", promptEnabled: true };
        local.draftRevision = 15;
        const cloud = structuredClone(local);
        cloud.input = Object.fromEntries(Object.entries(cloud.input).reverse()) as typeof cloud.input;
        cloud.input.parameters = { "/duration": 5, "/resolution": "720p" };
        cloud.modes.object_swap = { promptEnabled: true, prompt: "只替换人物" };
        cloud.draftRevision = 16;
        expect(serializeRecreationDraft(local)).toBe(serializeRecreationDraft(cloud));
        expect(reviseRecreationDraft(local, cloud).input.commandId).toBe(local.input.commandId);
        cloud.input.parameters["/duration"] = 8;
        expect(serializeRecreationDraft(local)).not.toBe(serializeRecreationDraft(cloud));
        expect(reviseRecreationDraft(local, cloud).input.commandId).not.toBe(local.input.commandId);
    });

    test("空的云端命令在首次编辑时获得稳定标识", () => {
        const draft = newRecreationDraft("video-model");
        draft.input.commandId = "";
        const revised = reviseRecreationDraft(draft, draft);
        expect(revised.input.commandId).toMatch(/^[a-f0-9-]{36}$/);
        expect(reviseRecreationDraft(revised, revised)).toBe(revised);
    });

    test("编辑和撤销产生新意图，切换视图保留原提交标识", () => {
        const first = newRecreationDraft("video-model");
        const snapshot = structuredClone(first);
        const edited = reviseRecreationDraft(first, { ...first, input: { ...first.input, prompt: "两个人一起跳舞", promptEnabled: true } });
        expect(edited.input.commandId).not.toBe(first.input.commandId);
        const tab = reviseRecreationDraft(edited, { ...edited, activeTab: "runs", draftRevision: 2 });
        expect(tab.input.commandId).toBe(edited.input.commandId);
        const undo = reviseRecreationDraft(edited, first);
        expect(undo.input.commandId).not.toBe(first.input.commandId);
        expect(first).toEqual(snapshot);
    });

    test("两种模式各自保留 Prompt 和动作迁移风格", () => {
        const draft = newRecreationDraft();
        draft.input.style = { id: "animated", version: "v1" };
        draft.input.prompt = "动作说明";
        draft.input.promptEnabled = true;
        const swap = changeRecreationMode(draft, "object_swap");
        expect(swap.input.style).toBeUndefined();
        swap.input.prompt = "只替换汽车";
        swap.input.promptEnabled = true;
        const motion = changeRecreationMode(swap, "motion_transfer");
        expect(motion.input.prompt).toBe("动作说明");
        expect(motion.input.style).toEqual(draft.input.style);
        expect(changeRecreationMode(motion, "object_swap").input.prompt).toBe("只替换汽车");
    });

    test("重排不改变 Prompt 的素材身份，移除后准确报告失去的引用", () => {
        const { input } = newRecreationDraft();
        input.referenceImages = ["one", "two"].map((id, order) => ({ resourceId: id, assetId: id, versionId: "v1", order, refId: id, role: "person" }));
        input.promptEnabled = true;
        input.prompt = "@{one} 跟随 @{video}，@{two} 站在右边";
        const reordered = reorderRecreationImages(input, 0, 1);
        expect(reordered.referenceImages.map((image) => [image.refId, image.order])).toEqual([
            ["two", 0],
            ["one", 1],
        ]);
        expect(missingRecreationMentions(reordered)).toEqual([]);
        expect(missingRecreationMentions({ ...reordered, referenceImages: reordered.referenceImages.slice(1) })).toEqual(["two"]);
        expect(input.referenceImages[0].refId).toBe("one");
    });

    test("使用模板保留用户型号，应用完整参考图与参数", () => {
        const draft = newRecreationDraft("my-selected-model");
        const template = {
            id: "dance",
            version: "v1",
            mode: "motion_transfer",
            prompt: "使用 @{image-1}",
            video: { resourceId: "video", assetId: "video-a", versionId: "video-v", durationMs: 5000 },
            images: [{ resourceId: "person", assetId: "person-a", versionId: "person-v" }],
        } as RecreationTemplate;
        const applied = applyRecreationTemplate(draft, template, { "/duration": 5, "/size": { width: 720, height: 1280 } });
        expect(applied.input.model).toBe("my-selected-model");
        expect(applied.input.referenceImages[0].refId).toBe("image-1");
        expect(applied.input.referenceImages[0].role).toBe("reference_image");
        expect(applied.input.referenceVideo.trimEndMs).toBe(5000);
        expect(applied.input.parameters["/size"]).toEqual({ width: 720, height: 1280 });
    });
});
