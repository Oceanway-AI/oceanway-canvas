import { expect, test } from "bun:test";
import { Window } from "happy-dom";
Object.defineProperty(globalThis, "window", { configurable: true, value: new Window({ url: "https://test.example/drama/assets" }) });
const { setActiveUserScope } = await import("@/lib/user-scope");
const { apiClient } = await import("@/services/api/request");
const { addLibraryReferenceToDramaProject } = await import("@/services/library-project-reference");
test("explicit library reference keeps selected project and never adopts a business slot", async () => {
    setActiveUserScope("101");
    const calls: Array<{ url: string; body: any }> = [];
    apiClient.defaults.adapter = async (config) => {
        calls.push({ url: config.url!, body: config.data ? JSON.parse(config.data) : null });
        return {
            config,
            headers: {},
            status: 200,
            statusText: "OK",
            data: { code: 0, data: config.url === "/projects/film" ? { project: { id: "film", type: "short-drama" } } : config.url === "/assets/a1" ? { asset: { id: "a1", kind: "image" } } : { asset: { id: "a1" } } },
        };
    };
    await addLibraryReferenceToDramaProject("film", { id: "a1", title: "Photo", kind: "image", category: "material" } as never);
    expect(calls.map((c) => c.url)).toEqual(["/projects/film", "/assets/a1", "/projects/film/assets"]);
    expect(calls[2].body.assetId).toBe("a1");
});
test("switching account during source read prevents any reference write", async () => {
    setActiveUserScope("101");
    let calls = 0;
    apiClient.defaults.adapter = async (config) => {
        calls++;
        setActiveUserScope("202");
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { project: { id: "film" } } } };
    };
    await expect(addLibraryReferenceToDramaProject("film", { id: "a1", kind: "image" } as never)).rejects.toThrow();
    expect(calls).toBe(1);
});
