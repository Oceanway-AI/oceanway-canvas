import { useQuery } from "@tanstack/react-query";
import { getDramaRunBudget } from "@/services/api/drama";
import { dramaKeys } from "@/lib/drama/drama-query-keys";

// 总览和制作设置共用预算缓存。
export function useDramaRunBudget(projectId: string, cap?: string, poll = true) {
    const balance = useQuery({
        queryKey: dramaKeys.resource(projectId, "run-budget"),
        queryFn: ({ signal }) => getDramaRunBudget(projectId, signal),
        enabled: !!cap,
        refetchInterval: cap && poll ? 5000 : false,
        staleTime: poll ? 2000 : Infinity,
    });
    if (!cap) return null;
    if (balance.isError) return "暂时无法读取平台余额";
    if (!balance.data) return "正在读取平台余额";
    return `已用 ${balance.data.spent_points} · 在途 ${balance.data.held_points} · 剩余 ${balance.data.remaining_points}`;
}
