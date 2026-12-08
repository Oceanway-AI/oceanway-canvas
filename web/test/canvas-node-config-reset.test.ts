import { describe, expect, test } from "bun:test";
import { applyNodeConfigPatch } from "../src/lib/canvas/canvas-project-domain";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";
import { buildCanvasOperations } from "@/services/user-data-sync";
import { canvasModelDraft } from "@/lib/canvas/canvas-model-parameter-drafts";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

function imageNode(metadata: Record<string, unknown> = {}): CanvasNodeData {
    return {
        id: "image-1",
        type: CanvasNodeType.Image,
        title: "图片",
        position: { x: 0, y: 0 },
        width: 400,
        height: 400,
        metadata: metadata as CanvasNodeData["metadata"],
    };
}

describe("applyNodeConfigPatch 模型切换清理生成参数", () => {
    test("Wan dotted model IDs retain 10-second drafts through real operation generation and server path semantics", () => {
        const modelA = "oceanway-platform::wan-3.0-ch03";
        const modelB = "oceanway-platform::wan-3.0-ch01";
        let remote = imageNode({ model: modelA, nativeParameters: '{"/duration":10}', modelParameterDrafts: {} });
        const sync = (next: CanvasNodeData) => {
            const before = { id: "canvas", nodes: [remote], connections: [] } as unknown as CanvasProject;
            const after = { ...before, nodes: [next] };
            for (const op of buildCanvasOperations(before, after)) {
                if (op.type !== "patch_node") throw new Error("expected node patch");
                for (const [path, value] of Object.entries(JSON.parse(JSON.stringify(op.patch)))) {
                    const parts = path.split(".");
                    let target = remote as unknown as Record<string, unknown>;
                    for (const part of parts.slice(0, -1)) {
                        if (!target[part] || typeof target[part] !== "object") target[part] = {};
                        target = target[part] as Record<string, unknown>;
                    }
                    if (value === null) delete target[parts.at(-1)!];
                    else target[parts.at(-1)!] = value;
                }
            }
            remote = JSON.parse(JSON.stringify(remote));
            return remote;
        };
        let node = sync(applyNodeConfigPatch(remote, { model: modelB }));
        node = sync(applyNodeConfigPatch(node, { nativeParameters: '{"/duration":5}' }));
        node = sync(applyNodeConfigPatch(node, { model: modelA }));
        expect(node.metadata?.nativeParameters).toBe('{"/duration":10}');
        expect(canvasModelDraft(node.metadata?.modelParameterDrafts, modelB)?.nativeParameters).toBe('{"/duration":5}');
        expect(Object.keys(node.metadata?.modelParameterDrafts || {}).every((key) => !key.includes("."))).toBe(true);
    });

    test("already split stored Wan draft keys remain recoverable", () => {
        const stored = { "oceanway-platform::wan-3": { "0-ch03": { nativeParameters: '{"/duration":10}', nativeVariantId: "wan-variant" } } };
        const node = imageNode({ model: "oceanway-platform::wan-3.0-ch01", nativeParameters: '{"/duration":5}', modelParameterDrafts: stored });
        const next = applyNodeConfigPatch(node, { model: "oceanway-platform::wan-3.0-ch03" });
        expect(next.metadata?.nativeParameters).toBe('{"/duration":10}');
        expect(next.metadata?.nativeVariantId).toBe("wan-variant");
    });
    test("Platform A to B to A restores each exact model draft and keeps prompt and bound media", () => {
        const modelA = "oceanway-platform::video-a";
        const modelB = "oceanway-platform::video-b";
        let node = imageNode({ model: modelA, nativeParameters: '{"/duration":10,"/resolution":"1080p"}', nativeVariantId: "a", composerContent: "保持镜头与素材", videoStartFrameNodeId: "first", videoEndFrameNodeId: "last" });
        node = applyNodeConfigPatch(node, { model: modelB });
        expect(node.metadata?.nativeParameters).toBeUndefined();
        expect(node.metadata?.videoStartFrameNodeId).toBe("first");
        node = applyNodeConfigPatch(node, { nativeParameters: '{"/seconds":6}', nativeVariantId: "b" });
        node = applyNodeConfigPatch(node, { model: modelA });
        expect(node.metadata?.nativeParameters).toBe('{"/duration":10,"/resolution":"1080p"}');
        expect(node.metadata?.nativeVariantId).toBe("a");
        expect(node.metadata?.composerContent).toBe("保持镜头与素材");
        expect(node.metadata?.videoEndFrameNodeId).toBe("last");
        const restored = JSON.parse(JSON.stringify(node)) as CanvasNodeData;
        const next = applyNodeConfigPatch(restored, { model: modelB });
        expect(next.metadata?.nativeParameters).toBe('{"/seconds":6}');
        expect(next.metadata?.nativeVariantId).toBe("b");
    });

    test("Platform model restoration never overrides a same-action explicit parameter", () => {
        let node = imageNode({ model: "oceanway-platform::a", nativeParameters: '{"/n":2}' });
        node = applyNodeConfigPatch(node, { model: "oceanway-platform::b" });
        node = applyNodeConfigPatch(node, { model: "oceanway-platform::a", nativeParameters: '{"/n":3}' });
        expect(node.metadata?.nativeParameters).toBe('{"/n":3}');
    });
    test("切换模型标识时清理旧模型的能力档位参数，回落全局配置", () => {
        const node = imageNode({
            model: "default::gpt-image-2",
            size: "1:1",
            quality: "high",
            count: 2,
            transparentBackground: "true",
        });
        const next = applyNodeConfigPatch(node, { model: "default::grok-imagine-video" });
        expect(next.metadata?.model).toBe("default::grok-imagine-video");
        expect(next.metadata?.size).toBeUndefined();
        expect(next.metadata?.quality).toBeUndefined();
        expect(next.metadata?.count).toBeUndefined();
        expect(next.metadata?.transparentBackground).toBeUndefined();
    });

    test("视频参数随模型切换一并清理", () => {
        const node = imageNode({
            model: "default::seedance-video",
            seconds: "10",
            vquality: "1080p",
            generateAudio: "true",
            watermark: "false",
        });
        const next = applyNodeConfigPatch(node, { model: "default::veo-3" });
        expect(next.metadata?.seconds).toBeUndefined();
        expect(next.metadata?.vquality).toBeUndefined();
        expect(next.metadata?.generateAudio).toBeUndefined();
        expect(next.metadata?.watermark).toBeUndefined();
    });

    test("音频参数随模型切换一并清理", () => {
        const node = imageNode({
            model: "default::tts-1",
            audioVoice: "alloy",
            audioFormat: "mp3",
            audioSpeed: "1.25",
            audioInstructions: "温暖、自然",
        });
        const next = applyNodeConfigPatch(node, { model: "default::gpt-4o-mini-tts" });
        expect(next.metadata?.audioVoice).toBeUndefined();
        expect(next.metadata?.audioFormat).toBeUndefined();
        expect(next.metadata?.audioSpeed).toBeUndefined();
        expect(next.metadata?.audioInstructions).toBeUndefined();
    });

    test("同一模型标识的参数调整不受影响", () => {
        const node = imageNode({ model: "default::gpt-image-2", size: "1:1", quality: "high" });
        const next = applyNodeConfigPatch(node, { model: "default::gpt-image-2", quality: "medium" });
        expect(next.metadata?.model).toBe("default::gpt-image-2");
        expect(next.metadata?.quality).toBe("medium");
        expect(next.metadata?.size).toBe("1:1");
    });

    test("非模型 patch（仅调整参数）不触发清理", () => {
        const node = imageNode({ model: "default::gpt-image-2", size: "1:1" });
        const next = applyNodeConfigPatch(node, { size: "16:9" });
        expect(next.metadata?.size).toBe("16:9");
        expect(next.metadata?.model).toBe("default::gpt-image-2");
    });

    test("模型切换时同批显式参数仍优先于清理", () => {
        const node = imageNode({ model: "default::gpt-image-2", size: "1:1", quality: "high" });
        const next = applyNodeConfigPatch(node, { model: "default::grok-imagine-video", size: "16:9" });
        expect(next.metadata?.model).toBe("default::grok-imagine-video");
        expect(next.metadata?.size).toBe("16:9");
        expect(next.metadata?.quality).toBeUndefined();
    });

    test("内容型字段不随模型切换清理", () => {
        const node = imageNode({ model: "default::gpt-image-2", prompt: "一只猫", composerContent: "生成一只猫" });
        const next = applyNodeConfigPatch(node, { model: "default::grok-imagine-video" });
        expect(next.metadata?.prompt).toBe("一只猫");
        expect(next.metadata?.composerContent).toBe("生成一只猫");
    });
});
