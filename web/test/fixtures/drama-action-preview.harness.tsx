import { afterAll, afterEach, beforeEach, expect, spyOn, mock, test } from "bun:test";
import { Window } from "happy-dom";
const dom = new Window({ url: "http://localhost/projects/p" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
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
const data = new Map<string, unknown>();
let quota = false;
let readFailure = false;
let removeFailure = false;
let delayWriteNumber = 0,
    writeCount = 0,
    finishWrite: (() => void) | undefined;
let delayReadKey = "",
    finishRead: ((value: unknown) => void) | undefined;
const localforage = (await import("localforage")).default;
localforage.createInstance = () =>
    ({
        getItem: async (key: string) => {
            if (readFailure) throw new Error("storage read failure");
            if (key === delayReadKey) {
                delayReadKey = "";
                return new Promise((resolve) => {
                    finishRead = resolve;
                });
            }
            return data.get(key) ?? null;
        },
        setItem: async (key: string, value: unknown) => {
            if (quota) throw new Error("quota");
            data.set(key, value);
            writeCount++;
            if (writeCount === delayWriteNumber)
                await new Promise<void>((resolve) => {
                    finishWrite = resolve;
                });
            return value;
        },
        removeItem: async (key: string) => {
            if (removeFailure) throw new Error("storage remove failure");
            data.delete(key);
        },
        iterate: async (callback: (value: unknown, key: string) => void) => {
            for (const [key, value] of data) callback(value, key);
        },
    }) as LocalForage;
const { act, useState } = await import("react");
const { MemoryRouter } = await import("react-router");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const api = await import("../../src/services/api/drama");
const { ApiError } = await import("../../src/services/api/request");
const { useDramaActionPreview } = await import("../../src/pages/projects/studio/action-preview");
const { CastBatchGenerate } = await import("../../src/pages/projects/studio/cast-batch-generate");
const { useDramaTextCommand } = await import("../../src/pages/projects/studio/text-command");
const { useCastCreateCommand } = await import("../../src/pages/projects/studio/cast-create-command");
const { ProductionActionPreview } = await import("../../src/pages/projects/studio/production-action-preview");
const { App } = await import("antd");
const input: api.DramaActionPreviewInput = {
    operation: "segment.generate",
    target: { episodeId: "e", segments: [0] },
    input: { onlySelected: true },
    expectedProductionRevision: 2,
    expectedEpisodeRevision: 3,
    expectedSegments: [{ id: "s", index: 0, revision: 4 }],
    dispatchPolicy: "selected_only",
};
const quote = { previewId: "preview-1", allowed: true, dependencies: [], pricing: { state: "quoted", kind: "quoted_media", quotedPoints: "10", includesText: false } } as unknown as api.DramaActionPreview;
let host: HTMLDivElement,
    root: ReturnType<typeof createRoot>,
    client: InstanceType<typeof QueryClient>,
    submitted = 0;
function Page() {
    const action = useDramaActionPreview("p", "segment:s", input, () => {
        submitted++;
    });
    return (
        <>
            {action.notice}
            <button disabled={!action.canExecute} onClick={() => void action.execute().catch(() => {})}>
                Generate
            </button>
        </>
    );
}
beforeEach(async () => {
    readFailure = false;
    removeFailure = false;
    delayWriteNumber = 0;
    writeCount = 0;
    finishWrite = undefined;
    delayReadKey = "";
    finishRead = undefined;
    quota = false;
    submitted = 0;
    setActiveUserScope("alice");
    useUserStore.setState({
        user: { id: "alice" } as never,
        workspaceContext: { userId: "alice", workspaceId: "personal", workspaceKind: "personal", workspaceName: "", membershipGeneration: 1, supported: true },
        features: {
            ...useUserStore.getState().features,
            dramaEditor: {
                contractVersion: 1,
                previewOperations: ["segment.generate"],
                commandOperations: [],
                scopedOperations: [],
                versionedEdits: false,
                commandReceipts: false,
                actionPreview: false,
                scopedDispatch: false,
                budgetedPromptRewrite: false,
                budgetedCanvasGeneration: false,
            },
        },
    });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    mock.restore();
    data.clear();
});
afterAll(() => dom.happyDOM.abort());
async function render() {
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <Page />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
}
async function click(label: string) {
    const button = [...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label);
    expect(button).toBeDefined();
    await act(async () => button!.click());
}
test("production and canvas coalesce segment model changes and never show a superseded quote", async () => {
    const preview = spyOn(api, "previewDramaAction").mockImplementation(async (_, req) => ({
        ...quote,
        pricing: { ...quote.pricing, quotedPoints: req.input.videoModel?.modelKey === "first" ? "44" : "88" },
    }));
    const send = spyOn(api, "executeDramaAction");
    function Segment({ model, slot }: { model: string; slot: string }) {
        const action = useDramaActionPreview("p", slot, { ...input, input: { ...input.input, videoModel: { channelId: "oceanway-platform", modelKey: model } } }, () => {});
        return <button disabled={!action.canExecute}>{action.quoteLabel}</button>;
    }
    const paint = async (model: string) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <Segment model={model} slot="segment:s" />
                    <Segment model={model} slot="production:segment.generate" />
                </QueryClientProvider>,
            ),
        );
    const tick = async (ms: number) => act(async () => new Promise<void>((resolve) => setTimeout(resolve, ms)));
    await paint("first");
    await tick(30);
    expect(host.textContent).toBe("本次预计 44 积分本次预计 44 积分");
    await paint("intermediate");
    await paint("final");
    expect(host.textContent).not.toContain("44");
    expect(host.querySelectorAll("button:disabled").length).toBe(2);
    await tick(160);
    await tick(30);
    expect(host.textContent).toBe("本次预计 88 积分本次预计 88 积分");
    expect(preview.mock.calls.map(([, req]) => req.input.videoModel?.modelKey)).toEqual(["first", "final"]);
    expect(send).not.toHaveBeenCalled();
});
test("remaining estimate follows the saved plan, never an older version or an invented zero", async () => {
    const { DramaRemainingCost } = await import("../../src/pages/projects/studio/remaining-cost");
    const plan = { version: "current", images: 1, prompts: 1, videos: 1, seconds: 0, unplannedEpisodes: 1, unresolved: 0, inProgress: 1 };
    const estimate = spyOn(api, "getDramaRemainingEstimate").mockResolvedValue({ ...plan, breakdown: { total: "85", text: "1", images: "4", videos: "80" } });
    const paint = async (props: api.DramaRemainingEstimate) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <DramaRemainingCost projectId="p" plan={props} />
                </QueryClientProvider>,
            ),
        );
    await paint(plan);
    await act(async () => new Promise<void>((resolve) => setTimeout(resolve, 20)));
    expect(host.textContent).toContain("已知项约 85 积分");
    await paint({ ...plan, version: "edited" });
    expect(host.textContent).not.toContain("85");
    await paint({ ...plan, version: "unknown", images: 0, prompts: 0, videos: 0 });
    expect(host.textContent).toContain("待补全制作清单");
    expect(estimate).toHaveBeenCalledTimes(1);
});

test("loading performs a free preview, only explicit generation sends its exact quote intent", async () => {
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const execute = spyOn(api, "executeDramaAction").mockImplementation(async (_project, body) => {
        expect(data.size).toBe(1);
        expect(body.previewId).toBe("preview-1");
        expect(body.expectedSegments).toEqual(input.expectedSegments);
        return { state: "accepted" } as api.DramaCommandReceipt;
    });
    await render();
    expect(preview).toHaveBeenCalled();
    expect(execute).not.toHaveBeenCalled();
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    await click("Generate");
    expect(execute).toHaveBeenCalledTimes(1);
    expect(submitted).toBe(1);
    expect(data.size).toBe(0);
});
test("storage quota failure prevents submission", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const execute = spyOn(api, "executeDramaAction");
    await render();
    quota = true;
    await click("Generate");
    expect(execute).not.toHaveBeenCalled();
    expect(host.textContent).toContain("无法保存提交记录");
    expect(host.textContent).not.toContain("quota");
});
test("unknown execution is recovered by the original receipt without another generation", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const execute = spyOn(api, "executeDramaAction").mockRejectedValue(new Error("unknown"));
    await render();
    await click("Generate");
    const commandId = execute.mock.calls[0][1].commandId;
    const recover = spyOn(api, "getDramaCommand").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await click("查询状态");
    expect(recover.mock.calls[0]).toEqual([commandId, "p"]);
    expect(execute).toHaveBeenCalledTimes(1);
    expect(submitted).toBe(1);
});
test("missing precise operation capability keeps generation protected", async () => {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: [] } } });
    const preview = spyOn(api, "previewDramaAction");
    await render();
    expect(preview).not.toHaveBeenCalled();
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "Generate")?.disabled).toBe(true);
});
test("confirmed stale preview rejection refreshes and retries once during the same click", async () => {
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    let first = true;
    const execute = spyOn(api, "executeDramaAction").mockImplementation(async (_p, input) => {
        if (first) {
            first = false;
            throw new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale", details: { admitted: false, commandState: "rejected", commandId: input.commandId, operation: input.operation } });
        }
        return { state: "accepted" } as api.DramaCommandReceipt;
    });
    await render();
    await click("Generate");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    expect(host.textContent).not.toContain("提交结果待确认");
    expect(data.size).toBe(0);
    expect(preview.mock.calls.length).toBeGreaterThan(1);
    expect(execute).toHaveBeenCalledTimes(2);
    expect(execute.mock.calls[0][1].commandId).not.toBe(execute.mock.calls[1][1].commandId);
    expect(execute.mock.calls[0][1].expectedSegments).toEqual(execute.mock.calls[1][1].expectedSegments);
    expect(submitted).toBe(1);
});
test("intent conflict retains the original command instead of making a new attempt", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    spyOn(api, "executeDramaAction").mockRejectedValue(new ApiError("意图冲突", { status: 409, reason: "drama_command_intent_conflict" }));
    await render();
    await click("Generate");
    expect(host.textContent).toContain("提交结果待确认");
    expect(data.size).toBe(1);
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "Generate")?.disabled).toBe(true);
});
test("a rejected receipt is not presented or counted as accepted", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    spyOn(api, "executeDramaAction").mockResolvedValue({ state: "rejected", result: { error: "declined" } } as api.DramaCommandReceipt);
    await render();
    await click("Generate");
    expect(submitted).toBe(0);
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("未能提交");
});
test("asset batch skips locked items and never resubmits an accepted item after partial failure", async () => {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["cast.regenerate"] } } });
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    let bCalls = 0;
    const execute = spyOn(api, "executeDramaAction").mockImplementation(async (_project, body) => {
        if (body.target.castId === "b" && bCalls++ === 0) throw new Error("unknown second");
        return { state: "accepted" } as api.DramaCommandReceipt;
    });
    const cast = [
        { id: "a", name: "角色A", revision: 1, imageStatus: "draft", locked: false },
        { id: "b", name: "角色B", revision: 1, imageStatus: "draft", locked: false },
        { id: "locked", name: "锁定角色", revision: 1, imageStatus: "ready", locked: true },
    ] as api.DramaCast[];
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <CastBatchGenerate projectId="p" productionRevision={2} cast={cast} restyleSegments={false} title="批量生成" onClose={() => {}} onChanged={() => {}} />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    const clickAnywhere = async (label: string) => {
        const button = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label);
        expect(button).toBeDefined();
        await act(async () => button!.click());
    };
    expect(document.body.textContent).toContain("跳过 1 项锁定或处理中内容");
    await clickAnywhere("提交已就绪的2项");
    expect(execute.mock.calls.map((call) => call[1].target.castId)).toEqual(["a", "b"]);
    spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not found", { status: 404 }));
    await clickAnywhere("查询状态");
    await clickAnywhere("继续本次提交");
    expect(execute.mock.calls.map((call) => call[1].target.castId)).toEqual(["a", "b", "b"]);
    expect(execute.mock.calls[1][1].commandId).toBe(execute.mock.calls[2][1].commandId);
});
function TextPage() {
    const command = useDramaTextCommand("p", "text", () => {
        submitted++;
    });
    return (
        <>
            {command.notice}
            <button
                disabled={!command.ready || command.pending}
                onClick={() =>
                    void command.submit({ operation: "segment.prompts", episodeId: "e", input: { expectedProductionRevision: 2, expectedEpisodeRevision: 3, segments: [0], expectedSegments: [{ id: "s", index: 0, revision: 4 }] } }).catch(() => {})
                }
            >
                Write
            </button>
        </>
    );
}
async function renderText() {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["segment.prompts"], previewOperations: ["segment.prompts"] } } });
    spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, pricing: { state: "partial", kind: "usage_dependent_text", includesText: true }, canAdmitAllAtOnce: false });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <TextPage />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
}
test("text slot submission persists the read revisions and recovers one original command", async () => {
    const send = spyOn(api, "writeDramaSegmentPromptsCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ queued: 1, jobIds: ["j"], episodeRevision: 4, command: { state: "accepted" } } as api.DramaTextCommandAccepted);
    await renderText();
    await click("Write");
    expect(data.size).toBe(1);
    spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not found", { status: 404 }));
    await click("查询状态");
    await click("继续本次提交");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(send.mock.calls[0][2].expectedSegments).toEqual([{ id: "s", index: 0, revision: 4 }]);
    expect(send.mock.calls[0][2].previewId).toBe("preview-1");
    expect(host.textContent).not.toContain("同一整剧预算");
    expect(host.textContent).not.toContain("0 积分");
    expect(submitted).toBe(1);
});
test("text command rejected receipt does not report queued work", async () => {
    spyOn(api, "writeDramaSegmentPromptsCommand").mockResolvedValue({ queued: 0, jobIds: [], episodeRevision: 3, command: { state: "rejected" } } as api.DramaTextCommandAccepted);
    await renderText();
    await click("Write");
    expect(submitted).toBe(0);
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("未能提交");
});
test("text preflight refusal never persists or submits a new model command", async () => {
    const send = spyOn(api, "writeDramaSegmentPromptsCommand");
    await renderText();
    spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, allowed: false, dependencies: [{ objectId: "p", reason: "run_budget_exhausted", message: "整剧预算不足" }] });
    await click("Write");
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("整剧预算不足");
});
test("automatic text preview is free and its partial usage quote is bound to the explicit command", async () => {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["episode.rewrite"], previewOperations: ["episode.rewrite"] } } });
    const intent = { operation: "episode.rewrite" as const, episodeId: "e", input: { revision: 3, scope: "prompts" as const, prompt: { model: { modelKey: "text" } }, expectedProductionRevision: 2 } };
    function Rewrite() {
        const action = useDramaTextCommand("p", "rewrite", () => {}, intent);
        return (
            <>
                {action.notice}
                <button disabled={!action.ready || !action.previewReady} onClick={() => void action.submit(intent).catch(() => {})}>
                    Rewrite
                </button>
            </>
        );
    }
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, pricing: { state: "partial", kind: "usage_dependent_text", includesText: true }, canAdmitAllAtOnce: false });
    const send = spyOn(api, "rewriteDramaEpisodeCommand").mockResolvedValue({ queued: 1, jobIds: ["job"], command: { state: "accepted" } } as api.DramaTextCommandAccepted);
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <Rewrite />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    expect(preview).toHaveBeenCalledTimes(1);
    expect(preview.mock.calls[0][1]).toMatchObject({ operation: "episode.rewrite", expectedEpisodeRevision: 3, input: { onlySelected: true, rewrite: { revision: 3, scope: "prompts" } } });
    expect(send).not.toHaveBeenCalled();
    await click("Rewrite");
    expect(send.mock.calls[0][2]).toMatchObject({ previewId: "preview-1", revision: 3, expectedProductionRevision: 2 });
    expect(preview).toHaveBeenCalledTimes(1);
    expect(host.textContent).not.toContain("0 积分");
});
function CastCreatePage() {
    const command = useCastCreateCommand("p", () => {
        submitted++;
    });
    return (
        <>
            {command.notice}
            <button disabled={!command.canSubmit} onClick={() => void command.submit({ kind: "scene", name: "大厅", appearance: "空旷大厅" }).catch(() => {})}>
                Create
            </button>
        </>
    );
}
async function renderCastCreate() {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["cast.create"] } } });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <CastCreatePage />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
}
test("cast creation recovers the original object without creating a second asset", async () => {
    const send = spyOn(api, "createDramaCastCommand").mockRejectedValue(new Error("unknown"));
    await renderCastCreate();
    await click("Create");
    const id = send.mock.calls[0][1].commandId;
    spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied", result: { castId: "original" } } as api.DramaCommandReceipt);
    spyOn(api, "listDramaCast").mockResolvedValue({ cast: [{ id: "original", name: "大厅" } as api.DramaCast] });
    await click("查询状态");
    expect(send).toHaveBeenCalledTimes(1);
    expect(id).toBeTruthy();
    expect(submitted).toBe(1);
    expect(data.size).toBe(0);
});
test("cast creation persists the original exact input before explicit retry", async () => {
    const send = spyOn(api, "createDramaCastCommand")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ id: "c1", command: { state: "applied" } } as api.DramaCast & { command: api.DramaCommandReceipt });
    await renderCastCreate();
    await click("Create");
    spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not found", { status: 404 }));
    await click("查询状态");
    await click("继续本次提交");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
    expect(submitted).toBe(1);
});
test("unreadable original action storage never permits replacing a possibly accepted command", async () => {
    readFailure = true;
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const execute = spyOn(api, "executeDramaAction");
    await render();
    expect(preview).not.toHaveBeenCalled();
    expect(execute).not.toHaveBeenCalled();
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "Generate")?.disabled).toBe(true);
    readFailure = false;
    await click("重新读取记录");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    expect(preview).toHaveBeenCalled();
    expect(execute).not.toHaveBeenCalled();
});
function ProductionHost(props: Parameters<typeof ProductionActionPreview>[0]) {
    const [open, setOpen] = useState(true);
    return open ? (
        <ProductionActionPreview
            {...props}
            onClose={() => {
                setOpen(false);
                props.onClose();
            }}
        />
    ) : null;
}
async function renderProduction(input: api.DramaActionPreviewInput & { operation: "media.release" | "retry_failed" }, onClose: () => void = () => {}) {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["media.release", "retry_failed"] } } });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <ProductionHost
                        projectId="p"
                        input={input}
                        episodeNames={new Map([["e", "第 1 集 · 合成"]])}
                        onClose={onClose}
                        onSubmitted={() => {
                            submitted++;
                        }}
                    />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
}
async function clickProduction(label: string) {
    const button = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label);
    expect(button).toBeDefined();
    await act(async () => button!.click());
}
test("production controls keep release preview identical to the command adapter", async () => {
    const { DramaProductionControls } = await import("../../src/components/drama/production-controls");
    const summary = { project: { id: "p" }, production: { revision: 7, status: "waiting", settings: { mediaMode: "manual" } }, episodes: [{ id: "e", number: 1, revision: 4, nextAction: { action: "prepare_assets" } }] } as api.DramaSummary;
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["media.release"] } } });
    spyOn(api, "getDrama").mockResolvedValue(summary);
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, allowed: false, dependencies: [{ reason: "run_budget_exhausted", message: "budget", objectId: "p" }] });
    const send = spyOn(api, "executeDramaAction");
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <MemoryRouter>
                        <DramaProductionControls summary={summary} episodeId="e" onOpenFinal={() => {}} />
                    </MemoryRouter>
                </App>
            </QueryClientProvider>,
        ),
    );
    await clickProduction("补齐本集资产");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 30)));
    expect(preview.mock.calls[0][1]).toEqual({
        operation: "media.release",
        target: {},
        expectedProductionRevision: 7,
        dispatchPolicy: "selected_only",
        input: { onlySelected: false, release: { target: "assets", episodeIds: ["e"], expectedEpisodes: [{ id: "e", revision: 4 }] } },
    });
    expect(send).not.toHaveBeenCalled();
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("补齐本集资产"))?.disabled).toBe(false);
    expect(host.textContent).not.toContain("收起");
});
test("production known rejection closes submission state without a recovery lock", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockImplementation(async (_project, body) => {
        throw new ApiError("rejected", { status: 409, reason: "drama_preview_stale", details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: body.operation } });
    });
    let closed = 0;
    await renderProduction(
        { operation: "media.release", target: {}, input: { onlySelected: false, release: { target: "assets", episodeIds: ["e"], expectedEpisodes: [{ id: "e", revision: 4 }] } }, expectedProductionRevision: 2, dispatchPolicy: "selected_only" },
        () => {
            closed++;
        },
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 30)));
    expect(send).toHaveBeenCalledTimes(2);
    expect(closed).toBe(1);
    expect(data.size).toBe(0);
    expect(document.querySelector(".drama-submission-banner") === null).toBe(true);
});
test("canvas structural save keeps acknowledged shot IDs when the following read fails", async () => {
    const { saveDramaCanvasBinding } = await import("@/services/drama-canvas-edit");
    const { createCanvasNode, createStoryboardRow } = await import("@/lib/canvas/canvas-project-domain");
    const { dramaShotRow } = await import("@/lib/canvas/drama-canvas-projection");
    const { CanvasNodeType } = await import("@/types/canvas");
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, commandOperations: ["shot.insert", "shot.edit"] } } });
    const shot = { id: "first", segmentIndex: 0, durationMs: 5000, action: "开门", dialogue: "", shotSize: "", camera: "", imagePrompt: "", videoPrompt: "" } as api.DramaShot;
    const original = dramaShotRow(shot, 0, new Map());
    const local = createStoryboardRow(2, { id: "local", plotDescription: "走出去", durationSeconds: 5 });
    const node = createCanvasNode(
        CanvasNodeType.Script,
        { x: 0, y: 0 },
        { storyboard: { rows: [original, local] } as never, dramaBinding: { projectId: "p", kind: "shots", id: "seg", episodeId: "ep", field: "shots", revision: 2, baseline: JSON.stringify([original]) } },
    );
    const current = { episode: { id: "ep", revision: 2 }, segments: [{ id: "seg", index: 0, revision: 3 }], shots: [shot] } as api.DramaEpisodeDetail;
    const read = spyOn(api, "getDramaEpisode").mockResolvedValueOnce(current).mockRejectedValueOnce(new Error("read interrupted"));
    const insert = spyOn(api, "insertDramaShotCommand").mockResolvedValue({ objectId: "saved", episodeRevision: 3, segmentRevision: 4, command: { state: "applied" } } as api.DramaStructureCommandResult);
    const checkpoint = (saved: import("@/services/drama-canvas-edit").DramaCanvasSaveCheckpoint) => {
        node.metadata!.dramaBinding!.baseline = saved.value;
        node.metadata!.dramaBinding!.revision = saved.revision;
        if (saved.rowIdChange) node.metadata!.storyboard!.rows = node.metadata!.storyboard!.rows.map((row) => (row.id === saved.rowIdChange!.from ? { ...row, id: saved.rowIdChange!.to } : row));
    };
    await expect(saveDramaCanvasBinding(node, checkpoint)).rejects.toThrow("read interrupted");
    expect(node.metadata!.storyboard!.rows[1].id).toBe("drama-shot:saved");
    expect(node.metadata!.dramaBinding!.revision).toBe(3);
    read.mockResolvedValue({ ...current, episode: { ...current.episode, revision: 3 }, segments: [{ ...current.segments[0], revision: 4 }], shots: [shot, { ...shot, id: "saved", action: "" }] });
    spyOn(api, "previewDramaSaveImpact").mockResolvedValue({ allowed: true, previewId: "save" } as never);
    const write = spyOn(api, "updateDramaShotCommand").mockResolvedValue({ episodeRevision: 4, segmentRevision: 5, receipt: { episodeRevision: 4, segmentRevision: 5 }, command: { state: "applied" } } as api.DramaEditCommandResult);
    await saveDramaCanvasBinding(node, checkpoint);
    expect(insert).toHaveBeenCalledTimes(1);
    expect(write.mock.calls[0][1]).toBe("saved");
    expect(write.mock.calls[0][2]).toMatchObject({ action: "走出去", expectedEpisodeRevision: 3, expectedSegmentRevision: 4 });
});
test("explicit release previews and sends its frozen scope once without another confirmation", async () => {
    const input = {
        operation: "media.release" as const,
        target: {},
        input: { onlySelected: false, release: { target: "episodes" as const, episodeIds: ["e"], expectedEpisodes: [{ id: "e", revision: 3 }] } },
        expectedProductionRevision: 2,
        dispatchPolicy: "selected_only" as const,
    };
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({
        ...quote,
        scope: {},
        effects: { quotedSubtotalPoints: "10" },
        warnings: [{ objectId: "e", reason: "text_pending", message: "后续文字仍按实际用量结算" }],
        pricing: { state: "partial", kind: "dependent_media", includesText: true },
        canAdmitAllAtOnce: false,
    });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await renderProduction(input);
    expect(preview.mock.calls[0][1]).toEqual(input);
    expect(send).toHaveBeenCalledTimes(1);
    expect(document.body.textContent).not.toContain("已报价部分");
    expect(document.body.textContent).not.toContain("后续文字仍按实际用量结算");
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(send.mock.calls[0][1]).toMatchObject({ ...input, previewId: "preview-1" });
    expect(submitted).toBe(1);
});
test("explicit retry submits original recovery once without a zero-cost claim", async () => {
    const input = { operation: "retry_failed" as const, target: {}, input: { onlySelected: false, retry: { scope: "videos" as const } }, expectedProductionRevision: 2, dispatchPolicy: "selected_only" as const };
    spyOn(api, "previewDramaAction").mockResolvedValue({
        ...quote,
        scope: {
            actions: [
                { jobId: "j1", taskId: "t1", objectId: "s", episodeId: "e", kind: "segment_video", mode: "recover_original" },
                { jobId: "j2", objectId: "s2", episodeId: "e", kind: "segment_video", mode: "reprocess_result" },
            ],
        },
        pricing: { state: "not_applicable", kind: "original_request_recovery", includesText: false },
    });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await renderProduction(input);
    expect(send).toHaveBeenCalledTimes(1);
    expect(document.body.textContent).not.toContain("费用以最终结算为准");
    expect(document.body.textContent).not.toContain("0 积分");
    expect(send.mock.calls[0][1]).toMatchObject(input);
});
test("reopened production action recovers original scope and quote after unknown response", async () => {
    const input = { operation: "retry_failed" as const, target: {}, input: { onlySelected: false, retry: { scope: "videos" as const } }, expectedProductionRevision: 2, dispatchPolicy: "selected_only" as const };
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, scope: {} });
    const send = spyOn(api, "executeDramaAction")
        .mockRejectedValueOnce(new Error("unknown"))
        .mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await renderProduction(input);
    expect(send).toHaveBeenCalledTimes(1);
    await act(async () => root.render(null));
    await renderProduction({ ...input, input: { onlySelected: false, retry: { scope: "all" } }, expectedProductionRevision: 99, dispatchPolicy: "resume_project" });
    expect(send).toHaveBeenCalledTimes(1);
    expect(preview).toHaveBeenCalledTimes(1);
    spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not found", { status: 404 }));
    await clickProduction("查询状态");
    await clickProduction("继续本次提交");
    expect(send.mock.calls[0]).toEqual(send.mock.calls[1]);
});
async function renderKindBatch() {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["cast.regenerate_all", "cast.regenerate"] } } });
    const cast = [
        { id: "a", kind: "character", name: "主角", revision: 3 },
        { id: "look", kind: "character", name: "主角", lookName: "晚宴", parentId: "a", revision: 2 },
        { id: "b", kind: "character", name: "锁定角色", locked: true },
        { id: "c", kind: "character", name: "未填写角色" },
    ] as api.DramaCast[];
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <App>
                    <CastBatchGenerate
                        projectId="p"
                        kind="character"
                        productionRevision={2}
                        cast={cast}
                        restyleSegments
                        title="重做角色参考图"
                        onClose={() => {}}
                        onChanged={() => {
                            submitted++;
                        }}
                    />
                </App>
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
}
test("asset kind batch uses one server plan and one command with partial skip and failure results", async () => {
    const skipped = [{ objectId: "b", reason: "locked", message: "资产已锁定" }],
        failed = [{ objectId: "c", reason: "description", message: "外观描述缺失" }];
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({
        ...quote,
        scope: { castIds: ["a", "look"] },
        effects: { skipped, failed, marksStale: [{ id: "s" }], quotedSubtotalPoints: "12.5" },
        pricing: { state: "partial", kind: "dependent_media", includesText: false },
    });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted", result: { castIds: ["a", "look"], jobIds: ["j1", "j2"], skipped, failed, affectedSegments: [{ id: "s" }] } } as api.DramaCommandReceipt);
    await renderKindBatch();
    expect(preview.mock.calls[0][1]).toMatchObject({ operation: "cast.regenerate_all", input: { onlySelected: false, regenerateAll: { kind: "character", restyleSegments: true, dispatchPolicy: "selected_only" } } });
    expect(send).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain("已报价部分");
    expect(document.body.textContent).toContain("主角 · 晚宴");
    await clickProduction("确认重做所列资产");
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][1]).toMatchObject({ operation: "cast.regenerate_all", previewId: "preview-1", expectedProductionRevision: 2 });
    expect(document.body.textContent).toContain("已受理 2 项");
    expect(document.body.textContent).toContain("跳过 1 项");
    expect(document.body.textContent).toContain("未受理 1 项");
    expect(submitted).toBe(1);
});
test("unconfirmed legacy per-asset request blocks a new batch until its original command is recovered", async () => {
    const legacy = {
        operation: "cast.regenerate" as const,
        target: { castId: "a" },
        input: { onlySelected: true, restyleSegments: true },
        expectedProductionRevision: 1,
        expectedRevision: 2,
        dispatchPolicy: "selected_only" as const,
        commandId: "legacy-original",
        previewId: "legacy-preview",
    };
    data.set(JSON.stringify(["alice", "personal", "p", "cast:a"]), { projectId: "p", input: legacy });
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue({ ...quote, scope: { castIds: ["a"] }, effects: {} });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await renderKindBatch();
    expect(preview).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("还有 1 项生成结果待确认");
    spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not found", { status: 404 }));
    await clickProduction("查询状态");
    await clickProduction("继续本次提交");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][1]).toEqual(legacy);
    expect(preview.mock.calls.at(-1)?.[1].operation).toBe("cast.regenerate_all");
    expect(data.size).toBe(0);
});
test("late action storage read from the first object visit cannot overwrite reentered state", async () => {
    const key = JSON.stringify(["alice", "personal", "p", "segment:a"]);
    delayReadKey = key;
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    function Changing({ objectId }: { objectId: string }) {
        const action = useDramaActionPreview("p", objectId, input, () => {});
        return (
            <>
                {action.notice}
                <output>{action.pending ? "pending" : "clear"}</output>
            </>
        );
    }
    const mount = async (id: string) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <Changing objectId={id} />
                </QueryClientProvider>,
            ),
        );
    await mount("segment:a");
    expect(finishRead).toBeDefined();
    await mount("segment:b");
    await mount("segment:a");
    await act(async () => finishRead!({ projectId: "p", input: { ...input, commandId: "old-late", previewId: "old-preview" } }));
    expect(host.querySelector("output")?.textContent).toBe("clear");
    expect(host.textContent).not.toContain("提交结果待确认");
});
test("late text command read from another slot is not attached after slot reentry", async () => {
    const key = JSON.stringify(["alice", "personal", "p", "slot-a"]);
    delayReadKey = key;
    function Changing({ slot }: { slot: string }) {
        const command = useDramaTextCommand("p", slot, () => {});
        return (
            <>
                {command.notice}
                <output>{command.pending ? "pending" : "clear"}</output>
            </>
        );
    }
    const mount = async (slot: string) =>
        act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <Changing slot={slot} />
                </QueryClientProvider>,
            ),
        );
    await mount("slot-a");
    expect(finishRead).toBeDefined();
    await mount("slot-b");
    await mount("slot-a");
    await act(async () => finishRead!({ projectId: "p", commandId: "old-late", previewId: "old-preview", intent: { operation: "segment.prompts", episodeId: "old-episode", input: {} } }));
    expect(host.querySelector("output")?.textContent).toBe("clear");
    expect(host.textContent).not.toContain("提交结果待确认");
});
test("accepted generation does not immediately quote the same input again or show its busy refusal", async () => {
    const preview = spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce({ ...quote, warnings: [{ objectId: "p", reason: "project_still_running", message: "全剧仍在运行，本次只新增所选对象" }] })
        .mockResolvedValue({ ...quote, allowed: false, pricing: { state: "unavailable", kind: "quoted_media", includesText: false }, dependencies: [{ objectId: "s", reason: "cast_busy_or_locked", message: "资产已锁定或正在生成" }] });
    spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await render();
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    expect(host.textContent).not.toContain("全剧仍在运行");
    expect(host.textContent).not.toContain("同一整剧预算");
    await click("Generate");
    await act(async () => client.invalidateQueries({ queryKey: ["drama-action-preview"] }));
    expect(preview).toHaveBeenCalledTimes(1);
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    expect(host.textContent).not.toContain("锁定");
    expect(host.textContent).not.toContain("费用未完整");
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "Generate")?.disabled).toBe(true);
});
test("updated asset read stays quiet and a new completed revision can preview again", async () => {
    useUserStore.setState({ features: { ...useUserStore.getState().features, dramaEditor: { ...useUserStore.getState().features.dramaEditor!, previewOperations: ["cast.regenerate"] } } });
    const preview = spyOn(api, "previewDramaAction").mockImplementation(async (_p, value) =>
        value.expectedRevision === 4 ? { ...quote, allowed: false, pricing: { state: "unavailable", kind: "quoted_media", includesText: false }, dependencies: [{ objectId: "c", reason: "cast_busy_or_locked", message: "资产已锁定或正在生成" }] } : quote,
    );
    spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    function Asset({ revision }: { revision: number }) {
        const action = useDramaActionPreview("p", "cast:c", { operation: "cast.regenerate", target: { castId: "c" }, input: { onlySelected: true }, expectedRevision: revision, expectedProductionRevision: 2, dispatchPolicy: "selected_only" }, () => {});
        return (
            <>
                {action.notice}
                <button disabled={!action.canExecute} onClick={() => void action.execute()}>
                    Generate
                </button>
            </>
        );
    }
    const mount = async (revision: number) => {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <Asset revision={revision} />
                </QueryClientProvider>,
            ),
        );
        await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    };
    await mount(3);
    await click("Generate");
    await mount(4);
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    expect(host.textContent).not.toContain("锁定");
    expect(host.textContent).not.toContain("计费");
    await mount(5);
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    expect(preview).toHaveBeenCalledTimes(3);
    expect([...host.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent === "Generate")?.disabled).toBe(false);
});
test("inflight submission has no persistent notice or recovery actions", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    let finish!: (value: api.DramaCommandReceipt) => void;
    spyOn(api, "executeDramaAction").mockImplementation(
        () =>
            new Promise((resolve) => {
                finish = resolve;
            }),
    );
    await render();
    await click("Generate");
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
    expect(host.textContent).not.toContain("查询状态");
    expect(host.textContent).not.toContain("预计 10");
    await act(async () => finish({ state: "accepted" } as api.DramaCommandReceipt));
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
});
test("unknown and unavailable status checks never offer a fresh request", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockRejectedValue(new ApiError("internal upstream 503", { status: 503 }));
    await render();
    await click("Generate");
    expect(host.textContent).toContain("提交结果待确认");
    expect(host.textContent).not.toContain("继续本次提交");
    expect(host.textContent).not.toContain("503");
    const query = spyOn(api, "getDramaCommand").mockRejectedValue(new ApiError("not ready", { status: 503 }));
    await click("查询状态");
    expect(host.textContent).not.toContain("继续本次提交");
    expect(send).toHaveBeenCalledTimes(1);
    expect(data.size).toBe(1);
    query.mockResolvedValue({ state: "admitting" } as api.DramaCommandReceipt);
    await click("查询状态");
    expect(host.textContent).not.toContain("继续本次提交");
    expect(data.size).toBe(1);
});
test("an unavailable preview shows only its useful blocking reason and cannot execute", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue({
        ...quote,
        allowed: false,
        pricing: { state: "unavailable", kind: "quoted_media", includesText: false },
        dependencies: [{ objectId: "p", reason: "run_budget_exhausted", message: "run_budget_exhausted" }],
        warnings: [{ objectId: "p", reason: "project_still_running", message: "全剧仍在运行，本次只新增所选对象" }],
    });
    const send = spyOn(api, "executeDramaAction");
    await render();
    expect(host.textContent).toContain("整剧预算不足");
    expect(host.textContent).not.toContain("按实际用量计费");
    expect(host.textContent).not.toContain("run_budget");
    expect(host.textContent).not.toContain("全剧仍在运行");
    await click("Generate");
    expect(send).not.toHaveBeenCalled();
});
test("expired quote refreshes and submits once when terms are unchanged", async () => {
    const preview = spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce({ ...quote, expiresAt: "2020-01-01T00:00:00Z" })
        .mockResolvedValue({ ...quote, previewId: "renewed", expiresAt: "2099-01-01T00:00:00Z" });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await render();
    await click("Generate");
    expect(preview).toHaveBeenCalledTimes(2);
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][1].previewId).toBe("renewed");
    expect(host.textContent).not.toContain("再次");
});
test("expired preview with a changed price submits the same original intent without another click", async () => {
    spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce({ ...quote, expiresAt: "2020-01-01T00:00:00Z" })
        .mockResolvedValue({ ...quote, previewId: "changed", expiresAt: "2099-01-01T00:00:00Z", pricing: { ...quote.pricing, quotedPoints: "20" } });
    const send = spyOn(api, "executeDramaAction").mockResolvedValue({ state: "accepted" } as api.DramaCommandReceipt);
    await render();
    await click("Generate");
    expect(send).toHaveBeenCalledTimes(1);
    expect(send.mock.calls[0][1].previewId).toBe("changed");
    expect(send.mock.calls[0][1]).toMatchObject(input);
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
});
test("saved asset with temporarily unreadable list cannot expose resubmission", async () => {
    spyOn(api, "createDramaCastCommand").mockRejectedValue(new Error("unknown"));
    await renderCastCreate();
    await click("Create");
    spyOn(api, "getDramaCommand").mockResolvedValue({ state: "applied", result: { castId: "saved" } } as api.DramaCommandReceipt);
    spyOn(api, "listDramaCast").mockRejectedValue(new ApiError("missing", { status: 404 }));
    await click("查询状态");
    expect(host.textContent).not.toContain("继续本次提交");
    expect(data.size).toBe(1);
});
test("an expired preview remains blocked when its refreshed dependency is unavailable", async () => {
    spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce({ ...quote, expiresAt: "2020-01-01T00:00:00Z" })
        .mockResolvedValue({ ...quote, allowed: false, dependencies: [{ objectId: "s", reason: "run_budget_exhausted", message: "run_budget_exhausted" }], expiresAt: "2099-01-01T00:00:00Z" });
    const send = spyOn(api, "executeDramaAction");
    await render();
    await click("Generate");
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("整剧预算不足");
});
test("a source revision change while refreshing prevents a stale original intent submission", async () => {
    let finish!: (value: api.DramaActionPreview) => void;
    spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce({ ...quote, expiresAt: "2020-01-01T00:00:00Z" })
        .mockImplementation(
            () =>
                new Promise((resolve) => {
                    finish = resolve;
                }),
        );
    const send = spyOn(api, "executeDramaAction");
    let action!: ReturnType<typeof useDramaActionPreview>;
    function Changing({ revision }: { revision: number }) {
        action = useDramaActionPreview("p", "segment:s", { ...input, expectedEpisodeRevision: revision }, () => {});
        return action.notice;
    }
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <Changing revision={3} />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    let request!: Promise<unknown>;
    await act(async () => {
        request = action.execute().catch(() => {});
    });
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <Changing revision={4} />
            </QueryClientProvider>,
        ),
    );
    await act(async () => {
        finish({ ...quote, previewId: "refreshed" });
        await request;
    });
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("内容已变化");
});
test("repeated confirmed stale rejection retries only once and keeps no unknown command", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockImplementation(async (_project, body) => {
        throw new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale", details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: body.operation } });
    });
    await render();
    await click("Generate");
    expect(send).toHaveBeenCalledTimes(2);
    expect(data.size).toBe(0);
    expect(host.textContent).not.toContain("报价");
    expect(host.textContent).not.toContain("提交结果待确认");
});
test("stale attempt error without durable rejection proof preserves the original unknown command", async () => {
    const preview = spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockRejectedValue(new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale", details: { admitted: false } }));
    await render();
    await click("Generate");
    expect(send).toHaveBeenCalledTimes(1);
    expect(preview).toHaveBeenCalledTimes(1);
    expect(data.size).toBe(1);
    expect(host.textContent).toContain("提交结果待确认");
    expect(host.textContent).not.toContain("报价");
});
test("text confirmed stale rejection refreshes the same intent and retries once automatically", async () => {
    let first = true;
    const send = spyOn(api, "writeDramaSegmentPromptsCommand").mockImplementation(async (_project, _episode, body) => {
        if (first) {
            first = false;
            throw new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale", details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: "segment.prompts" } });
        }
        return { queued: 1, jobIds: ["j"], episodeRevision: 4, command: { state: "accepted" } } as api.DramaTextCommandAccepted;
    });
    await renderText();
    const preview = spyOn(api, "previewDramaAction")
        .mockResolvedValueOnce(quote)
        .mockResolvedValue({ ...quote, previewId: "refreshed-text" });
    await click("Write");
    expect(send).toHaveBeenCalledTimes(2);
    expect(preview).toHaveBeenCalledTimes(2);
    expect(send.mock.calls[0][2].commandId).not.toBe(send.mock.calls[1][2].commandId);
    expect(send.mock.calls[1][2]).toMatchObject({ previewId: "refreshed-text", expectedProductionRevision: 2, expectedEpisodeRevision: 3, expectedSegments: [{ id: "s", index: 0, revision: 4 }] });
    expect(data.size).toBe(0);
    expect(submitted).toBe(1);
    expect(host.querySelector(".drama-action-preview")?.textContent).toBe("");
});
test("text stale attempt without durable rejection proof never issues a replacement command", async () => {
    const send = spyOn(api, "writeDramaSegmentPromptsCommand").mockRejectedValue(new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale" }));
    await renderText();
    await click("Write");
    expect(send).toHaveBeenCalledTimes(1);
    expect(data.size).toBe(1);
    expect(host.textContent).toContain("提交结果待确认");
    expect(host.textContent).not.toContain("报价");
});
async function renderPrepared() {
    let action!: ReturnType<typeof useDramaActionPreview>;
    function Prepared() {
        action = useDramaActionPreview("p", "segment:s", null, () => {
            submitted++;
        });
        return action.notice;
    }
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <Prepared />
            </QueryClientProvider>,
        ),
    );
    await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    return () => action;
}
test("prepared action saves first then previews and submits the latest revisions in one operation", async () => {
    const events: string[] = [];
    const fresh = { ...input, expectedEpisodeRevision: 4, expectedSegments: [{ id: "s", index: 0, revision: 5 }] };
    const preview = spyOn(api, "previewDramaAction").mockImplementation(async (_project, value) => {
        events.push("preview");
        expect(value).toEqual(fresh);
        return quote;
    });
    const send = spyOn(api, "executeDramaAction").mockImplementation(async (_project, value) => {
        events.push("submit");
        expect(value).toMatchObject(fresh);
        return { state: "accepted" } as api.DramaCommandReceipt;
    });
    const action = await renderPrepared();
    expect(action().canPrepare).toBe(true);
    expect(preview).not.toHaveBeenCalled();
    await act(async () =>
        action().execute({
            prepare: async () => {
                events.push("save");
                return fresh;
            },
            assertCurrent: () => {},
        }),
    );
    expect(events).toEqual(["save", "preview", "submit"]);
    expect(send).toHaveBeenCalledTimes(1);
    expect(submitted).toBe(1);
    expect(data.size).toBe(0);
});
test("an unknown prepared action blocks another preparation and retains the original command", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockRejectedValue(new Error("unknown"));
    const action = await renderPrepared();
    const prepare = mock(async () => input);
    await act(async () =>
        action()
            .execute({ prepare })
            .catch(() => {}),
    );
    await act(async () =>
        action()
            .execute({ prepare })
            .catch(() => {}),
    );
    expect(prepare).toHaveBeenCalledTimes(1);
    expect(send).toHaveBeenCalledTimes(1);
    expect(data.size).toBe(1);
    expect(action().canPrepare).toBe(false);
});
test("prepared action rechecks the caller guard after the fresh preview before persistence", async () => {
    let unchanged = true;
    spyOn(api, "previewDramaAction").mockImplementation(async () => {
        unchanged = false;
        return quote;
    });
    const send = spyOn(api, "executeDramaAction");
    const action = await renderPrepared();
    await act(async () =>
        action()
            .execute({
                prepare: async () => input,
                assertCurrent: () => {
                    if (!unchanged) throw new Error("内容已变化，请重新操作");
                },
            })
            .catch(() => {}),
    );
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(0);
    expect(host.textContent).toContain("内容已变化");
});
test("an input change during persistence removes an unsent command instead of reporting an unknown submission", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction");
    const action = await renderPrepared();
    let unchanged = true;
    delayWriteNumber = 1;
    let request!: Promise<unknown>;
    await act(async () => {
        request = action()
            .execute({
                prepare: async () => input,
                assertCurrent: () => {
                    if (!unchanged) throw new Error("内容已变化，请重新操作");
                },
            })
            .catch(() => {});
    });
    expect(finishWrite).toBeDefined();
    expect(data.size).toBe(1);
    unchanged = false;
    await act(async () => {
        finishWrite!();
        await request;
    });
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(0);
    expect(action().pending).toBe(false);
    expect(host.textContent).toContain("本次未提交");
    expect(host.textContent).not.toContain("提交结果待确认");
});
test("failed local removal keeps an unsent command visible for explicit recovery", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction");
    const action = await renderPrepared();
    let unchanged = true;
    delayWriteNumber = 1;
    let request!: Promise<unknown>;
    await act(async () => {
        request = action()
            .execute({
                prepare: async () => input,
                assertCurrent: () => {
                    if (!unchanged) throw new Error("内容已变化，请重新操作");
                },
            })
            .catch(() => {});
    });
    unchanged = false;
    removeFailure = true;
    await act(async () => {
        finishWrite!();
        await request;
    });
    expect(send).not.toHaveBeenCalled();
    expect(data.size).toBe(1);
    expect(action().pending).toBe(true);
    expect(action().canPrepare).toBe(false);
    expect(host.textContent).toContain("提交结果待确认");
    expect(host.textContent).not.toContain("继续本次提交");
});
test("a canceled second attempt removes its unsent record after the first command was durably rejected", async () => {
    spyOn(api, "previewDramaAction").mockResolvedValue(quote);
    const send = spyOn(api, "executeDramaAction").mockImplementation(async (_project, body) => {
        throw new ApiError("报价已变化", { status: 409, reason: "drama_preview_stale", details: { admitted: false, commandState: "rejected", commandId: body.commandId, operation: body.operation } });
    });
    const action = await renderPrepared();
    let unchanged = true;
    delayWriteNumber = 2;
    let request!: Promise<unknown>;
    await act(async () => {
        request = action()
            .execute({
                prepare: async () => input,
                assertCurrent: () => {
                    if (!unchanged) throw new Error("内容已变化，请重新操作");
                },
            })
            .catch(() => {});
    });
    expect(finishWrite).toBeDefined();
    expect(send).toHaveBeenCalledTimes(1);
    unchanged = false;
    await act(async () => {
        finishWrite!();
        await request;
    });
    expect(send).toHaveBeenCalledTimes(1);
    expect(data.size).toBe(0);
    expect(action().pending).toBe(false);
    expect(host.textContent).toContain("本次未提交");
});
