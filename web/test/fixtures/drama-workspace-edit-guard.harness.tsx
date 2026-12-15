import { afterAll, afterEach, beforeEach, expect, test, spyOn, mock } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/projects/p/e/e1" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const localforage = (await import("localforage")).default;
localforage.createInstance = () => {
    const records = new Map<string, unknown>();
    return {
        getItem: async (key: string) => records.get(key) ?? null,
        setItem: async (key: string, value: unknown) => {
            records.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            records.delete(key);
        },
        iterate: async (callback: (value: unknown, key: string) => void) => {
            for (const [key, value] of records) callback(value, key);
        },
    } as LocalForage;
};
const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { createMemoryRouter, RouterProvider, useNavigate, useLocation } = await import("react-router");
const { DramaEditContext, useDramaEditGuard, useDramaEditParticipant } = await import("../../src/pages/projects/studio/edit-guard");
const { SourceEditModal, AddEpisodeModal } = await import("../../src/pages/projects/studio/episode-source");
const { EpisodeDeleteModal } = await import("../../src/pages/projects/studio/episode-delete-modal");
const { ApiError } = await import("../../src/services/api/request");
const { useDramaLocalEdit } = await import("../../src/pages/projects/studio/local-edit-draft");
const { dramaEditDraftStore } = await import("../../src/lib/drama/edit-draft-store");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App } = await import("antd");
const api = await import("../../src/services/api/drama");
const { ShotEditor } = await import("../../src/pages/projects/studio/shot-editor");
const { CastPanel } = await import("../../src/pages/projects/studio/panels");
const { DramaEditBarrier } = await import("../../src/lib/drama/edit-barrier");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let router: ReturnType<typeof createMemoryRouter>;
let fail = false;
let saves = 0;
let finish: (() => void) | undefined;
let delayed = false;

function Editor() {
    const [text, setText] = useState("saved");
    useDramaEditParticipant("prompt:p:e1:s1", {
        changed: () => text !== "saved",
        save: async () => {
            saves++;
            if (delayed)
                await new Promise<void>((resolve) => {
                    finish = resolve;
                });
            if (fail) throw new Error("保存失败测试");
            setText("saved");
        },
        discard: () => setText("saved"),
    });
    const navigate = useNavigate();
    return (
        <>
            <output aria-label="editor value">{text}</output>
            <button onClick={() => setText("my unsaved draft")}>Edit</button>
            <button onClick={() => navigate("/projects/p/e/e2?tab=board&layout=table")}>Next episode</button>
        </>
    );
}
function Page() {
    const { barrier, dialog } = useDramaEditGuard("p");
    const location = useLocation();
    return (
        <DramaEditContext value={barrier}>
            <output aria-label="location">{location.pathname + location.search}</output>
            <Editor />
            {dialog}
        </DramaEditContext>
    );
}
beforeEach(async () => {
    fail = false;
    saves = 0;
    delayed = false;
    finish = undefined;
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    router = createMemoryRouter([{ path: "/projects/:p/e/:e", element: <Page /> }], { initialEntries: ["/projects/p/e/e1"] });
    await act(async () => root.render(<RouterProvider router={router} />));
});
afterEach(async () => {
    await act(async () => root.unmount());
    router.dispose();
    host.remove();
    mock.restore();
    useUserStore.setState({ platformIdentity: false });
});
afterAll(() => dom.happyDOM.abort());
async function click(text: string) {
    const button = [...document.querySelectorAll("button")].find((item) => item.textContent?.replace(/\s/g, "") === text.replace(/\s/g, ""));
    expect(button).toBeDefined();
    await act(async () => button!.click());
}

test("failed save preserves original route and draft until a successful retry", async () => {
    await click("Edit");
    await click("Next episode");
    fail = true;
    await click("保存后离开");
    expect(router.state.location.pathname).toBe("/projects/p/e/e1");
    expect(host.querySelector('[aria-label="editor value"]')?.textContent).toBe("my unsaved draft");
    expect(document.body.textContent).toContain("保存失败测试");
    fail = false;
    await click("保存后离开");
    expect(router.state.location.pathname).toBe("/projects/p/e/e2");
    expect(router.state.location.search).toBe("?tab=board&layout=table");
    expect(saves).toBe(2);
});
test("pending save holds navigation until completion", async () => {
    await click("Edit");
    await click("Next episode");
    delayed = true;
    await click("保存后离开");
    expect(router.state.location.pathname).toBe("/projects/p/e/e1");
    expect(saves).toBe(1);
    await act(async () => finish!());
    expect(router.state.location.pathname).toBe("/projects/p/e/e2");
});
test("explicit discard navigates without writing", async () => {
    await click("Edit");
    await click("Next episode");
    await click("放弃修改并离开");
    expect(router.state.location.pathname).toBe("/projects/p/e/e2");
    expect(saves).toBe(0);
});
test("settings section navigation keeps its draft without opening the leave dialog", async () => {
    await act(async () => router.navigate("/projects/p/e/e1?view=settings&section=models"));
    await click("Edit");
    await act(async () => router.navigate("/projects/p/e/e1?view=settings&section=execution"));
    expect(router.state.location.search).toBe("?view=settings&section=execution");
    expect(host.querySelector('[aria-label="editor value"]')?.textContent).toBe("my unsaved draft");
    expect(document.body.textContent).not.toContain("当前内容尚未保存");
    expect(saves).toBe(0);
    await click("Next episode");
    expect(document.body.textContent).toContain("当前内容尚未保存");
    expect(document.body.textContent).not.toContain("仅保存到本机并离开");
    expect(document.body.textContent).not.toContain("留在此处");
});

async function sourceForm(onSaved: (rescript: boolean) => void) {
    spyOn(api, "getDramaChapter").mockResolvedValue({ chapter: { id: "c1", title: "第一章", sourceText: "旧正文", wordCount: 3, position: 0 } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <SourceEditModal open projectId="p" episodeId="e1" episodeFormat="novel" chapter={{ id: "c1", title: "第一章", position: 0, wordCount: 3 }} onClose={() => {}} onSaved={onSaved} />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    const textarea = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="本集原文"]')!;
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(textarea, "新正文");
        textarea.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
    });
    return client;
}
test("source save does not approve or request paid rescripting", async () => {
    const write = spyOn(api, "updateDramaChapter").mockResolvedValue({ chapter: { id: "c1", title: "第一章", sourceText: "新正文", wordCount: 3, position: 0 } });
    const result: boolean[] = [];
    const client = await sourceForm((again) => result.push(again));
    expect(document.body.textContent).not.toContain("保存后重新改编本集");
    await click("保存原文");
    expect(write).toHaveBeenCalledTimes(1);
    expect(result).toEqual([false]);
    client.clear();
});
test("retrying a failed format write does not repeat the successful chapter write", async () => {
    const write = spyOn(api, "updateDramaChapter").mockResolvedValue({ chapter: { id: "c1", title: "第一章", sourceText: "新正文", wordCount: 3, position: 0 } });
    const format = spyOn(api, "updateDramaEpisode")
        .mockRejectedValueOnce(new Error("素材类型保存失败"))
        .mockResolvedValue({} as Awaited<ReturnType<typeof api.updateDramaEpisode>>);
    const client = await sourceForm(() => {});
    const formatButton = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.querySelector("strong")?.textContent === "剧本")!;
    expect(formatButton).toBeDefined();
    await act(async () => formatButton.click());
    await click("保存原文");
    expect(document.body.textContent).toContain("原文已保存，素材类型尚未保存");
    await click("保存原文");
    expect(write).toHaveBeenCalledTimes(1);
    expect(format).toHaveBeenCalledTimes(2);
    client.clear();
});

const shot = {
    id: "s1",
    projectId: "p",
    episodeId: "e1",
    position: 1,
    dialogue: "原台词",
    speaker: "主角",
    action: "站立",
    imagePrompt: "远景",
    shotSize: "全景",
    camera: "固定",
    transition: "cut",
    durationMs: 3000,
    sourceQuote: "原台词",
} as api.DramaShot;
async function typeText(label: string, value: string) {
    const input = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(`textarea[aria-label="${label}"], input[aria-label="${label}"]`)!;
    expect(input).not.toBeNull();
    await act(async () => {
        Object.getOwnPropertyDescriptor(input.tagName === "INPUT" ? dom.HTMLInputElement.prototype : dom.HTMLTextAreaElement.prototype, "value")!.set!.call(input, value);
        input.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
    });
}
test("shot editor preserves dirty input on polling and refuses stale save", async () => {
    let writes = 0;
    const render = async (revision: number, dialogue: string) =>
        act(async () =>
            root.render(
                <ShotEditor
                    shot={{ ...shot, dialogue }}
                    baseline={{ expectedEpisodeRevision: revision, expectedSegmentRevision: revision, expectedSegmentId: "seg1" }}
                    onPatch={async () => {
                        writes++;
                        return { shot, episodeRevision: 9, segmentRevision: 9, segmentId: "seg1" };
                    }}
                />,
            ),
        );
    await render(3, "原台词");
    await typeText("台词", "本地修改");
    await render(4, "远端修改");
    expect(document.querySelector<HTMLTextAreaElement>('textarea[aria-label="台词"]')?.value).toBe("本地修改");
    expect(host.textContent).toContain("镜头已有新版本");
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "保存镜头修改")?.disabled).toBe(true);
    expect(writes).toBe(0);
});
test("shot saves use the original read version then the authoritative save response", async () => {
    const patches: api.DramaShotPatch[] = [];
    const barrier = new DramaEditBarrier();
    await act(async () =>
        root.render(
            <DramaEditContext value={barrier}>
                <ShotEditor
                    shot={shot}
                    baseline={{ expectedEpisodeRevision: 3, expectedSegmentRevision: 4, expectedSegmentId: "seg1" }}
                    onPatch={async (patch) => {
                        patches.push(patch);
                        return { shot: { ...shot, dialogue: "本地修改", ...(patch.action ? { action: patch.action } : {}) }, episodeRevision: 5, segmentRevision: 6, segmentId: "seg1" };
                    }}
                />
            </DramaEditContext>,
        ),
    );
    await typeText("台词", "本地修改");
    await act(async () => barrier.flush());
    expect(patches[0]).toEqual({ dialogue: "本地修改", expectedEpisodeRevision: 3, expectedSegmentRevision: 4, expectedSegmentId: "seg1" });
    await typeText("动作", "坐下");
    await act(async () => barrier.flush());
    expect(patches[1]).toEqual({ action: "坐下", expectedEpisodeRevision: 5, expectedSegmentRevision: 6, expectedSegmentId: "seg1" });
});

const scene = { id: "scene", projectId: "p", kind: "scene", name: "大厅", appearance: "宽阔大厅", imagePrompt: "大厅参考图", aliasesJson: "[]", category: "室内", voiceInstructions: "", revision: 3, imageStatus: "draft", locked: false } as api.DramaCast;
async function castForm() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const barrier = new DramaEditBarrier();
    spyOn(api, "getDramaCastImpact").mockResolvedValue({ episodes: 1, segments: 2 });
    spyOn(api, "rebuildDramaCastImagePrompt").mockResolvedValue({ imagePrompt: "大厅参考图" });
    const render = async (cast: api.DramaCast) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <DramaEditContext value={barrier}>
                            <CastPanel
                                projectId="p"
                                cast={[cast]}
                                ratios={{ character: "16:9" }}
                                focusId="scene"
                                assetsPending={false}
                                releasing={false}
                                onFocus={() => {}}
                                onOpenInbox={() => {}}
                                onChanged={() => {}}
                                onReleaseAssets={() => {}}
                                onOpenCanvas={() => {}}
                            />
                        </DramaEditContext>
                    </App>
                </QueryClientProvider>,
            ),
        );
    await render(scene);
    await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="形象资料与更多操作"]')!.click());
    return { client, barrier, render };
}
test("asset polling retains dirty fields and exposes the version conflict", async () => {
    const { client, render } = await castForm();
    await typeText("生成提示词", "本地新大厅");
    await render({ ...scene, revision: 4, imagePrompt: "远端大厅" });
    expect(document.querySelector<HTMLTextAreaElement>('textarea[aria-label="生成提示词"]')?.value).toBe("本地新大厅");
    expect(host.textContent).toContain("该设定已有新版本");
    expect(document.querySelector<HTMLButtonElement>('[aria-label="保存设定"]')?.disabled).toBe(true);
    client.clear();
});
test("asset edit barrier submits the frozen version without starting image generation", async () => {
    const write = spyOn(api, "updateDramaCast").mockResolvedValue({ cast: { ...scene, revision: 4, imagePrompt: "本地新大厅" } });
    const generate = spyOn(api, "regenerateDramaCast");
    const { client, barrier } = await castForm();
    await typeText("生成提示词", "本地新大厅");
    await act(async () => barrier.flush());
    expect(write.mock.calls[0][2]).toMatchObject({ expectedRevision: 3, imagePrompt: "本地新大厅" });
    expect(generate).not.toHaveBeenCalled();
    expect(barrier.changed()).toBe(false);
    client.clear();
});
test("platform asset form advances its baseline only from the command result", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["cast.edit"] } } });
    const write = spyOn(api, "updateDramaCastCommand").mockImplementation(
        async (_project, _id, input) =>
            ({
                command: { state: "applied" },
                cast: { ...scene, imagePrompt: input.imagePrompt, revision: input.expectedRevision! + 1 },
                supersededSinceApply: false,
            }) as api.DramaEditCommandResult,
    );
    const legacy = spyOn(api, "updateDramaCast").mockRejectedValue(new Error("禁止走旧版保存"));
    const generate = spyOn(api, "regenerateDramaCast");
    const { client, barrier } = await castForm();
    await typeText("生成提示词", "本地大厅一");
    await act(async () => barrier.flush());
    await typeText("生成提示词", "本地大厅二");
    await act(async () => barrier.flush());
    expect(write.mock.calls.map((call) => call[2].expectedRevision)).toEqual([3, 4]);
    expect(write.mock.calls.map((call) => call[2].imagePrompt)).toEqual(["本地大厅一", "本地大厅二"]);
    expect(write.mock.calls[0][2].commandId).not.toBe(write.mock.calls[1][2].commandId);
    expect(legacy).not.toHaveBeenCalled();
    expect(generate).not.toHaveBeenCalled();
    expect(barrier.changed()).toBe(false);
    client.clear();
});
test("platform superseded asset save retains dirty input for comparison", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["cast.edit"] } } });
    spyOn(api, "updateDramaCast").mockRejectedValue(new Error("禁止走旧版保存"));
    spyOn(api, "updateDramaCastCommand").mockResolvedValue({ command: { state: "applied" }, cast: { ...scene, revision: 5, imagePrompt: "别人的大厅" }, supersededSinceApply: true } as api.DramaEditCommandResult);
    const { client, barrier } = await castForm();
    await typeText("生成提示词", "本机待比较大厅");
    await act(async () => {
        await expect(barrier.flush()).rejects.toThrow("内容随后再次变化");
    });
    expect(document.querySelector<HTMLTextAreaElement>('textarea[aria-label="生成提示词"]')?.value).toBe("本机待比较大厅");
    expect(barrier.changed()).toBe(true);
    client.clear();
});
test("new episode modal keeps its opening revision and recovers an unknown creation", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["episode.create"] } } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const added = mock(() => {});
    const send = spyOn(api, "addDramaEpisodeCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ objectId: "original-episode", command: { state: "applied" } } as api.DramaStructureCommandResult);
    const render = async (revision: number) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <AddEpisodeModal open projectId="p" productionRevision={revision} nextNumber={2} defaultFormat="script" onClose={() => {}} onAdded={added} />
                    </App>
                </QueryClientProvider>,
            ),
        );
    await render(3);
    await typeText("本集原文", "第一场：大厅。主角走进来。");
    await render(9);
    await click("添加分集");
    expect(send.mock.calls[0][1].expectedProductionRevision).toBe(3);
    spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied" } as api.DramaCommandReceipt);
    await click("查询结果");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(added).toHaveBeenCalledWith("original-episode");
    client.clear();
});
test("episode deletion displays server confirmation and submits a fresh explicit confirmed command", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["episode.delete"] } } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const deleted = mock(() => {});
    const episode = { id: "e2", number: 2, title: "原分集", revision: 4, stats: { videoGenerated: 0 } } as api.DramaEpisodeRow;
    const send = spyOn(api, "deleteDramaEpisodeCommand")
        .mockImplementationOnce(async (_p, _e, input) => {
            throw new ApiError("请确认已有结果", {
                status: 409,
                reason: api.DRAMA_ERROR_REASON.episodeConfirmRequired,
                details: { admitted: false, commandState: "rejected", commandId: input.commandId, operation: "episode.delete", confirmText: "第 2 集" },
            });
        })
        .mockResolvedValue({ deleted: true, command: { state: "applied" } } as api.DramaStructureCommandResult);
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <EpisodeDeleteModal projectId="p" productionRevision={3} episode={episode} onClose={() => {}} onDeleted={deleted} />
                </App>
            </QueryClientProvider>,
        ),
    );
    await click("删除本集");
    await typeText("输入“第 2 集”确认删除", "第 2 集");
    await click("删除本集");
    expect(send.mock.calls[0][2].commandId).not.toBe(send.mock.calls[1][2].commandId);
    expect(send.mock.calls[1][2]).toMatchObject({ confirm: "第 2 集", expectedProductionRevision: 3, expectedRevision: 4 });
    expect(deleted).toHaveBeenCalledWith("e2");
    client.clear();
});
test("unreadable local drafts cannot be automatically overwritten or removed", async () => {
    setActiveUserScope("alice");
    const read = spyOn(dramaEditDraftStore, "read").mockRejectedValueOnce(new Error("read failed")).mockResolvedValue(null);
    const write = spyOn(dramaEditDraftStore, "write").mockResolvedValue(undefined);
    const remove = spyOn(dramaEditDraftStore, "remove").mockResolvedValue(undefined);
    function LocalEditor() {
        const draft = useDramaLocalEdit("p", "unread-editor", { revision: 3, text: "original" }, { revision: 3, text: "changed" }, true, () => {});
        return <>{draft.notice}</>;
    }
    await act(async () =>
        root.render(
            <App>
                <LocalEditor />
            </App>,
        ),
    );
    expect(read).toHaveBeenCalledTimes(1);
    expect(write).not.toHaveBeenCalled();
    expect(remove).not.toHaveBeenCalled();
    await click("重新读取本机草稿");
    expect(read).toHaveBeenCalledTimes(2);
    expect(write).toHaveBeenCalledTimes(1);
    expect(remove).not.toHaveBeenCalled();
});
test("closing and reopening unsaved episode text restores its original production version", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["episode.create"] } } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const closed = mock(() => {});
    const send = spyOn(api, "addDramaEpisodeCommand").mockResolvedValue({ objectId: "restored-new", command: { state: "applied" } } as api.DramaStructureCommandResult);
    const render = async (open: boolean, revision: number) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <AddEpisodeModal open={open} projectId="p-local-new" productionRevision={revision} nextNumber={2} defaultFormat="script" onClose={closed} onAdded={() => {}} />
                    </App>
                </QueryClientProvider>,
            ),
        );
    await render(true, 3);
    await typeText("本集原文", "待恢复的新一集正文。");
    await click("取消");
    expect(closed).toHaveBeenCalledTimes(1);
    expect(send).not.toHaveBeenCalled();
    await render(false, 3);
    await render(true, 9);
    await click("恢复并核对");
    expect(document.querySelector<HTMLTextAreaElement>('textarea[aria-label="本集原文"]')?.value).toBe("待恢复的新一集正文。");
    await click("添加分集");
    expect(send.mock.calls[0][1]).toMatchObject({ expectedProductionRevision: 3, text: "待恢复的新一集正文。" });
    client.clear();
});
test("reserved chapter editing saves only the chapter without creating or rewriting episodes", async () => {
    setActiveUserScope("alice");
    useUserStore.setState({ platformIdentity: true, features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["chapter.edit"] } } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    spyOn(api, "getDramaChapter").mockResolvedValue({ chapter: { id: "reserved-c", title: "预留章节", revision: 3, sourceText: "原文", wordCount: 2, position: 1 } });
    const chapter = spyOn(api, "updateDramaChapterCommand").mockResolvedValue({ command: { state: "applied" }, supersededSinceApply: false, chapter: { id: "reserved-c", revision: 4, sourceText: "修改的预留章" } } as api.DramaEditCommandResult);
    const episode = spyOn(api, "updateDramaEpisodeCommand");
    const rewrite = spyOn(api, "rewriteDramaEpisodeCommand");
    const create = spyOn(api, "addDramaEpisodeCommand");
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <SourceEditModal open projectId="p-reserved" episodeId="" episodeFormat="novel" chapter={{ id: "reserved-c", title: "预留章节" } as api.DramaChapterRef} onClose={() => {}} onSaved={() => {}} />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    await typeText("本集原文", "修改的预留章");
    await click("保存原文");
    expect(chapter.mock.calls[0][2]).toMatchObject({ expectedRevision: 3, text: "修改的预留章" });
    expect(episode).not.toHaveBeenCalled();
    expect(rewrite).not.toHaveBeenCalled();
    expect(create).not.toHaveBeenCalled();
    client.clear();
});
