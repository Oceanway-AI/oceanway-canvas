import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import type { DramaCast, DramaSegmentReference } from "@/services/api/drama";

export const DRAMA_IMAGE_REFERENCE_TOKEN = /(?:@?参考图|@图片)\s*(\d+)/g;

export type DramaPromptReference = CanvasResourceReference & { textOnly?: boolean };

export const DRAMA_ASSET_KIND_LABEL = {
    character: "角色",
    scene: "环境",
    prop: "道具",
    image: "素材",
} as const;

/** 展示名称与模型参考图编号分开，改名不会改变提示词的序列化协议。 */
export function buildDramaPromptReferences(references: DramaSegmentReference[], castById: Map<string, DramaCast>, options: { attachmentsOnly?: boolean } = {}): DramaPromptReference[] {
    const names = references.map((reference) => {
        const cast = castById.get(reference.castId);
        return cast ? `${cast.name}${cast.lookName ? ` · ${cast.lookName}` : ""}` : reference.name;
    });
    return references.flatMap((reference, index) => {
        const identity = reference.castId || reference.resourceId;
        if (!identity) return [];
        const resourceId = reference.resourceId || castById.get(reference.castId)?.imageResourceId;
        const name = names[index].trim();
        if (options.attachmentsOnly && (!name || /[\r\n\u0000-\u001f]/.test(name) || /^@?(?:参考图|图片)\s*\d+$/.test(name))) return [];
        const kindLabel = DRAMA_ASSET_KIND_LABEL[reference.kind];
        return [
            {
                id: `drama-ref:${identity}`,
                nodeId: "",
                kind: "image" as const,
                label: options.attachmentsOnly ? name : reference.label,
                displayLabel: options.attachmentsOnly ? name : `${reference.label} · ${name}`,
                title: `${name} · ${kindLabel}${options.attachmentsOnly ? "" : ` · ${reference.label}`}${reference.sent ? "" : "（未附图）"}`,
                storageKey: resourceId ? `resource:${resourceId}` : undefined,
                mentionToken: options.attachmentsOnly ? name : reference.label,
                textOnly: !reference.sent,
                assetKind: reference.kind,
                assetKindLabel: kindLabel,
                active: true,
            },
        ];
    });
}
