import { useQuery } from "@tanstack/react-query";
import { Tooltip } from "antd";
import { dramaRemainingQuery, hasRemainingWork } from "@/lib/drama/price-queries";
import type { DramaRemainingEstimate } from "@/services/api/drama";
import { useChangingPriceKey, useDramaPriceScope } from "./price-query";
import { dramaFeedback } from "./command-feedback";

export function DramaRemainingCost({ projectId, plan }: { projectId: string; plan?: DramaRemainingEstimate }) {
    const scope = useDramaPriceScope();
    const hasWork = hasRemainingWork(plan);
    const version = plan?.version || "";
    const changing = useChangingPriceKey(hasWork ? version : null);
    // Balance polling and unrelated project invalidations never reprice the work.
    const query = useQuery({
        ...dramaRemainingQuery(scope, projectId, version),
        enabled: hasWork && !changing && Boolean(version),
        refetchInterval: hasWork && !changing ? 30000 : false,
    });
    if (!plan) return null;
    const priced = query.data?.version === version && !query.isError ? query.data : undefined;
    const parts = priced?.breakdown;
    const partial = plan.unplannedEpisodes > 0 || plan.unresolved > 0;
    const updating = changing || query.isFetching;
    const label = !hasWork
        ? partial
            ? "待补全制作清单"
            : plan.inProgress
              ? "其余任务已有记录"
              : "暂无待制作项"
        : parts
          ? `${partial ? "已知项" : "待制作"}约 ${parts.total} 积分${updating ? "（更新中）" : ""}`
          : updating
            ? "待制作估算中"
            : "待制作费用待定";
    return (
        <Tooltip
            title={
                <>
                    <div>按已保存的制作设置估算</div>
                    <div>
                        参考图 {plan.images} 张{parts && ` · ${parts.images} 积分`}
                    </div>
                    <div>
                        提示词 {plan.prompts} 段{parts && ` · ${parts.text} 积分`}
                    </div>
                    <div>
                        视频 {plan.videos} 段{parts && ` · ${priced.seconds} 秒 · ${parts.videos} 积分`}
                    </div>
                    {!!plan.unplannedEpisodes && <div>{plan.unplannedEpisodes} 集尚无分镜，暂未计算对应提示词和视频。</div>}
                    {!!plan.unresolved && <div>{plan.unresolved} 项待核对，暂未计入。</div>}
                    {!!plan.inProgress && <div>另有 {plan.inProgress} 项已记录，未重复估算。排队、依赖等待和未放行记录不代表已扣费。</div>}
                    <div>{query.isError ? dramaFeedback(query.error, "暂时无法估价，已设预算不变。") : priced?.note}</div>
                </>
            }
        >
            <span tabIndex={0}>{label}</span>
        </Tooltip>
    );
}
