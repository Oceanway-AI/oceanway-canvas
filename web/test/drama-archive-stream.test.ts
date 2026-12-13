import { afterEach, beforeEach, expect, test } from "bun:test";
import { zipSync } from "fflate";
import { apiClient } from "../src/services/api/request";
import { STUDIO_IDENTITY_VERSION } from "../src/lib/studio-identity";
import { getActiveUserScope, setActiveUserScope } from "../src/lib/user-scope";
import { DRAMA_ARCHIVE_IDLE_TIMEOUT, DRAMA_ARCHIVE_MEMORY_LIMIT, dramaArchiveFileName, exportDramaAssetPackage, exportDramaJianyingDraft } from "../src/services/drama-export";

const previous = {
    fetch: globalThis.fetch,
    window: Object.getOwnPropertyDescriptor(globalThis, "window"),
    document: Object.getOwnPropertyDescriptor(globalThis, "document"),
    baseURL: apiClient.defaults.baseURL,
    scope: getActiveUserScope(),
    createURL: URL.createObjectURL,
    revokeURL: URL.revokeObjectURL,
    timeout: globalThis.setTimeout,
};
let browser: { localStorage: { setItem: () => void }; setTimeout: typeof setTimeout; showSaveFilePicker?: (options: unknown) => Promise<unknown> };
let requests: Request[];
let errors: string[];
let downloads: { name: string; blob?: Blob }[];
let nextBlob: Blob | undefined;
const fixtureZip = () => zipSync({ "manifest.json": new TextEncoder().encode('{"fixture":true}') });
const start = () => exportDramaAssetPackage("project-a", { episodeIds: ["e1", "e2"], media: true, prompts: true }, (message) => errors.push(message));

beforeEach(() => {
    requests = [];
    errors = [];
    downloads = [];
    nextBlob = undefined;
    browser = { localStorage: { setItem() {} }, setTimeout: (() => 0) as unknown as typeof setTimeout };
    Object.defineProperty(globalThis, "window", { configurable: true, value: browser });
    Object.defineProperty(globalThis, "document", {
        configurable: true,
        value: {
            createElement: () => {
                const anchor = { href: "", download: "", click: () => downloads.push({ name: anchor.download, blob: nextBlob }) };
                return anchor;
            },
        },
    });
    setActiveUserScope("archive-owner");
    apiClient.defaults.baseURL = "https://studio.example.test/api";
    URL.createObjectURL = (blob) => {
        nextBlob = blob as Blob;
        return "blob:archive-test";
    };
    URL.revokeObjectURL = () => {};
});
afterEach(() => {
    setActiveUserScope(previous.scope);
    for (const key of ["window", "document"] as const) {
        if (previous[key]) Object.defineProperty(globalThis, key, previous[key]!);
        else Reflect.deleteProperty(globalThis, key);
    }
    globalThis.fetch = previous.fetch;
    globalThis.setTimeout = previous.timeout;
    apiClient.defaults.baseURL = previous.baseURL;
    URL.createObjectURL = previous.createURL;
    URL.revokeObjectURL = previous.revokeURL;
});

function respond(body: BodyInit | ReadableStream<Uint8Array>, headers: Record<string, string> = {}, status = 200) {
    globalThis.fetch = (async (input) => {
        requests.push(input as Request);
        return new Response(body, { status, headers: { "content-type": "application/zip", ...headers } });
    }) as typeof fetch;
}
function destination() {
    const state = { bytes: 0, writes: 0, active: 0, maxActive: 0, closed: false, aborted: false };
    browser.showSaveFilePicker = async () => ({
        createWritable: async () => ({
            write: async (chunk: Uint8Array) => {
                state.active++;
                state.maxActive = Math.max(state.maxActive, state.active);
                await Promise.resolve();
                state.bytes += chunk.byteLength;
                state.writes++;
                state.active--;
            },
            close: async () => {
                state.closed = true;
            },
            abort: async () => {
                state.aborted = true;
            },
        }),
    });
    return state;
}

test("installed Axios fetch adapter streams with actor, identity and credential headers intact", async () => {
    const zip = fixtureZip();
    respond(zip, { "content-length": String(zip.byteLength), "content-disposition": "attachment; filename*=UTF-8''%E5%89%A7%E6%9C%AC.zip" });
    const result = await start().completion;
    expect(result).toEqual({ status: "download_requested", bytes: zip.byteLength, mode: "memory" });
    expect(requests).toHaveLength(1);
    const request = requests[0];
    expect(request.url).toBe("https://studio.example.test/api/dramas/project-a/asset-package");
    expect(request.credentials).toBe("include");
    expect(request.redirect).toBe("error");
    expect(request.headers.get("X-Studio-Actor-ID")).toBe("archive-owner");
    expect(request.headers.get("X-Studio-Identity-Version")).toBe(STUDIO_IDENTITY_VERSION);
    expect(new URLSearchParams(await request.text()).getAll("episodeId")).toEqual(["e1", "e2"]);
    expect(downloads[0].name).toBe("剧本.zip");
    expect(await downloads[0].blob!.arrayBuffer()).toEqual(zip.buffer);
});

test("large archives write with backpressure and never create a complete Blob", async () => {
    const state = destination();
    const chunk = new Uint8Array(1024 * 1024);
    const footer = zipSync({});
    let remaining = 272;
    respond(
        new ReadableStream<Uint8Array>({
            pull(controller) {
                if (remaining-- > 0) controller.enqueue(chunk);
                else {
                    controller.enqueue(footer);
                    controller.close();
                }
            },
        }),
    );
    const result = await start().completion;
    expect(result).toEqual({ status: "saved", bytes: 272 * chunk.byteLength + footer.byteLength, mode: "file" });
    expect(state.bytes).toBe(272 * chunk.byteLength + footer.byteLength);
    expect(state.maxActive).toBe(1);
    expect(state.closed).toBe(true);
    expect(state.aborted).toBe(false);
    expect(downloads).toEqual([]);
    expect(nextBlob).toBeUndefined();
});

test("save picker cancellation makes zero network requests", async () => {
    browser.showSaveFilePicker = async () => {
        throw new DOMException("cancel", "AbortError");
    };
    respond(fixtureZip());
    expect(await start().completion).toEqual({ status: "cancelled" });
    expect(requests).toEqual([]);
    expect(errors).toEqual([]);
});

test("HTTP and JSON failures abort selected files and never download error envelopes", async () => {
    for (const status of [200, 409, 500]) {
        const state = destination();
        respond(JSON.stringify({ code: 409, reason: "drama_revision_conflict", msg: "分集版本已变化" }), { "content-type": "application/json" }, status);
        expect((await start().completion).status).toBe("failed");
        expect(errors.at(-1)).toBe("分集版本已变化");
        expect(state.closed).toBe(false);
        expect(state.aborted).toBe(true);
    }
    expect(downloads).toEqual([]);
});

test("truncated length and missing ZIP trailer abort without marking a file saved", async () => {
    for (const malformed of [new Uint8Array([0x50, 0x4b, 3, 4]), fixtureZip()]) {
        const state = destination();
        respond(malformed, malformed.byteLength > 4 ? { "content-length": String(malformed.byteLength + 1) } : {});
        expect((await start().completion).status).toBe("failed");
        expect(state.aborted).toBe(true);
        expect(state.closed).toBe(false);
    }
});

test("memory fallback rejects declared and undeclared oversized output with a local guard explanation", async () => {
    respond(fixtureZip(), { "content-length": String(DRAMA_ARCHIVE_MEMORY_LIMIT + 1) });
    expect((await start().completion).status).toBe("failed");
    expect(errors.at(-1)).toContain("浏览器的内存下载保护");
    const chunk = new Uint8Array(2 * 1024 * 1024);
    let remaining = 129;
    respond(
        new ReadableStream<Uint8Array>({
            pull(controller) {
                if (remaining-- > 0) controller.enqueue(chunk);
                else controller.close();
            },
        }),
    );
    expect((await start().completion).status).toBe("failed");
    expect(errors.at(-1)).toContain("256 MiB");
    expect(requests.at(-1)!.signal.aborted).toBe(true);
    expect(downloads).toEqual([]);
});

test("explicit cancellation interrupts a stalled read and aborts the partial file", async () => {
    const state = destination();
    respond(
        new ReadableStream<Uint8Array>({
            start(controller) {
                controller.enqueue(new Uint8Array([0x50, 0x4b, 3, 4]));
            },
        }),
    );
    const handle = start();
    await new Promise((resolve) => previous.timeout(resolve, 10));
    handle.cancel();
    expect(await handle.completion).toEqual({ status: "cancelled" });
    expect(requests.at(-1)!.signal.aborted).toBe(true);
    expect(state.aborted).toBe(true);
    expect(state.closed).toBe(false);
});

test("midstream transport failure aborts partial output and completion remains handled", async () => {
    const state = destination();
    let first = true;
    respond(
        new ReadableStream<Uint8Array>({
            pull(controller) {
                if (first) {
                    first = false;
                    controller.enqueue(new Uint8Array([0x50, 0x4b, 3, 4]));
                } else controller.error(new TypeError("connection interrupted"));
            },
        }),
    );
    const result = await exportDramaAssetPackage("project-a", { episodeIds: [], media: true, prompts: false }, () => {
        throw new Error("notification component unmounted");
    }).completion;
    expect(result).toEqual({ status: "failed", message: "connection interrupted" });
    expect(state.aborted).toBe(true);
    expect(state.closed).toBe(false);
    expect(downloads).toEqual([]);
});

test("oversized JSON errors remain bounded and never reach the archive download", async () => {
    const state = destination();
    respond("x".repeat(128 * 1024), { "content-type": "application/json" }, 502);
    expect((await start().completion).status).toBe("failed");
    expect(errors[0]).toContain("ZIP");
    expect(errors[0].length).toBeLessThan(200);
    expect(state.aborted).toBe(true);
    expect(downloads).toEqual([]);
});

test("no-progress timer aborts a pending read without waiting for another chunk", async () => {
    const state = destination();
    globalThis.setTimeout = ((fn: TimerHandler, delay?: number, ...args: unknown[]) => previous.timeout(fn, delay === DRAMA_ARCHIVE_IDLE_TIMEOUT ? 5 : delay, ...args)) as typeof setTimeout;
    respond(
        new ReadableStream<Uint8Array>({
            start(controller) {
                controller.enqueue(new Uint8Array([0x50, 0x4b, 3, 4]));
            },
        }),
    );
    const result = await start().completion;
    expect(result.status).toBe("failed");
    expect(errors.at(-1)).toContain("长时间没有收到数据");
    expect(state.aborted).toBe(true);
    expect(state.closed).toBe(false);
});

test("account switching aborts an in-progress archive; stopObserving only detaches UI errors", async () => {
    const state = destination();
    respond(
        new ReadableStream<Uint8Array>({
            start(controller) {
                controller.enqueue(new Uint8Array([0x50, 0x4b, 3, 4]));
            },
        }),
    );
    const handle = start();
    handle.stopObserving();
    await new Promise((resolve) => previous.timeout(resolve, 10));
    setActiveUserScope("archive-other");
    expect(await handle.completion).toEqual({ status: "cancelled" });
    expect(errors).toEqual([]);
    expect(state.aborted).toBe(true);
});

test("Jianying export preserves frozen preview and sanitizes attachment filenames", async () => {
    respond(fixtureZip(), { "content-disposition": 'attachment; filename="../../unsafe.exe"' });
    const handle = exportDramaJianyingDraft("p", "e", { draftRoot: "/Users/example/Drafts", captions: true, revision: "frozen-preview", allowIncomplete: true, allowStale: false }, (message) => errors.push(message));
    expect((await handle.completion).status).toBe("download_requested");
    const form = new URLSearchParams(await requests[0].text());
    expect(form.get("revision")).toBe("frozen-preview");
    expect(form.get("allowIncomplete")).toBe("1");
    expect(form.get("allowStale")).toBe("0");
    expect(downloads[0].name).toBe("unsafe.exe.zip");
    expect(dramaArchiveFileName("attachment; filename*=UTF-8''%not-valid; filename=backup.zip")).toBe("backup.zip");
    expect(dramaArchiveFileName('attachment; filename="C:\\folder\\file.zip"')).toBe("file.zip");
});
