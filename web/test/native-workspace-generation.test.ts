import { expect, test, mock } from "bun:test";
import { nativePendingKey, submitNativeQuote, type NativeProject, type NativeQuote } from "@/services/native-workspace-generation";
import type { GenerationTask } from "@/services/api/task-center";
import { ApiError } from "@/services/api/request";

const project: NativeProject = { kind: "drama", owner: "101", id: "project-1" };
const quote: NativeQuote = {
    input: { type: "canvas_image", projectId: project.id, commandId: "original-command", platform: { expectedUserId: "101", expectedPriceVersion: "p1" }, input: { metadata: { source: "studio-native-drama" } } },
    points: "2.75",
    label: "估价",
    model: "m",
};
function memory() {
    const m = new Map<string, string>();
    return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => m.set(k, v), removeItem: (k: string) => m.delete(k) } as Storage;
}
test("原请求查询暂未找到不能当作未提交", async () => {
    const storage = memory();
    const create = mock(async () => {
        throw new ApiError("未找到原任务", { status: 404 });
    });
    await expect(submitNativeQuote(project, quote, "3", { storage, create })).rejects.toThrow("未找到原任务");
    expect(storage.getItem(nativePendingKey(project))).toBe("original-command");
});
test("低于报价、不同用户或不同项目拒绝提交", async () => {
    const create = mock(async () => ({ id: "t" }) as GenerationTask);
    const deps = { storage: memory(), create };
    await expect(submitNativeQuote(project, quote, "2.749", deps)).rejects.toThrow("上限");
    await expect(submitNativeQuote({ ...project, owner: "202" }, quote, "3", deps)).rejects.toThrow("账号");
    await expect(submitNativeQuote({ ...project, kind: "commerce" }, quote, "3", deps)).rejects.toThrow("工作区");
    expect(create).not.toHaveBeenCalled();
});
test("用户明确确认后传递精确上限，并在请求不确定时保留原命令", async () => {
    const storage = memory();
    const create = mock(async (input: NativeQuote["input"]) => {
        expect(input.platform?.walletMaxPoints).toBe("2.75");
        expect(input.platform?.nativePaidConfirmed).toBe(true);
        expect(storage.getItem(nativePendingKey(project))).toBe("original-command");
        throw new Error("响应中断");
    });
    await expect(submitNativeQuote(project, quote, "2.75", { storage, create })).rejects.toThrow("中断");
    await expect(submitNativeQuote(project, quote, "2.75", { storage, create })).rejects.toThrow("原任务");
    expect(create).toHaveBeenCalledTimes(1);
});
