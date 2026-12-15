import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { ProjectCharacterDetail } from "@/services/api/projects";
import type { NativeAssetEditorAPI } from "@/components/canvas/canvas-character-reference-modal";

const dom = new Window({ url: "https://drama.example.test" });
for (const key of ["document", "navigator", "HTMLElement", "HTMLInputElement", "HTMLTextAreaElement", "HTMLBodyElement", "HTMLHtmlElement", "Element", "Node", "SVGElement", "ShadowRoot", "Event", "MouseEvent", "ResizeObserver"] as const)
    Object.defineProperty(globalThis, key, { configurable: true, value: dom[key] });
Object.assign(globalThis, { window: dom, getComputedStyle: dom.getComputedStyle.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App, ConfigProvider } = await import("antd");
const { CharacterStudio } = await import("@/components/canvas/canvas-character-reference-modal");
const { createCanvasNode } = await import("@/lib/canvas/canvas-project-domain");
const { CanvasNodeType } = await import("@/types/canvas");
const { apiClient } = await import("@/services/api/request");
const previousAdapter = apiClient.defaults.adapter;
let network = 0;
apiClient.defaults.adapter = async () => {
    network++;
    throw new Error("unexpected network request");
};
const flush = () =>
    act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 25));
    });
afterAll(() => {
    apiClient.defaults.adapter = previousAdapter;
    dom.happyDOM.abort();
});

test("segment reference card locates its native source, switches one look and distinguishes known and absent history", async () => {
    const { DramaReferenceCard, DramaReferenceContext, DramaSourceLines } = await import("@/components/canvas/drama-reference-view");
    const { SegmentLookSelect } = await import("@/components/drama/segment-look-select");
    const { TakeReferenceImages } = await import("@/components/drama/take-reference-images");
    const { renderToStaticMarkup } = await import("react-dom/server");
    const base = { id: "base", name: "甲", kind: "character", imageStatus: "failed", position: 1 } as import("@/services/api/drama").DramaCast;
    const look = { ...base, id: "red", parentId: "base", lookName: "红衣" };
    const segment = { id: "s", index: 1, revision: 4, request: { references: [{ label: "参考图1", castId: "base", kind: "character", name: "甲", sent: false }] } } as import("@/services/api/drama").DramaSegment;
    const node = createCanvasNode(CanvasNodeType.Image, { x: 16, y: 0 }),
        source = createCanvasNode(CanvasNodeType.Text, { x: 0, y: 0 });
    const item = { episodeId: "e", episodeNumber: 2, segment, node, source, asset: base, tail: false, reference: segment.request.references[0] };
    const map = {
        references: new Map([[node.id, item]]),
        assets: new Map([
            [base.id, base],
            [look.id, look],
        ]),
        frames: new Map(),
        sources: new Map(),
        videos: new Map(),
        locations: new Map(),
        uses: new Map([[base.id, [item]]]),
    };
    const located: string[][] = [],
        saved: unknown[] = [];
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () =>
            root.render(
                <DramaReferenceContext.Provider value={{ map, locate: (ids) => located.push(ids) }}>
                    <DramaReferenceCard item={item} />
                    <SegmentLookSelect cast={base} items={map.assets} segment={segment} busy={false} onSave={(patch) => saved.push(patch)} />
                </DramaReferenceContext.Provider>,
            ),
        );
        expect(host.textContent).toContain("参考图生成失败");
        await act(async () => host.querySelector("button")!.click());
        expect(located).toEqual([[source.id]]);
        expect(saved).toHaveLength(0);
        const select = host.querySelector("select")!;
        await act(async () => {
            select.value = look.id;
            select.dispatchEvent(new Event("change", { bubbles: true }));
        });
        expect(saved).toEqual([{ referenceCastIds: ["red"], expectedRevision: 4, expectedSegmentId: "s" }]);
        expect(renderToStaticMarkup(<DramaSourceLines map={map} selected={new Set()} />)).not.toContain("<path");
        expect(renderToStaticMarkup(<DramaSourceLines map={map} selected={new Set([source.id])} />)).toContain("<path");
        expect(renderToStaticMarkup(<TakeReferenceImages segment={segment} />)).toContain("参考图记录不完整");
        const take = { version: 1, referenceImages: [{ resourceId: "archived", label: "原参考图" }] } as import("@/services/api/drama").DramaTake;
        const archived = renderToStaticMarkup(<TakeReferenceImages segment={segment} take={take} />);
        expect(archived).toContain("原参考图");
        expect(archived).toContain("本段参考已更新");
        const unordered = renderToStaticMarkup(
            <TakeReferenceImages
                segment={{ ...segment, request: { ...segment.request, references: [{ ...segment.request.references[0]!, sent: true, resourceId: "archived" }], firstFrameResourceId: "tail" } }}
                take={{ ...take, referenceImageOrderUnknown: true, referenceImages: [...take.referenceImages!, { resourceId: "tail", label: "参考图" }] }}
            />,
        );
        expect(unordered).toContain("无法核对原图顺序");
        expect(unordered).not.toContain("本段参考已更新");
        expect(renderToStaticMarkup(<TakeReferenceImages segment={segment} take={{ ...take, referenceImages: [] }} />)).toContain("此版未使用参考图");
        expect(network).toBe(0);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("real native editor saves character, scene and prop profiles through one adapter and retains concurrent drafts", async () => {
    for (const category of ["character", "environment", "prop"] as const) {
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
        let saved: { name: string; definition: Record<string, unknown> } | undefined;
        let baseline = "";
        let draft: { dirty: boolean; save: () => Promise<void>; discard: () => void } | undefined;
        const initial: ProjectCharacterDetail = {
            asset: { id: "asset", title: "名称", category, mediaType: "entity", status: "confirmed", versionCount: 1, usages: [], position: 0, updatedAt: "" },
            character: { versionId: "v1", version: 1, definition: { appearance: "原外观" }, representations: [], visualStatus: "missing", voiceStatus: "missing" },
        };
        const api: NativeAssetEditorAPI = {
            key: ["native-test", category],
            load: async () => initial,
            save: async (input, detail) => {
                saved = input;
                baseline = detail.character.versionId;
                return { ...initial, character: { ...initial.character, versionId: "v2", definition: input.definition } };
            },
            image: async () => {
                throw new Error("no image write requested");
            },
            voice: async () => {
                throw new Error("no voice write requested");
            },
            unbindVoice: async () => {
                throw new Error("no voice write requested");
            },
        };
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <ConfigProvider>
                        <App>
                            <CharacterStudio
                                node={{ ...createCanvasNode(CanvasNodeType.Text, { x: 0, y: 0 }), title: "名称" }}
                                assetId="asset"
                                canvasTitles={new Map()}
                                api={api}
                                category={category}
                                onDraft={(next) => {
                                    draft = next;
                                }}
                            />
                        </App>
                    </ConfigProvider>
                </QueryClientProvider>,
            ),
        );
        await flush();
        const input = [...host.querySelectorAll<HTMLTextAreaElement>("textarea")].find((item) => item.value === "原外观")!;
        expect(input).toBeDefined();
        if (category !== "character") {
            expect(host.textContent).toContain(category === "environment" ? "场景设定" : "道具设定");
            expect(host.textContent).toContain(category === "environment" ? "空间与环境" : "外形与材质");
            expect(input.placeholder).toBe(category === "environment" ? "空间布局、建筑材质、光线、色调与关键陈设" : "形状、尺寸、材质、颜色、纹理与标识");
            expect(host.textContent).not.toContain("尚未填写剧情身份");
        }
        const fill = async (value: string) =>
            act(async () => {
                Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(input, value);
                input.dispatchEvent(new Event("input", { bubbles: true }));
            });
        await fill("新外观");
        expect(draft?.dirty).toBe(true);
        await act(async () => {
            await draft!.save();
        });
        await flush();
        expect(saved?.definition.appearance).toBe("新外观");
        expect(baseline).toBe("v1");
        expect(draft?.dirty).toBe(false);
        expect(host.querySelectorAll('[role="tab"]')).toHaveLength(category === "character" ? 3 : 2);
        await fill("未保存草稿");
        await act(async () => {
            client.setQueryData(api.key, { ...initial, character: { ...initial.character, versionId: "v3", definition: { appearance: "另一处修改" } } });
        });
        await flush();
        expect(input.value).toBe("未保存草稿");
        expect(host.textContent).toContain("资产已有新版本");
        await expect(draft!.save()).rejects.toThrow("资产已有新版本");
        await act(async () => root.unmount());
        client.clear();
        host.remove();
    }
    expect(network).toBe(0);
});
