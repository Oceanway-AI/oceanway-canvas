export const categories = [
    ["", "全部"],
    ["lifestyle", "生活方式"],
    ["fun", "趣味"],
    ["pets", "宠物"],
    ["music-videos", "音乐视频"],
    ["with-friends", "多人互动"],
    ["sports", "运动"],
];
export const modeLabels = { motion_transfer: "动作迁移", object_swap: "对象替换" };
export const stateLabels: Record<string, string> = { queued: "排队中", running: "生成中", succeeded: "已完成", failed: "生成失败", cancelled: "已停止", output_failed: "继续处理", submitting: "提交中" };

// Keep native sound unless the user explicitly selects the audio retry.
export function isModelAudioParameter(pointer: string) {
    return pointer.split("/").at(-1)?.replaceAll("_", "").toLowerCase() === "generateaudio";
}

export function formatPoints(value: unknown) {
    const number = Number(value);
    return Number.isFinite(number) ? Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }).format(number) : String(value);
}

export function displayParameter(key: string, value: unknown) {
    const field = key.split("/").at(-1) ?? key;
    const names: Record<string, string> = {
        duration: "时长",
        seconds: "时长",
        resolution: "清晰度",
        quality: "画质",
        aspect_ratio: "画幅",
        ratio: "画幅",
        fps: "帧率",
        seed: "随机种子",
        width: "宽度",
        height: "高度",
        scene_mode: "场景模式",
        camera_fixed: "固定镜头",
        watermark: "水印",
        prompt_extend: "提示词扩展",
    };
    const values: Record<string, string> = { auto: "自动", adaptive: "跟随参考", off: "关闭", on: "开启", standard: "标准", high: "高", true: "开启", false: "关闭" };
    let display = values[String(value)] ?? String(value);
    if (["duration", "seconds"].includes(field)) display += " 秒";
    return { label: names[field] ?? field.replaceAll("_", " "), value: display };
}

export function displayPrompt(prompt: string, images: Array<{ refId: string }>) {
    return prompt.replace(/@\{([^}]+)\}/g, (match, id: string) => {
        if (id === "video") return "@参考视频";
        const index = images.findIndex((image) => image.refId === id);
        return index >= 0 ? `@图片${index + 1}` : match;
    });
}
