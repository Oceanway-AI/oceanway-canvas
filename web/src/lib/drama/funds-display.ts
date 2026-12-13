export function dramaSettledPoints(value?: string, fundsState?: string) {
    if (fundsState === "released" || fundsState === "not_applicable") return "未计费";
    if (fundsState === "reserved" || fundsState === "held" || fundsState === "pending") return "待结算";
    return value !== undefined && /^(?:0|[1-9]\d*)(?:\.\d+)?$/.test(value) ? `${value} 积分` : "费用明细待同步";
}
export function dramaFundsState(value?: string) {
    return ({ settled: "已结算", released: "预占已释放", not_applicable: "无需结算", reserved: "已预占", held: "已预占", pending: "结算处理中" } as Record<string, string>)[value || ""] || "费用明细待同步";
}
