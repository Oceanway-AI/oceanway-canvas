const unavailableRoutes: Record<string, string> = {
    admin: "管理后台",
    toolbox: "独立创作工作台",
    plugins: "插件中心",
    referral: "邀请返利",
    wallet: "积分中心",
    "test-voice-recording": "语音录制实验",
    share: "公开分享",
    "ark-portrait": "供应商素材库",
};

export function studioUnavailableRoute(pathname: string, features?: { shortDramaEnabled: boolean; ecommerceEnabled: boolean }): string | undefined {
    const root = pathname.split("/").filter(Boolean)[0];
    if ((root === "projects" || root === "drama") && !features?.shortDramaEnabled) return "短剧创作";
    if (root === "ecommerce" && !features?.ecommerceEnabled) return "电商创作";
    return unavailableRoutes[root];
}

export function studioSettingsSectionAvailable(section: string): boolean {
    return ["profile", "preferences", "models", "storage", "prompts", "agent-memory", "diagnostics"].includes(section);
}
