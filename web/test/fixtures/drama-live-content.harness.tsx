import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { DramaLiveContent as Content, DramaSummary } from "@/services/api/drama";

const dom = new Window({ url: "https://drama.example.test" });
for (const key of ["document", "navigator", "HTMLElement", "SVGElement", "Element", "Node", "Event", "MouseEvent", "ShadowRoot", "MutationObserver", "ResizeObserver"] as const)
    Object.defineProperty(globalThis, key, { configurable: true, value: dom[key] });
Object.assign(globalThis, { window: dom, getComputedStyle: dom.getComputedStyle.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });
const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider, useQuery } = await import("@tanstack/react-query");
const { DramaAttention } = await import("@/pages/projects/studio/attention-panel");
const { DramaLiveContent, liveJobMessage } = await import("@/components/drama/live-content");
const { dramaKeys } = await import("@/lib/drama/drama-query-keys");
const { apiClient } = await import("@/services/api/request");
const adapter = apiClient.defaults.adapter;
let writes = 0;
let content: Content = { jobs: [], hasMore: false };
apiClient.defaults.adapter = async (config) => {
    if (config.method !== "get") {
        writes++;
        throw new Error("write forbidden");
    }
    return { data: { code: 0, data: content, msg: "" }, status: 200, statusText: "OK", headers: {}, config };
};
afterAll(() => {
    apiClient.defaults.adapter = adapter;
    dom.happyDOM.abort();
});

test("production and canvas show shared incremental content, waiting and failures without writes", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const summary = { project: { id: "work" }, jobCounts: { running: 1 } } as DramaSummary;
    content = { jobs: [{ job: { id: "j", taskId: "t", kind: "cast_extract", status: "running", label: "第1集资产清单" } as Content["jobs"][number]["job"], items: [{ kind: "characters", title: "甲", text: "蓝衣" }] }], hasMore: false };
    const render = () =>
        root.render(
            <QueryClientProvider client={client}>
                <DramaLiveContent summary={summary} view="assets" />
                <DramaLiveContent summary={summary} view="canvas" />
            </QueryClientProvider>,
        );
    await act(async () => {
        render();
        await new Promise((r) => setTimeout(r, 30));
    });
    await act(async () => {
        await new Promise((r) => setTimeout(r, 30));
    });
    expect(host.querySelectorAll(".drama-live-item").length).toBe(2);
    expect(host.textContent).toContain("校验完成后自动保存");
    const first = host.querySelector(".drama-live-item");
    content = { ...content, jobs: [{ ...content.jobs[0], items: [...content.jobs[0].items, { kind: "props", title: "<script>alert(1)</script>", text: "钥匙" }] }] };
    await act(async () => {
        client.setQueryData(dramaKeys.resource("work", "live-content"), content);
        await new Promise((r) => setTimeout(r, 20));
    });
    expect(host.querySelectorAll(".drama-live-item").length).toBe(4);
    expect(host.querySelector(".drama-live-item")).toBe(first);
    expect(host.querySelector("script")).toBeNull();
    const waiting = { ...content.jobs[0], job: { ...content.jobs[0].job, status: "queued" as const, wait: "等待场景参考图" } };
    expect(liveJobMessage(waiting)).toBe("等待场景参考图");
    content = { ...content, jobs: [{ ...content.jobs[0], job: { ...content.jobs[0].job, status: "failed", error: "上游连接中断" } }] };
    await act(async () => {
        client.setQueryData(dramaKeys.resource("work", "live-content"), content);
        await new Promise((r) => setTimeout(r, 20));
    });
    expect(host.textContent).toContain("上游连接中断");
    expect(host.querySelectorAll(".drama-live-item").length).toBe(4);
    content = {
        ...content,
        jobs: [
            { ...waiting, job: { ...waiting.job, id: "waiting" }, items: [] },
            { ...content.jobs[0], items: [] },
        ],
    };
    await act(async () => {
        client.setQueryData(dramaKeys.resource("work", "live-content"), content);
        await new Promise((r) => setTimeout(r, 20));
    });
    expect(host.querySelector(".is-canvas")).toBeNull();
    expect(host.querySelector(".is-assets")).toBeNull();
    expect(writes).toBe(0);
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});

test("interrupted reads stay in one attention item and reread only affected content in this project", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity, gcTime: 0 } } });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const summary = { project: { id: "work" }, jobCounts: {}, inboxCount: 2 } as DramaSummary;
    const reads: string[] = [];
    let offline = true;
    const reader = (name: string) => async () => {
        reads.push(name);
        if (offline) throw new Error("offline");
        return { ...summary, inboxCount: 1 };
    };
    function Workspace() {
        const [open, setOpen] = useState(false);
        const current = useQuery({ queryKey: dramaKeys.summary("work"), initialData: summary, queryFn: reader("summary") });
        useQuery({ queryKey: dramaKeys.summary("other"), initialData: summary, queryFn: reader("other") });
        useQuery({
            queryKey: dramaKeys.jobs("work"),
            initialData: [],
            queryFn: async () => {
                reads.push("jobs");
                return [];
            },
        });
        return (
            <>
                <DramaAttention summary={current.data} open={open} onOpenChange={setOpen}>
                    <span>原有待处理项</span>
                </DramaAttention>
                <DramaLiveContent summary={current.data} view="script" />
                <main>剧本内容</main>
            </>
        );
    }
    const liveKey = dramaKeys.resource("work", "live-content");
    content = { jobs: [], hasMore: false };
    client.setQueryData(liveKey, content);
    const get = apiClient.defaults.adapter;
    apiClient.defaults.adapter = async (config) => {
        if (config.method !== "get") writes++;
        await reader("live")();
        return { data: { code: 0, data: content, msg: "" }, status: 200, statusText: "OK", headers: {}, config };
    };
    const badge = () => host.querySelector(".drama-attention-trigger b")?.textContent;
    const issue = () => document.querySelector('[aria-label="作品更新中断"]');
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <Workspace />
                </QueryClientProvider>,
            ),
        );
        const main = host.querySelector("main");
        await act(async () => {
            await client.refetchQueries({ queryKey: dramaKeys.summary("other") });
        });
        expect(badge()).toBe("2");
        await act(async () => {
            await client.refetchQueries({ queryKey: dramaKeys.summary("work") });
        });
        expect(badge()).toBe("3");
        await act(async () => {
            await client.refetchQueries({ queryKey: liveKey });
        });
        expect(badge()).toBe("3");
        expect(host.querySelector("main")).toBe(main);
        expect(host.querySelector(".drama-live-content, .drama-workspace-alert, [role=alert]")).toBeNull();
        expect(issue()).toBeNull();
        await act(async () => host.querySelector<HTMLButtonElement>(".drama-attention-trigger")!.click());
        expect(issue()?.textContent).toContain("重新读取作品");
        expect(document.body.textContent).toContain("原有待处理项");
        reads.length = 0;
        offline = false;
        await act(async () => {
            issue()!.querySelector("button")!.click();
            await new Promise((resolve) => setTimeout(resolve, 30));
        });
        expect(reads.sort()).toEqual(["live", "summary"]);
        expect(issue()).toBeNull();
        expect(badge()).toBe("1");
        expect(host.querySelector("main")).toBe(main);
        offline = true;
        await act(async () => {
            await client.refetchQueries({ queryKey: liveKey });
        });
        expect(badge()).toBe("2");
        offline = false;
        await act(async () => {
            await client.refetchQueries({ queryKey: liveKey });
        });
        expect(badge()).toBe("1");
        expect(issue()).toBeNull();
        expect(writes).toBe(0);
    } finally {
        await act(async () => root.unmount());
        apiClient.defaults.adapter = get;
        client.clear();
        host.remove();
    }
});
