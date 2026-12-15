import { useMemo } from "react";
import { CanvasResourceMentionTextarea } from "@/components/canvas/canvas-resource-mention-textarea";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { resourceFileUrl } from "@/services/api/resources";
import type { RecreationInput, RecreationMedia } from "@/services/api/viral-recreations";

export function ReferencePrompt({ input, video, onChange }: { input: RecreationInput; video?: RecreationMedia; onChange: (value: string) => void }) {
    const references = useMemo<CanvasResourceReference[]>(
        () => [
            ...(input.referenceVideo.resourceId
                ? [{ id: "video", nodeId: "", kind: "video" as const, label: "参考视频", title: "参考视频", active: true, mentionToken: "@{video}", mediaUrl: resourceFileUrl(video?.resourceId ?? input.referenceVideo.resourceId) }]
                : []),
            ...input.referenceImages.map((image, index) => ({
                id: image.refId,
                nodeId: "",
                kind: "image" as const,
                label: `图片${index + 1}`,
                title: `图片${index + 1}`,
                active: true,
                mentionToken: `@{${image.refId}}`,
                previewUrl: resourceFileUrl(image.resourceId),
            })),
        ],
        [input.referenceVideo.resourceId, input.referenceImages, video?.resourceId],
    );

    return (
        <div className="vr-prompt">
            <CanvasResourceMentionTextarea
                aria-label="复刻提示词"
                value={input.prompt}
                references={references}
                onChange={onChange}
                sendOnEnter={false}
                includeAssetLibrary={false}
                className="vr-prompt-editor"
                style={{ color: "var(--foreground)", fontFamily: "var(--font-sans)", fontSize: 13, lineHeight: 1.6 }}
                containerClassName="vr-prompt-container"
                mentionMenuWidth={280}
                mentionMenuLabels={{ connected: "当前参考素材", search: "搜索参考素材" }}
                placeholder={input.mode === "object_swap" ? "描述要替换的对象，输入 @ 选择对应参考图…" : "描述角色、动作和细节，输入 @ 选择参考素材…"}
            />
            <p className="vr-input-help">输入 @ 选择参考视频或图片</p>
        </div>
    );
}
