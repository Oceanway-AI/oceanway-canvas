import { createClientUUID } from "@/lib/client-id";
import { platformModelPriceLabel } from "@/lib/platform-models";
import { scopedStorageKey } from "@/lib/user-scope";
import { modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";
import { ApiError, http } from "./api/request";
import { createGenerationTask, type CreateTaskInput, type GenerationTask } from "./api/task-center";
import { validPlatformBudget, validPlatformPoints } from "./platform-budget-confirmation";
import { studioMediaPriceRequest } from "./studio-media-price";

export type NativeGenerationMode = "text" | "image" | "video";
export type NativeProject = { kind: "drama" | "commerce"; id: string; owner: string };
export type NativeQuote = { input: CreateTaskInput; label: string; points?: string; model: string };
type Estimate = { state: string; points?: string; priceVersion: string; variantId: string; nativePriceReceipt?: NonNullable<CreateTaskInput["platform"]>["nativePriceReceipt"] };

export async function quoteNativeGeneration(project: NativeProject, mode: NativeGenerationMode, config: AiConfig, prompt: string, resourceIds: string[], signal: AbortSignal): Promise<NativeQuote> {
    const channel = resolveModelChannel(config, config.model);
    const model = modelOptionName(config.model);
    const row = channel.modelDetails?.find((item) => item.model === model)?.platform;
    if (!prompt.trim() || !project.id || !project.owner || project.owner === "guest" || channel.id !== "oceanway-platform" || row?.model_type !== mode || !row.price.version || !["available", "usage_dependent"].includes(row.price.status)) {
        throw new Error("请选择当前账号有价格信息的 OceanWay 模型，并填写生成内容。");
    }
    const commandId = createClientUUID();
    const metadata = { source: `studio-native-${project.kind}`, clientOperationId: commandId };
    const refs = [...new Set(resourceIds)].map((id) => ({ kind: "image", storageKey: `resource:${id}` }));
    if (row.state === "summary" && mode !== "text") throw new Error("模型参数仍在加载，请稍后核对费用。");
    if (mode === "text") {
        const input: CreateTaskInput = {
            commandId,
            projectId: project.id,
            type: "canvas_text",
            operation: "text",
            model,
            prompt,
            platform: { expectedUserId: project.owner, expectedPriceVersion: row.price.version },
            input: { mode, config: { channelId: channel.id, model }, referenceImages: refs.map(({ storageKey }) => ({ storageKey })), metadata },
        };
        return { input, model, label: platformModelPriceLabel(row) + "。文本按实际用量结算，不设固定总价。" };
    }
    const body = studioMediaPriceRequest(config, mode, prompt, refs, project.owner, project.id);
    if (!body?.platform) throw new Error("当前参数不能按已发布的模型规格估价，请检查模型和参考图。");
    const input = { ...body, commandId, operation: mode, input: { ...body.input, metadata } };
    const estimate = await http.post<Estimate>("/tasks/estimate", input, { signal });
    if (estimate.state !== "available" || !validPlatformPoints(estimate.points) || estimate.variantId !== body.platform.variantId || estimate.priceVersion !== body.platform.expectedPriceVersion) {
        throw new Error("平台没有返回这次请求的有效估价，未提交生成。");
    }
    const receipt = estimate.nativePriceReceipt;
    if (!receipt?.binding || receipt.points !== estimate.points || receipt.expiresAt * 1000 <= Date.now()) throw new Error("估价回执已失效，请重新核对费用。");
    return { input: { ...input, platform: { ...body.platform, nativePriceReceipt: receipt } }, model, label: `平台预估 ${estimate.points} 积分`, points: estimate.points };
}

export function nativePendingKey(project: NativeProject) {
    return scopedStorageKey(`native-generation:${project.kind}:${project.id}`, project.owner);
}

export async function submitNativeQuote(project: NativeProject, quote: NativeQuote, limit: string, dependencies = { storage: window.localStorage, create: createGenerationTask }) {
    const { input, points } = quote;
    if (!input.commandId || input.platform?.expectedUserId !== project.owner || input.projectId !== project.id || (input.input?.metadata as { source?: string })?.source !== `studio-native-${project.kind}`)
        throw new Error("工作区或账号已变化，请重新确认。");
    if (input.type !== "canvas_text" && (!validPlatformPoints(points) || !validPlatformBudget(limit, points))) throw new Error("积分上限不得低于本次平台估价。");
    const key = nativePendingKey(project);
    const submit = async () => {
        if (dependencies.storage.getItem(key)) throw new Error("上一笔提交的回执尚未确认，请先查询原任务。");
        dependencies.storage.setItem(key, input.commandId!);
        try {
            const task = await dependencies.create({
                ...input,
                platform: { ...input.platform!, nativePaidConfirmed: true, ...(points === undefined ? {} : { walletMaxPoints: limit, billingPreference: "wallet-fallback" }) },
            });
            if (dependencies.storage.getItem(key) === input.commandId) dependencies.storage.removeItem(key);
            return task;
        } catch (reason) {
            // A read-after-submit 404 can precede the original admission receipt.
            if (reason instanceof ApiError && ([400, 401, 403, 422, 429].includes(reason.status ?? 0) || reason.reason === "studio_native_estimate_stale") && dependencies.storage.getItem(key) === input.commandId) dependencies.storage.removeItem(key);
            throw reason;
        }
    };
    return typeof navigator !== "undefined" && navigator.locks
        ? navigator.locks.request(key, { ifAvailable: true }, (lock) => {
              if (!lock) throw new Error("另一窗口正在提交，请在生成记录中查看。");
              return submit();
          })
        : submit();
}

export async function readNativePending(project: NativeProject, signal?: AbortSignal) {
    const key = nativePendingKey(project);
    const id = localStorage.getItem(key);
    if (!id) return;
    const task = await http.get<GenerationTask>(`/tasks/by-command/${encodeURIComponent(id)}`, { params: { expectedUserId: project.owner }, signal });
    if (task.projectId !== project.id) throw new Error("原任务不属于此项目。");
    if (localStorage.getItem(key) === id) localStorage.removeItem(key);
    return task;
}
