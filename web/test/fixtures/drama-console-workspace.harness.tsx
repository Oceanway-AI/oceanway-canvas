import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaCast, DramaEpisodeDetail, DramaSegment, DramaShot, DramaEditBaseline } from "@/services/api/drama";
import type { Editor } from "@tiptap/core";

const dom = new Window({ url: "http://localhost/projects/p/e/e" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLDivElement: dom.HTMLDivElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    ResizeObserver: dom.ResizeObserver,
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const localforage = (await import("localforage")).default;
localforage.createInstance = () => ({ getItem: async () => null, setItem: async (_key: string, value: unknown) => value, removeItem: async () => {}, iterate: async () => {} }) as unknown as LocalForage;
mock.module("../../src/components/cached-resource-image", () => ({ CachedResourceImage: ({ storageKey, alt }: { storageKey: string; alt: string }) => <img alt={alt} data-resource={storageKey} /> }));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { episodeAssets, EpisodeAssets } = await import("../../src/pages/projects/studio/episode-assets");
const { segmentFilmstripMedia, SegmentFilmstrip } = await import("../../src/pages/projects/studio/segment-filmstrip");
const { SegmentDialog } = await import("../../src/pages/projects/studio/segment-dialog");
const { Storyboard } = await import("../../src/pages/projects/studio/storyboard");
const { SegmentInputs } = await import("../../src/pages/projects/studio/segment-parts");
const { StudioSegmentFocus } = await import("../../src/pages/projects/studio/segment-focus");
const { DramaEditContext } = await import("../../src/pages/projects/studio/edit-guard");
const { DramaEditBarrier } = await import("../../src/lib/drama/edit-barrier");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { useDramaEpisode } = await import("../../src/pages/projects/studio/use-studio");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const api = await import("../../src/services/api/drama");
const resources = await import("../../src/services/api/resources");
const request = {
    operation: "reference_to_video",
    seconds: 8,
    maxVideoSeconds: 15,
    aspectRatio: "16:9",
    generateAudio: true,
    firstFramePending: false,
    references: [],
    referenceCapacity: 6,
    modelMaxImages: 6,
    header: "",
    audioReferences: [],
} as DramaSegment["request"];
const cast = (id: string, name: string, kind: DramaCast["kind"], extra: Partial<DramaCast> = {}) => ({ id, name, kind, revision: 1, imageResourceId: `image-${id}`, imageStatus: "ready", ...extra }) as DramaCast;
const castById = new Map(
    [cast("hero", "主角", "character"), cast("look", "主角", "character", { parentId: "hero", lookName: "雨衣" }), cast("scene", "车站", "scene"), cast("prop", "信封", "prop"), cast("other", "别集人物", "character")].map((item) => [item.id, item]),
);
const shot = (id: string, index: number, extra: Partial<DramaShot> = {}) =>
    ({
        id,
        projectId: "p",
        episodeId: "e",
        position: index,
        segmentIndex: index,
        segmentTitle: id,
        castIdsJson: "[]",
        lookCastIdsJson: "[]",
        propIdsJson: "[]",
        durationMs: 8000,
        speaker: "",
        dialogue: "",
        action: "",
        shotSize: "",
        camera: "",
        transition: "",
        scene: "",
        imagePrompt: "",
        videoPrompt: "",
        sourceQuote: "",
        ...extra,
    }) as DramaShot;
const segments = [
    {
        id: "s0",
        index: 0,
        title: "入站",
        revision: 2,
        shotIds: ["a"],
        durationMs: 8000,
        videoPrompt: "角色进入车站",
        generated: "角色进入车站",
        custom: false,
        promptStatus: "ready",
        videoStatus: "ready",
        videoResourceId: "video-s0",
        videoModel: { modelKey: "video", channelId: "fixture" },
        referenceMode: "auto",
        audioReferenceMode: "auto",
        request: { ...request, references: [{ castId: "look", kind: "character", name: "主角 · 雨衣", label: "参考图1", sent: true, resourceId: "image-look" }] },
    },
    {
        id: "s1",
        index: 4,
        title: "收到来信",
        revision: 3,
        shotIds: ["b", "c"],
        durationMs: 12000,
        videoPrompt: "角色拆开信封",
        generated: "角色拆开信封",
        custom: false,
        promptStatus: "ready",
        videoStatus: "",
        videoModel: { modelKey: "video", channelId: "fixture" },
        referenceMode: "auto",
        audioReferenceMode: "auto",
        request: { ...request, references: [{ castId: "", kind: "image", name: "附加背景", label: "参考图1", sent: true, resourceId: "attachment" }] },
    },
    {
        id: "s2",
        index: 6,
        title: "空镜",
        revision: 1,
        shotIds: [],
        durationMs: 4000,
        videoPrompt: "",
        generated: "",
        custom: false,
        promptStatus: "none",
        videoStatus: "",
        videoModel: { modelKey: "video", channelId: "fixture" },
        referenceMode: "auto",
        audioReferenceMode: "auto",
        request,
    },
] as DramaSegment[];
const detail = {
    assetReadiness: { ready: true, total: 4, readyCount: 4, missing: [] },
    episode: { id: "e", projectId: "p", number: 1, revision: 3 },
    shots: [shot("a", 0, { castIdsJson: '["hero"]', lookCastIdsJson: '["look"]', sceneCastId: "scene" }), shot("b", 4, { propIdsJson: '["prop"]' }), shot("c", 4), shot("unassigned", 9, { propIdsJson: '["prop"]' })],
    segments,
    jobs: [],
} as unknown as DramaEpisodeDetail;
let host: HTMLDivElement, root: ReturnType<typeof createRoot>, client: InstanceType<typeof QueryClient>;
beforeEach(() => {
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    setActiveUserScope("fixture");
    useUserStore.setState({ user: { id: "fixture" } as never, platformIdentity: false });
    spyOn(resources, "getResourceAccess").mockImplementation(async (key) => ({ url: `https://fixture.test/${key}`, refreshAt: "2099-01-01T00:00:00Z" }) as never);
    spyOn(api, "getDramaModels").mockResolvedValue({
        defaults: { video: { modelKey: "video", channelId: "fixture" } },
        options: { video: [{ choice: { modelKey: "video", channelId: "fixture" }, capability: "video", label: "Video", maxVideoSeconds: 15, videoRatios: ["16:9"] }], text: [], image: [] },
    } as never);
    spyOn(api, "listDramaTakes").mockResolvedValue({ takes: [] });
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    mock.restore();
});
afterAll(() => dom.happyDOM.abort());
const flush = () => act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
test("episode assets union all segment references and shot bindings without leaking other episodes", () => {
    const assets = episodeAssets(detail, castById);
    expect(assets.map((asset) => asset.key).sort()).toEqual(["cast:look", "cast:prop", "cast:scene", "image:attachment"]);
    expect(assets.find((asset) => asset.castId === "look")?.name).toContain("雨衣");
    expect(assets.some((asset) => asset.castId === "hero" || asset.castId === "other")).toBe(false);
});
test("episode asset groups open original cast identities and retain all episode items while searching", async () => {
    const open = mock(() => {});
    await act(async () =>
        root.render(
            <App>
                <EpisodeAssets detail={detail} castById={castById} collapsed={false} onCollapse={() => {}} onOpenCast={open} onOpenAssets={() => {}} />
            </App>,
        ),
    );
    expect(host.querySelectorAll(".drama-episode-asset-card").length).toBe(4);
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="打开主角 · 雨衣"]')!.click());
    expect(open).toHaveBeenCalledWith("look");
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="搜索本集资产"]')!.click());
    const input = host.querySelector<HTMLInputElement>('[aria-label="搜索资产名称"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, "信封");
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(host.querySelectorAll(".drama-episode-asset-card").length).toBe(1);
    expect(host.textContent).toContain("信封");
});
test("filmstrip uses original video or reference media and leaves imageless segments empty", async () => {
    const select = mock(() => {});
    expect(segmentFilmstripMedia(segments[0], castById)).toEqual({ resourceId: "video-s0", video: true });
    expect(segmentFilmstripMedia(segments[1], castById)).toEqual({ resourceId: "attachment", video: false });
    expect(segmentFilmstripMedia(segments[2], castById).resourceId).toBeUndefined();
    await act(async () => root.render(<SegmentFilmstrip segments={segments} selectedId="s1" castById={castById} onSelect={select} />));
    await flush();
    expect(host.querySelector('[aria-pressed="true"]')?.textContent).toContain("片段 5");
    expect(host.querySelector('[aria-pressed="true"]')?.textContent).toContain("2 镜头");
    expect(host.querySelectorAll(".drama-filmstrip-empty").length).toBe(1);
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label^="选择片段 5"]')!.click());
    expect(select.mock.calls[0][0]).toBe(segments[1]);
});
async function renderConsole(
    index = 0,
    shotId?: string,
    focusPrompt?: boolean,
    sourceDetail = detail,
    options: { inline?: boolean; busy?: boolean; barrier?: InstanceType<typeof DramaEditBarrier>; onSave?: (segment: DramaSegment, override: string, baseline?: DramaEditBaseline) => Promise<DramaSegment | void> } = {},
) {
    const generate = mock(() => {}),
        save = mock(options.onSave || (async () => {})),
        saveReferences = mock(async () => {}),
        openAssets = mock(() => {}),
        navigate = mock(() => {});
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <DramaEditContext value={options.barrier || null}>
                        <SegmentDialog
                            inline={options.inline ?? true}
                            productionRevision={1}
                            onGenerated={() => {}}
                            detail={sourceDetail}
                            focusPrompt={focusPrompt}
                            segmentIndex={index}
                            shotId={shotId}
                            castById={castById}
                            aspectRatio="16:9"
                            busy={options.busy || false}
                            writing={false}
                            onClose={() => {}}
                            onNavigate={navigate}
                            onPatchShot={async () => ({})}
                            onSavePrompt={save}
                            onSaveReferences={saveReferences}
                            onWritePrompt={() => {}}
                            onGenerate={generate}
                            reprocessing={false}
                            onReprocess={() => {}}
                            defaultVideoModel={{ modelKey: "video" }}
                            onOpenCast={() => {}}
                            onOpenAssets={openAssets}
                            onOpenCanvas={() => {}}
                            canvasOpening={false}
                            filmstrip={<SegmentFilmstrip segments={segments} selectedId={segments.find((segment) => segment.index === index)?.id} castById={castById} onSelect={(segment) => navigate(segment.index)} />}
                        />
                    </DramaEditContext>
                </App>
            </QueryClientProvider>,
        ),
    );
    await flush();
    return { generate, save, saveReferences, navigate, openAssets };
}
test("console keeps episode assets left, prompt and generation center, video history right and segment filmstrip below", async () => {
    const { generate, save } = await renderConsole();
    expect(host.querySelector('.drama-console-assets [aria-label="本集道具"]')?.textContent).toContain("信封");
    expect(host.querySelector('.drama-console-assets [aria-label="本集场景"]')?.textContent).toContain("车站");
    expect(host.querySelector('.drama-sdx-main [aria-label="完整视频提示词"]')).not.toBeNull();
    expect(host.querySelector('.drama-sdx-main [aria-label="生成设置"]')).not.toBeNull();
    expect(host.querySelector('.drama-sdx-side [aria-label="生成设置"]')).toBeNull();
    expect(host.querySelector('.drama-console-filmstrip [aria-label="本集片段"]')).not.toBeNull();
    expect(host.querySelectorAll(".drama-console-reference-strip .drama-console-reference-thumb").length).toBe(1);
    expect(host.querySelector('.drama-sdx-side [aria-label="版本记录"]')).toBeNull();
    expect(host.querySelector('.drama-prompt-editor [contenteditable="false"]')).not.toBeNull();
    expect(generate).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
});
test("the server episode asset gate blocks an otherwise ready segment while preserving its result and text editing", async () => {
    const incomplete = {
        ...detail,
        assetReadiness: { ready: false, total: 4, readyCount: 3, missing: [{ castId: "prop", name: "信封", kind: "prop", status: "running" }] },
        segments: segments.map((segment) => ({ ...segment, request: { ...segment.request, warning: "参考图未就绪，本段按文字设定生成", header: "参考图未就绪，本段按文字设定生成" } })),
    };
    const { generate, save, openAssets } = await renderConsole(0, undefined, false, incomplete);
    expect(host.querySelector<HTMLButtonElement>(".drama-console-generate")!.disabled).toBe(true);
    expect(host.querySelector(".drama-sdx-toolbar")?.textContent).toContain("先完成本集资产");
    expect(host.querySelector<HTMLButtonElement>(".drama-console-ai")!.disabled).toBe(false);
    expect(host.querySelector(".drama-sdx-side video")).not.toBeNull();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-sdx-toolbar button")].find((button) => button.textContent === "查看本集资产")!.click());
    expect(openAssets).toHaveBeenCalledTimes(1);
    expect(generate).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
    await renderConsole(0, undefined, false, incomplete, { inline: false });
    expect(document.querySelector('[aria-label="提交时附上的作品设定、声音和素材说明"]')).toBeNull();
    expect(document.querySelector(".drama-sdx-receipt")?.textContent).toContain("先完成本集资产");
    expect(document.querySelector(".drama-sdx-receipt")?.textContent).not.toContain("按文字设定生成");
    await renderConsole();
    expect(host.querySelector<HTMLButtonElement>(".drama-console-generate")!.disabled, host.querySelector(".drama-sdx-toolbar")?.textContent || "").toBe(false);
    expect(host.querySelector(".drama-sdx-toolbar")?.textContent).not.toContain("先完成本集资产");
});
test("unsent reference labels explain missing images or capacity without promising text fallback", async () => {
    const source = { ...segments[0]!, request: { ...segments[0]!.request, referenceLimited: true, references: [{ castId: "look", kind: "character", name: "主角 · 雨衣", label: "参考图1", sent: false, resourceId: "image-look" }] } } as DramaSegment;
    const pending = new Map(castById);
    pending.set("look", { ...castById.get("look")!, imageStatus: "failed" });
    await act(async () => root.render(<SegmentInputs segment={source} castById={pending} thumbnailsVisible={false} />));
    expect(host.querySelectorAll(".drama-sg-input")[1]?.getAttribute("title")).toContain("参考图生成失败");
    expect(host.innerHTML).not.toContain("按文字设定生成");
    await act(async () => root.render(<SegmentInputs segment={source} castById={castById} thumbnailsVisible={false} />));
    expect(host.querySelectorAll(".drama-sg-input")[1]?.getAttribute("title")).toContain("超出每段参考图上限");
});
test("missing readiness never permits generation or disables browsing and prompt editing", async () => {
    const { generate } = await renderConsole(0, undefined, true, { ...detail, assetReadiness: undefined });
    expect(host.querySelector<HTMLButtonElement>(".drama-console-generate")!.disabled).toBe(true);
    expect(host.textContent).toContain("正在核对本集资产");
    expect(host.querySelector(".drama-sdx-prompt")?.getAttribute("data-editing")).toBe("true");
    expect(generate).not.toHaveBeenCalled();
});
test("asset completion refreshes the episode even when its revision and media progress did not change", async () => {
    const pending = { ready: false, total: 4, readyCount: 3, missing: [{ castId: "prop", name: "信封", kind: "prop", status: "running" }] };
    const read = spyOn(api, "getDramaEpisode").mockResolvedValue({ ...detail, assetReadiness: pending });
    function EpisodeReader({ readiness }: { readiness: api.DramaEpisodeAssetReadiness }) {
        const query = useDramaEpisode("p", { ...detail.episode, stats: { segments: 3, promptReady: 2, videoReady: 1, videoGenerated: 1, failed: 0 }, assetReadiness: readiness } as api.DramaEpisodeRow, false);
        return <output>{query.data?.assetReadiness?.ready ? "已就绪" : "未完成"}</output>;
    }
    const show = (readiness: api.DramaEpisodeAssetReadiness) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <EpisodeReader readiness={readiness} />
                </QueryClientProvider>,
            ),
        );
    await show(pending);
    await flush();
    expect(host.textContent).toBe("未完成");
    const calls = read.mock.calls.length;
    read.mockResolvedValue(detail);
    await show(detail.assetReadiness!);
    await flush();
    expect(read.mock.calls.length).toBe(calls + 1);
    expect(host.textContent).toBe("已就绪");
});
test("shot deep links expand original shot editing without changing the generation unit", async () => {
    await renderConsole(4, "b");
    const shots = [...document.querySelectorAll("details")].find((item) => item.querySelector("summary")?.textContent?.startsWith("段内镜头"));
    expect(shots?.open).toBe(true);
    expect(shots?.textContent).toContain("2");
    expect(host.querySelectorAll(".drama-filmstrip-item").length).toBe(3);
    expect(host.querySelector('[aria-pressed="true"].drama-filmstrip-item')?.textContent).toContain("片段 5");
});
test("mobile tabs and keyboard resize retain a single episode editor", async () => {
    await renderConsole();
    const tab = [...host.querySelectorAll<HTMLButtonElement>(".drama-console-pane-tabs button")].find((button) => button.textContent === "资产")!;
    await act(async () => tab.click());
    expect(host.querySelector(".drama-sdx-body")?.getAttribute("data-pane")).toBe("assets");
    const separator = host.querySelector<HTMLElement>('[aria-label="调整分镜条高度"]')!;
    const prior = Number(separator.getAttribute("aria-valuenow"));
    await act(async () => separator.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true })));
    expect(Number(separator.getAttribute("aria-valuenow"))).toBe(prior + 16);
    expect(host.querySelectorAll(".drama-sdx-main").length).toBe(1);
});
test("switching segments preserves episode asset filtering but resets the prompt and selected stable identity", async () => {
    await renderConsole();
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="搜索本集资产"]')!.click());
    const input = host.querySelector<HTMLInputElement>('[aria-label="搜索资产名称"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(input, "信封");
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await renderConsole(4);
    expect(host.querySelector<HTMLInputElement>('[aria-label="搜索资产名称"]')?.value).toBe("信封");
    expect(host.querySelector(".drama-console-assets")?.textContent).toContain("信封");
    expect(host.querySelector(".drama-sdx-prompt")?.textContent).toContain("角色拆开信封");
    expect(host.querySelector(".drama-sdx-prompt")?.textContent).not.toContain("角色进入车站");
    expect(host.querySelector('.drama-filmstrip-item[aria-pressed="true"]')?.textContent).toContain("片段 5");
});
test("existing version preview remains in the right pane and never adopts or generates", async () => {
    spyOn(api, "listDramaTakes").mockResolvedValue({ takes: [{ id: "take-1", kind: "video", source: "pipeline", resourceId: "older-video", version: 1, current: false, createdAt: "2026-12-01T00:00:00Z" } as api.DramaTake] });
    const adopt = spyOn(api, "restoreDramaSegmentTake");
    const { generate, save } = await renderConsole();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "版本历史")!.click());
    const preview = document.querySelector<HTMLButtonElement>('[aria-label="预览 V1，不切换当前版本"]')!;
    expect(preview).not.toBeNull();
    await act(async () => preview.click());
    expect(host.querySelector(".drama-sdx-side")?.textContent).toContain("正在预览 V1");
    expect(adopt).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
});
test("script preview reads original chapters beside the editor and highlights only matched source quotes", async () => {
    const chapter = spyOn(api, "getDramaChapter").mockResolvedValue({ chapter: { sourceText: "甲走进站台。\n\n乙仍在远处。" } } as never);
    const sample = { ...detail, chapters: [{ id: "chapter", title: "第一章" }], shots: detail.shots.map((shot) => (shot.id === "a" ? { ...shot, sourceQuote: "甲走进站台。" } : shot)) } as DramaEpisodeDetail;
    const { generate, save } = await renderConsole(0, undefined, false, sample);
    expect(chapter).not.toHaveBeenCalled();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "剧本预览")!.click());
    await flush();
    expect(host.querySelector(".drama-console-prompt-body.is-script-open")).not.toBeNull();
    expect(host.querySelector('[aria-label="本集剧本预览"]')?.textContent).toContain("乙仍在远处");
    expect(host.querySelectorAll('.drama-console-script-preview [data-current="true"]').length).toBe(1);
    expect(document.querySelector('[role="dialog"][aria-label="本集剧本预览"]')).toBeNull();
    expect(generate).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
});
test("edit deep link and preview enlargement preserve the original editor without generation", async () => {
    const { generate } = await renderConsole(0, undefined, true);
    expect(host.querySelector(".drama-sdx-prompt")?.getAttribute("data-editing")).toBe("true");
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="放大预览（单独一列）"]')!.click());
    expect(host.querySelector(".drama-sdx-body")?.getAttribute("data-preview-expanded")).toBe("true");
    expect(host.querySelector(".drama-console-prompt-body")).not.toBeNull();
    expect(generate).not.toHaveBeenCalled();
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="展开提示词"]')!.click());
    expect(host.querySelector(".drama-sdx-body")?.getAttribute("data-preview-expanded")).toBe("false");
    expect(host.querySelector(".drama-sdx-body")?.getAttribute("data-prompt-expanded")).toBe("true");
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-pane-tabs button")].find((button) => button.textContent === "预览")!.click());
    expect(host.querySelector(".drama-sdx-body")?.getAttribute("data-prompt-expanded")).toBe("false");
});
test("switching segments cannot carry a historical video preview into the next segment", async () => {
    spyOn(api, "listDramaTakes").mockResolvedValue({ takes: [{ id: "take-1", kind: "video", source: "pipeline", resourceId: "older-video", version: 1, current: false, createdAt: "2026-12-01T00:00:00Z" } as api.DramaTake] });
    await renderConsole();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "版本历史")!.click());
    await act(async () => document.querySelector<HTMLButtonElement>('[aria-label="预览 V1，不切换当前版本"]')!.click());
    expect(host.querySelector(".drama-sdx-side")?.textContent).toContain("正在预览 V1");
    await renderConsole(4);
    expect(host.querySelector(".drama-sdx-side")?.textContent).not.toContain("正在预览 V1");
});
test("failed prompt save retains edit mode and original baseline until an explicit successful save", async () => {
    const { save, generate } = await renderConsole(0, undefined, true);
    save.mockRejectedValueOnce(new Error("合成保存失败")).mockResolvedValue(undefined);
    const editor = (host.querySelector(".tiptap") as HTMLElement & { editor: Editor }).editor;
    await act(async () => editor.commands.insertContent("新的动作。"));
    const saveButton = () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "保存")!;
    await act(async () => saveButton().click());
    await flush();
    expect(host.querySelector(".drama-sdx-prompt")?.getAttribute("data-editing")).toBe("true");
    expect(host.querySelector(".drama-sdx-prompt")?.textContent).toContain("新的动作。");
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => saveButton().click());
    await flush();
    expect(save).toHaveBeenCalledTimes(2);
    expect(save.mock.calls[0]).toEqual(save.mock.calls[1]);
    expect(host.querySelector(".drama-sdx-prompt")?.getAttribute("data-editing")).toBe("false");
    expect(generate).not.toHaveBeenCalled();
});
test("header save waits for blur persistence while the real parent is busy then leaves edit mode once", async () => {
    let finish!: () => void;
    const barrier = new DramaEditBarrier();
    const save = mock(async (current: DramaSegment, override: string) => {
        await new Promise<void>((resolve) => {
            finish = resolve;
        });
        return { ...current, videoPrompt: override, revision: current.revision + 1 };
    });
    await renderConsole(0, undefined, true, detail, { barrier, onSave: save });
    const editor = (host.querySelector(".tiptap") as HTMLElement & { editor: Editor }).editor;
    await act(async () => editor.commands.insertContent("2.5s新的动作。"));
    let persisted!: Promise<unknown>;
    await act(async () => {
        persisted = barrier.flush();
    });
    expect(save).toHaveBeenCalledTimes(1);
    await renderConsole(0, undefined, true, detail, { barrier, onSave: save, busy: true });
    const button = [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((item) => item.textContent === "保存")!;
    expect(button.disabled).toBe(false);
    await act(async () => button.click());
    expect(button.className).toContain("ant-btn-loading");
    await act(async () => {
        finish();
        await persisted;
    });
    await flush();
    expect(save).toHaveBeenCalledTimes(1);
    expect(host.querySelector(".drama-sdx-prompt")?.getAttribute("data-editing")).toBe("false");
});
test("empty history reports no versions without manufacturing missing billing feedback", async () => {
    await renderConsole();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((item) => item.textContent === "版本历史")!.click());
    const drawer = [...document.querySelectorAll<HTMLElement>(".ant-drawer")].find((item) => item.textContent?.includes("版本历史"))!;
    expect(drawer.textContent).toContain("暂无版本记录");
    expect(drawer.textContent).not.toContain("结算金额未提供");
    expect(drawer.querySelector(".drama-sdx-facts")).toBeNull();
});
test("attachment-only console decorates only its current full names, retains missing images, and inserts legal names", async () => {
    const raw = "Leon Hale推着手动轮椅在旧车站走向Clara。别集人物没有引用。\nClara说：“Leon Hale明天见。”";
    const named = {
        ...segments[0]!,
        videoPrompt: raw,
        generated: raw,
        request: {
            ...request,
            referenceAttachmentsOnly: true,
            references: [
                { castId: "leon", kind: "character", name: "Leon Hale", label: "参考图1", sent: false },
                { castId: "clara", kind: "character", name: "Clara", label: "参考图2", resourceId: "clara-image", sent: true },
                { castId: "chair", kind: "prop", name: "手动轮椅", label: "参考图3", sent: false },
                { castId: "station", kind: "scene", name: "旧车站", label: "参考图4", sent: false },
            ],
        },
    } as DramaSegment;
    const { save, generate } = await renderConsole(0, undefined, false, { ...detail, segments: [named, ...segments.slice(1)] });
    const chips = [...host.querySelectorAll<HTMLElement>(".drama-prompt-token")];
    expect(chips.map((chip) => chip.getAttribute("data-oac-token"))).toEqual(["Leon Hale", "手动轮椅", "旧车站", "Clara", "Clara"]);
    expect(host.querySelector('.drama-prompt-token[data-oac-token="Leon Hale"]')?.getAttribute("data-token-value")).toBe("drama-ref:leon");
    expect(host.querySelector('.drama-prompt-token[data-oac-token="Leon Hale"] img')).toBeNull();
    expect(host.querySelector('.drama-prompt-token[data-oac-token="Clara"]')?.getAttribute("data-resource-key")).toBe("resource:clara-image");
    expect(save).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "编辑")!.click());
    const editor = (host.querySelector(".tiptap") as HTMLElement & { editor: Editor }).editor;
    await act(async () => editor.commands.insertContent("@"));
    await flush();
    const option = [...document.querySelectorAll<HTMLButtonElement>('[role="option"]')].find((button) => button.textContent?.trim().startsWith("Clara"))!;
    expect(option).toBeDefined();
    await act(async () => option.click());
    await flush();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>(".drama-console-editor-head button")].find((button) => button.textContent === "保存")!.click());
    await flush();
    expect(save).toHaveBeenCalledTimes(1);
    expect(save.mock.calls[0][1]).toContain("Clara");
    expect(save.mock.calls[0][1]).not.toMatch(/参考图\d/);
    expect(generate).not.toHaveBeenCalled();
});
test("reference strip removes only the selected binding through the original segment callback", async () => {
    const { saveReferences, generate } = await renderConsole();
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="移除引用 主角 · 雨衣"]')!.click());
    expect(saveReferences).toHaveBeenCalledWith(segments[0], { referenceCastIds: [] });
    expect(generate).not.toHaveBeenCalled();
});
test("filmstrip multiselect stays in place and forwards only selected stable identities to batch actions", async () => {
    const select = mock(() => {}),
        batch = mock(() => {});
    await act(async () =>
        root.render(
            <App>
                <SegmentFilmstrip segments={segments} selectedId="s0" castById={castById} onSelect={select} onBatch={batch} />
            </App>,
        ),
    );
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "多选")!.click());
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label^="选择片段 5"]')!.click());
    expect(host.querySelectorAll('[role="checkbox"][aria-checked="true"]').length).toBe(1);
    expect(select).not.toHaveBeenCalled();
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.startsWith("批量操作"))!.click());
    expect(batch).toHaveBeenCalledWith(["s1"]);
    await act(async () =>
        root.render(
            <App>
                <SegmentFilmstrip segments={[{ ...segments[0], id: "other-episode" }]} castById={castById} onSelect={select} onBatch={batch} />
            </App>,
        ),
    );
    expect(host.querySelectorAll('[role="checkbox"]').length).toBe(0);
});
test("batch drawer selection maps surviving IDs into the existing preview without dispatch", async () => {
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, contractVersion: 1, previewOperations: ["segment.generate"] } } });
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({ allowed: true, previewId: "free", dependencies: [], pricing: { state: "quoted" } } as never);
    const dispatch = spyOn(api, "executeDramaAction");
    const show = (assetReadiness: DramaEpisodeDetail["assetReadiness"]) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <StudioSegmentFocus episodeId="e">
                            <Storyboard
                                projectId="p"
                                episodeId="e"
                                productionRevision={1}
                                episodeRevision={3}
                                assetReadiness={assetReadiness}
                                selectionRequest={{ request: 1, episodeId: "e", ids: ["s1", "missing"] }}
                                shots={detail.shots}
                                segments={assetReadiness?.ready ? segments : segments.map((segment) => ({ ...segment, request: { ...segment.request, warning: "参考图未就绪，本段按文字设定生成" } }))}
                                aspectRatio="16:9"
                                castById={castById}
                                defaultVideoModel={{ modelKey: "video" }}
                                busy={false}
                                keyboardEnabled={false}
                                onOpen={() => {}}
                                onGenerate={() => {}}
                                onReprocess={() => {}}
                                onWritePrompts={() => {}}
                                empty={{ title: "", text: "", active: false }}
                            />
                        </StudioSegmentFocus>
                    </App>
                </QueryClientProvider>,
            ),
        );
    await show({ ready: false, total: 4, readyCount: 3, missing: [{ castId: "prop", name: "信封", kind: "prop", status: "running" }] });
    await flush();
    expect(host.textContent).toContain("先完成本集资产");
    expect(host.querySelector('[aria-label="参考图未就绪，本段按文字设定生成"]')).toBeNull();
    const generate = [...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("生成视频 ·"))!;
    expect(generate.disabled).toBe(true);
    await act(async () => generate.click());
    expect(preview).not.toHaveBeenCalled();
    expect(dispatch).not.toHaveBeenCalled();
    await show(detail.assetReadiness);
    await flush();
    expect(host.textContent).toContain("已选 1 段");
    expect(preview.mock.calls.at(-1)?.[1]).toMatchObject({ target: { episodeId: "e", segments: [4] }, expectedSegments: [{ id: "s1", index: 4, revision: 3 }], dispatchPolicy: "selected_only" });
    expect(dispatch).not.toHaveBeenCalled();
});
