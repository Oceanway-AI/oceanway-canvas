import { describe, expect, test } from "bun:test";

import { buildImageToPrevisAgentPrompt, buildImageToPrevisDisplayText, imageInspectionUnavailableReason, modelSupportsImageInspection, selectImageInspectionModel } from "@/lib/canvas/image-to-previs-agent";
import type { AiConfig } from "@/stores/use-config-store";

describe("image to previs Agent prompt", () => {
    test("Platform vision requires a published detail declaration, not a model name or tag", () => {
        const detail = {
            model: "gpt-vision",
            capability: "text",
            platform: { state: "detail", content: { tags: ["多模态"] } },
            capabilityConfig: { version: 1, text: { references: { maxImages: 4, maxImageBytes: 1024 } } },
        };
        const config = { channels: [{ id: "platform", scope: "system", models: ["gpt-vision"], modelDetails: [detail] }] } as unknown as AiConfig;
        expect(modelSupportsImageInspection(config, "platform::gpt-vision")).toBe(false);
        expect(imageInspectionUnavailableReason(config, "platform::gpt-vision")).toContain("支持图片输入，平台尚未配置输入限额");
        expect(imageInspectionUnavailableReason(config, "platform::gpt-vision")).not.toContain("模型能力设置");
        Object.assign(detail.platform.content, { text_capability: { max_images: 4, max_image_bytes: 1024 } });
        expect(modelSupportsImageInspection(config, "platform::gpt-vision")).toBe(true);
        detail.platform.state = "summary";
        expect(modelSupportsImageInspection(config, "platform::gpt-vision")).toBe(false);
        expect(imageInspectionUnavailableReason(config, "platform::gpt-vision")).toContain("正在读取");
        detail.platform.state = "detail";
        detail.capabilityConfig.text.references.maxImages = 0;
        expect(modelSupportsImageInspection(config, "platform::gpt-vision")).toBe(false);
        expect(imageInspectionUnavailableReason(config, "platform::gpt-vision")).toContain("未开放");
    });
    test("requires visual inspection and editable semantic objects", () => {
        const prompt = buildImageToPrevisAgentPrompt({
            id: "image-ref",
            nodeId: "image-node-1",
            kind: "image",
            label: "场景图",
            title: "场景图",
            active: true,
            mentionToken: "@[node:image-node-1]",
        });

        expect(prompt).toContain("@[node:image-node-1]");
        expect(prompt).toContain("canvas_inspect_image");
        expect(prompt).toContain("不要改用 image_text_detect");
        expect(prompt).toContain("previs_scene_create");
        expect(prompt).toContain("previs_scene_read");
        expect(prompt).toContain("previs_apply_patch");
        expect(prompt).toContain("actor");
        expect(prompt).toContain("不要把原图作为 billboard");
        expect(prompt).toContain("普通图片中的人物不是角色卡");
        expect(prompt).toContain("禁止传 characterName");
        expect(prompt).not.toContain("createPrevisBillboard");
        expect(buildImageToPrevisDisplayText()).toBe("根据此图生成 3D 预演台");
    });

    test("routes the image workflow to a configured vision-capable text model", () => {
        const config = {
            channels: [
                {
                    id: "plain",
                    scope: "system",
                    models: ["plain-text"],
                    modelDetails: [
                        {
                            model: "plain-text",
                            capability: "text",
                            protocol: "chat-completion",

                            capabilityConfig: { version: 1, text: { contextWindowTokens: 128000, maxOutputTokens: 16384, references: { promptMaxChars: 32000, maxImages: 0, maxImageBytes: 0, maxVideos: 0, maxVideoBytes: 0 } } },
                        },
                    ],
                },
                {
                    id: "vision",
                    scope: "system",
                    models: ["vision-text"],
                    modelDetails: [
                        {
                            model: "vision-text",
                            capability: "text",
                            protocol: "chat-completion",

                            capabilityConfig: { version: 1, text: { contextWindowTokens: 128000, maxOutputTokens: 16384, references: { promptMaxChars: 32000, maxImages: 3, maxImageBytes: 30 * 1024 * 1024, maxVideos: 0, maxVideoBytes: 0 } } },
                        },
                    ],
                },
            ],
        } as AiConfig;

        expect(modelSupportsImageInspection(config, "plain::plain-text")).toBe(false);
        expect(selectImageInspectionModel(config, "plain::plain-text")).toBe("vision::vision-text");
        expect(selectImageInspectionModel(config, "vision::vision-text")).toBe("vision::vision-text");
    });

    test("does not route the cloud Agent through a browser-only custom channel", () => {
        const config = {
            channels: [
                {
                    id: "custom",
                    scope: "user",
                    models: ["custom-vision"],
                    modelDetails: [
                        {
                            model: "custom-vision",
                            capability: "text",
                            protocol: "chat-completion",

                            capabilityConfig: { version: 1, text: { contextWindowTokens: 128000, maxOutputTokens: 16384, references: { promptMaxChars: 32000, maxImages: 3, maxImageBytes: 30 * 1024 * 1024, maxVideos: 0, maxVideoBytes: 0 } } },
                        },
                    ],
                },
                {
                    id: "managed",
                    scope: "system",
                    models: ["managed-vision"],
                    modelDetails: [
                        {
                            model: "managed-vision",
                            capability: "text",
                            protocol: "chat-completion",

                            capabilityConfig: { version: 1, text: { contextWindowTokens: 128000, maxOutputTokens: 16384, references: { promptMaxChars: 32000, maxImages: 3, maxImageBytes: 30 * 1024 * 1024, maxVideos: 0, maxVideoBytes: 0 } } },
                        },
                    ],
                },
            ],
        } as unknown as AiConfig;

        expect(selectImageInspectionModel(config, "custom::custom-vision")).toBe("managed::managed-vision");
    });
});
