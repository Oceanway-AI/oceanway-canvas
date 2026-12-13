// 短剧制作模型选择：在创作端通用模型目录（带图标的 ModelPicker）与后端 DramaModelChoice 之间互转。
// 短剧由服务端无人值守执行，只能使用平台模型；个人渠道的密钥在浏览器里，不能进入这里。

import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import type { DramaModelChoice, DramaModelOption, DramaVideoContinuity } from "@/services/api/drama";
import { formatVideoResolutionLabel, videoResolutionComparisonKey } from "@/lib/video-generation-options";

export function dramaChoiceKey(choice?: DramaModelChoice) {
    if (!choice) return "";
    return choice.logicalModelId ? `l:${choice.logicalModelId}` : choice.channelId ? `c:${choice.channelId}:${choice.modelKey}` : "";
}

/** 通用目录中的模型值转换为后端选择；个人渠道返回 undefined。 */
export function modelToDramaChoice(config: AiConfig, model: string): DramaModelChoice | undefined {
    if (!model) return undefined;
    const label = modelDisplayName(config, model);
    const logicalModelId = logicalModelIDForConfig({ ...config, model });
    if (logicalModelId) return { logicalModelId, label };
    const channel = resolveModelChannel(config, model);
    if (channel.scope !== "system" || !channel.id) return undefined;
    return { channelId: channel.id, modelKey: modelOptionName(model), label };
}

/**
 * 通用目录中一个模型可能对应的全部后端选择键：产品模型 l:，以及它所在平台渠道的 c:。
 * 前后端对同一模型可能用不同口径登记（例如产品模型开关不同步），两种键都参与匹配。
 */
export function dramaChoiceKeys(config: AiConfig, model: string) {
    if (!model) return [];
    const keys: string[] = [];
    const logicalModelId = logicalModelIDForConfig({ ...config, model });
    if (logicalModelId) keys.push(`l:${logicalModelId}`);
    const channel = resolveModelChannel(config, model);
    if (channel.scope === "system" && channel.id) keys.push(`c:${channel.id}:${modelOptionName(model)}`);
    return keys;
}

/** 后端选择在通用目录中的模型值；目录尚未加载或模型已下架时返回空串。 */
export function dramaChoiceToModel(config: AiConfig, capability: ModelCapability, choice?: DramaModelChoice) {
    const key = dramaChoiceKey(choice);
    if (!key) return "";
    return selectableModelsByCapability(config, capability).find((model) => dramaChoiceKeys(config, model).includes(key)) || "";
}

/**
 * 视频模型给不出作品画幅的原因；空串表示可以。能给出哪些画幅由服务端按模型能力合同算好（videoRatios），
 * 没有这项（非视频模型或目录未加载）时不在前端限制，交给服务端保存与生成时校验。
 */
export function dramaVideoRatioIssue(option: DramaModelOption | undefined, aspectRatio: string) {
    const ratios = option?.videoRatios;
    if (!ratios || !aspectRatio || ratios.includes(aspectRatio)) return "";
    return `不支持 ${aspectRatio} 画幅（可选 ${ratios.join("、")}）`;
}

/** 视频模型给不出作品指定分辨率的原因；未指定分辨率（按模型默认）或目录未加载时不限制。 */
export function dramaVideoResolutionIssue(option: DramaModelOption | undefined, resolution?: string) {
    if (!option || !resolution) return "";
    const values = option.videoResolutions || [];
    if (values.some((value) => videoResolutionComparisonKey(value) === videoResolutionComparisonKey(resolution))) return "";
    return values.length ? `不支持 ${formatVideoResolutionLabel(resolution)} 分辨率（可选 ${values.map(formatVideoResolutionLabel).join("、")}）` : "不提供可选分辨率";
}

/** 当前模型同档位实际声明的取值；模型不支持这一档时返回空串。用于把并集档位换回模型自己的写法。 */
export function dramaVideoResolutionValue(option: DramaModelOption | undefined, resolution?: string) {
    if (!option || !resolution) return "";
    const key = videoResolutionComparisonKey(resolution);
    return (option.videoResolutions || []).find((value) => videoResolutionComparisonKey(value) === key) || "";
}

function videoResolutionTierNumber(value: string) {
    const match = videoResolutionComparisonKey(value).match(/^(\d+)p$/);
    return match ? Number(match[1]) : 0;
}

/** 仅展示当前型号声明的分辨率；保留协议原值，别名只显示一次。 */
export function dramaVideoResolutionTiers(option?: DramaModelOption) {
    const tiers: string[] = [];
    const seen = new Set<string>();
    const add = (value?: string) => {
        const raw = String(value || "").trim();
        const key = videoResolutionComparisonKey(raw);
        if (!key || seen.has(key)) return;
        seen.add(key);
        tiers.push(raw);
    };
    option?.videoResolutions?.forEach(add);
    return tiers.sort((left, right) => {
        const a = videoResolutionTierNumber(left);
        const b = videoResolutionTierNumber(right);
        if (a && b) return a - b;
        if (a) return -1;
        if (b) return 1;
        return left.localeCompare(right, "zh-CN");
    });
}

/** 换模型后的作品分辨率：新模型支持就保留它的写法，不支持就清空，按新模型默认档出片。 */
export function dramaResolutionAfterModelChange(option: DramaModelOption | undefined, current?: string) {
    if (!current) return undefined;
    return dramaVideoResolutionValue(option, current) || undefined;
}

/** 画幅与续接按 Drama 目录判定。开场参考可走多参考或模型声明的首帧输入。 */
export function dramaVideoOptionFits(option: DramaModelOption, aspectRatio: string, continuity: DramaVideoContinuity) {
    return !dramaVideoRatioIssue(option, aspectRatio) && (continuity === "parallel" || Boolean(option.tailFrameChain));
}
