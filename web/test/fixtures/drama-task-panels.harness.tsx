import { afterAll, afterEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaInboxItem, DramaJob, DramaSummary } from "@/services/api/drama";

const dom = new Window({ url: "https://studio.test/projects/work" });
for (const key of ["document", "navigator", "HTMLElement", "HTMLInputElement", "HTMLDivElement", "SVGElement", "Element", "Node", "Event", "MouseEvent", "ShadowRoot", "MutationObserver", "ResizeObserver"] as const)
    Object.defineProperty(globalThis, key, { configurable: true, value: dom[key] });
Object.assign(globalThis, { window: dom, getComputedStyle: dom.getComputedStyle.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { App } = await import("antd");
const { apiClient } = await import("@/services/api/request");
const { QueueBar } = await import("@/pages/projects/studio/queue-bar");
const { InboxPanel } = await import("@/pages/projects/studio/inbox-panel");
const { DramaFeedbackProvider, DramaFeedbackIssues, useDramaApp } = await import("@/pages/projects/studio/feedback-center");
const { jobCharge, jobLocationLabel, jobStatus, queueCounts } = await import("@/pages/projects/studio/job-presentation");
const host = document.body.appendChild(document.createElement("div"));
const root = createRoot(host);
const adapter = apiClient.defaults.adapter;
const reads: Array<Record<string, string>> = [];
let writes = 0;
const failed = { id: "j1", status: "failed", kind: "segment_video", label: "第 1 段", episodeId: "e1", shotId: "s1", error: "素材访问地址无效", settledPoints: "1097.0954", fundsState: "settled", attempt: 1, taskId: "t1" } as DramaJob;
const waiting = { id: "j2", status: "queued", kind: "segment_video", label: "第 2 段", queueState: "dependency", wait: "等待上一段视频尾帧", unattempted: true, attempt: 0, cancelable: true } as DramaJob;
const held = { ...waiting, id: "j3", kind: "segment_prompt", queueState: "held", wait: "旧任务未放行" } as DramaJob;
const counts = { running: 0, queued: 11, dependency: 6, held: 5, failed: 13, succeeded: 46 };
apiClient.defaults.adapter = async (config) => {
    if (config.method !== "get" || !config.url?.includes("/jobs")) {
        writes++;
        throw new Error("Only local job reads allowed");
    }
    reads.push(config.params);
    const data = config.url.endsWith("/jobs/j1")
        ? { job: failed, attempts: [{ status: "succeeded", taskId: "t1", task: { status: "succeeded", prompt: "视频原文提示词", resultText: "已返回视频", settledPoints: "1097.0954", fundsState: "settled", params: {} } }] }
        : { jobs: config.params?.episodeId === "e2" ? [held] : [failed, waiting] };
    return { data: { code: 0, data, msg: "" }, status: 200, statusText: "OK", headers: {}, config };
};
const click = (label: string, container: ParentNode = host) =>
    act(async () => {
        const item = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes(label));
        expect(item, label).toBeDefined();
        item!.click();
    });
const flush = async () =>
    act(async () => {
        await new Promise((r) => setTimeout(r, 30));
    });
afterEach(async () => {
    await act(async () => root.render(null));
    expect(writes).toBe(0);
});
afterAll(async () => {
    apiClient.defaults.adapter = adapter;
    await act(async () => root.unmount());
    dom.happyDOM.abort();
});

test("旧任务和依赖不计入可执行排队，不凭空补零或判定调用", () => {
    expect(queueCounts(counts)).toEqual({ running: 0, queued: 0, dependency: 6, held: 5 });
    expect(jobStatus(held)).toBe("held");
    expect(jobStatus(waiting)).toBe("dependency");
    expect(jobStatus({ ...failed, status: "running", cancelable: true })).toBe("submitted");
    expect(jobCharge(waiting, true)).toBe("尚未发起调用");
    expect(jobCharge({ ...waiting, unattempted: undefined }, true)).toBe("费用明细待同步");
    expect(jobCharge({ ...failed, fundsState: "released" }, true)).toBe("未计费");
    expect(jobCharge({ ...failed, fundsState: "pending" }, true)).toBe("待结算");
    expect(jobCharge({ ...failed, status: "succeeded", kind: "segment_prompt", settledPoints: "0.7342" }, true)).toBe("0.7342 积分");
    expect(jobLocationLabel({ ...failed, kind: "cast_image", castId: "prop", episodeId: undefined })).toBe("查看资产");
    expect(jobLocationLabel({ ...failed, episodeId: undefined })).toBeUndefined();
});

test("分集筛选独立读取，后处理失败保留模型成功记录和单笔积分", async () => {
    const query = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const summary = {
        project: { id: "work" },
        jobCounts: counts,
        production: {},
        episodes: [
            { id: "e1", number: 1, title: "甲" },
            { id: "e2", number: 2, title: "乙" },
        ],
    } as DramaSummary;
    let target: DramaJob | undefined;
    const render = async (episodeId: string) => {
        await act(async () =>
            root.render(
                <QueryClientProvider client={query}>
                    <QueueBar projectId="work" summary={summary} open episodeId={episodeId} onEpisodeChange={() => {}} onJump={(job) => (target = job)} />
                </QueryClientProvider>,
            ),
        );
        await flush();
    };
    await render("e2");
    expect(reads.at(-1)?.episodeId).toBe("e2");
    expect(host.textContent).toContain("旧任务未放行");
    await render("e1");
    expect(reads.at(-1)?.episodeId).toBe("e1");
    expect(host.textContent).not.toContain("旧任务未放行");
    expect(host.textContent).toContain("等待上一段视频尾帧");
    expect(host.textContent).toContain("尚未发起调用");
    expect(host.textContent).not.toContain("待制作");
    await click("第 1 段");
    await flush();
    const modal = document.querySelector(".drama-jobd")!;
    expect(modal.textContent).toContain("视频已生成，后处理失败");
    expect(modal.textContent).toContain("素材访问地址无效");
    expect(modal.textContent).toContain("1097.0954 积分");
    expect(modal.querySelector("details")).toBeNull();
    expect(modal.textContent).toContain("视频原文提示词");
    expect(modal.textContent).toContain("已返回视频");
    await click("查看片段", modal);
    expect(target?.shotId).toBe("s1");
    query.clear();
});

test("筛选不会引入其他类型或未展示范围的批量操作，可恢复视频引导到片段", async () => {
    const items = [
        { id: "i", kind: "cast_failed", title: "参考图一" },
        { id: "v", kind: "segment_failed", title: "片段一", media: "video", canReprocess: true },
        { id: "p", kind: "segment_failed", title: "提示词一", media: "prompt" },
        { id: "r", kind: "review", title: "待核对" },
        { id: "budget", kind: "execution_issue", title: "制作需要处理", detail: "run_budget_exhausted" },
    ] as DramaInboxItem[];
    const render = async (total: number) =>
        act(async () =>
            root.render(
                <InboxPanel
                    items={items}
                    total={total}
                    failureCount={3}
                    retryCounts={{ images: 1, videos: 1 }}
                    releasing={false}
                    onRetry={() => {
                        writes++;
                    }}
                    onOpen={() => {}}
                />,
            ),
        );
    await render(5);
    expect(host.textContent).toContain("整剧预算不足");
    expect(host.textContent).toContain("查看预算");
    expect(host.textContent).not.toContain("run_budget_exhausted");
    expect(host.textContent).not.toContain("重试");
    await click("分镜视频");
    expect(host.textContent).toContain("重新处理已有视频");
    expect(host.textContent).not.toContain("重试");
    await click("提示词失败");
    expect(host.textContent).toContain("提示词一");
    expect(host.textContent).not.toContain("待核对");
    await click("图片");
    expect(host.textContent).toContain("重试全剧失败图片（1 项）");
    expect(host.textContent).not.toContain("重试全剧失败视频");
    await render(7);
    expect(host.textContent).not.toContain("重试");
});

test("临时消息不累计，相同对象反馈覆盖，成功只消除该对象的失败", async () => {
    function Example() {
        const { message } = useDramaApp();
        return (
            <>
                <button onClick={() => message.error("字段不完整")}>字段</button>
                <button onClick={() => message.error({ key: "a", content: "甲失败" })}>甲错误</button>
                <button onClick={() => message.error({ key: "b", content: "乙失败" })}>乙错误</button>
                <button onClick={() => message.success({ key: "a", content: "甲完成" })}>甲成功</button>
                <DramaFeedbackIssues />
            </>
        );
    }
    await act(async () =>
        root.render(
            <App>
                <DramaFeedbackProvider scope="test">
                    <Example />
                </DramaFeedbackProvider>
            </App>,
        ),
    );
    await click("字段");
    expect(host.querySelector(".drama-task-feedback")).toBeNull();
    await click("甲错误");
    await click("甲错误");
    await click("乙错误");
    expect(host.querySelectorAll(".drama-task-feedback-item")).toHaveLength(2);
    await click("甲成功");
    expect(host.textContent).not.toContain("甲失败");
    expect(host.textContent).toContain("乙失败");
});

test("仅手动核对当前暂停的原请求，未决时不重发，找回原请求后隐藏入口", async () => {
    const { JobDetailModal } = await import("@/pages/projects/studio/job-detail");
    const { useUserStore } = await import("@/stores/use-user-store");
    const identity = useUserStore.getState().platformIdentity;
    const original = apiClient.defaults.adapter;
    const query = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: 3 } } });
    const job = { id: "paused", kind: "cast_image", status: "running", label: "场景图", taskId: "task-current" } as DramaJob;
    let task = { id: "task-old", status: "running", originalQueryPaused: true, params: {} };
    const checks: unknown[] = [];
    useUserStore.setState({ platformIdentity: true });
    apiClient.defaults.adapter = async (config) => {
        let data: unknown;
        if (config.method === "get" && config.url === "/dramas/work/jobs/paused") {
            data = { job, attempts: [{ status: "running", taskId: task.id, task }] };
        } else if (config.method === "post" && config.url === "/dramas/work/jobs/paused/reconcile-original") {
            checks.push(JSON.parse(config.data));
            if (checks.length === 2) task = { ...task, originalQueryPaused: false };
            data = { state: checks.length === 1 ? "unresolved" : "accepted" };
        } else {
            writes++;
            throw new Error("Unexpected route");
        }
        return { data: { code: 0, data, msg: "" }, status: 200, statusText: "OK", headers: {}, config };
    };
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={query}>
                    <App>
                        <JobDetailModal projectId="work" job={job} onClose={() => {}} />
                    </App>
                </QueryClientProvider>,
            ),
        );
        await flush();
        const modal = document.querySelector(".drama-jobd")!;
        expect(modal.textContent).not.toContain("核对原请求");
        task = { ...task, id: "task-current" };
        await act(async () => {
            await query.invalidateQueries();
        });
        await flush();
        expect(modal.textContent).toContain("核对原请求");
        expect(modal.textContent).toContain("核对会找回已受理的任务，或在确认未受理后关闭原请求。不会重新生成或扣费。");
        expect(checks).toEqual([]);
        await click("核对原请求", modal);
        await flush();
        expect(checks).toEqual([{ expectedTaskId: "task-current" }]);
        expect(modal.textContent).toContain("核对原请求");
        await click("核对原请求", modal);
        await flush();
        expect(checks).toEqual([{ expectedTaskId: "task-current" }, { expectedTaskId: "task-current" }]);
        expect(modal.textContent).not.toContain("核对原请求");
    } finally {
        await act(async () => root.render(null));
        apiClient.defaults.adapter = original;
        useUserStore.setState({ platformIdentity: identity });
        query.clear();
    }
});
