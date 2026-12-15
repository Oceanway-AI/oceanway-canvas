import { Button } from "antd";
import { ApiError } from "@/services/api/request";

const reasons: Record<string, string> = {
    drama_preview_stale: "内容或生成条件已更新，请重新读取后操作",
    drama_settings_revision_conflict: "作品设置已更新，请重新读取",
    drama_revision_conflict: "内容已更新，请重新读取后核对",
    drama_precondition_required: "内容尚未加载完整，请重新打开",
    drama_contract_operation_unavailable: "此操作暂不可用",
    drama_action_preview_unavailable: "此操作暂不可用",
    drama_command_intent_conflict: "上次提交尚待确认，请先查询状态",
    drama_command_state_conflict: "上次提交尚待确认，请先查询状态",
    run_budget_exhausted: "整剧预算不足，已暂停新增生成",
    drama_budget_exhausted: "整剧预算不足，已暂停新增生成",
    budget_insufficient_for_batch: "预算余额不足以同时生成全部所选内容",
    cast_busy_or_locked: "参考图已锁定或正在生成",
    cast_description_missing: "请先填写外观描述",
    base_image_pending: "请等待角色基础图生成完成",
    base_image_unavailable: "请先准备角色基础图",
    segment_not_ready: "请先完成提示词，或等待当前视频生成结束",
    previous_tail_pending: "等待上一段尾帧就绪后核价",
    prompt_needs_review: "请核对提示词引用与时长",
    prompt_too_long: "提示词过长，请精简后再生成",
    shots_missing: "请先完成本段分镜",
    model_not_in_budget: "所选模型尚未获准用于本作品，请检查制作设置",
    native_contract_required: "所选模型暂不支持这项操作，请更换模型",
    quote_unavailable: "当前请求暂无有效报价，请检查模型和规格",
    future_work_unknown: "后续步骤按实际用量计费",
    text_usage_unknown: "文字费用按实际用量结算",
    base_image_quote_pending: "造型费用待角色基础图就绪后确定",
    asset_quote_pending: "部分图片费用待角色基础图或设定就绪后确定",
    video_quote_pending: "部分视频费用待参考素材就绪后确定",
    retry_dependency_pending: "请先完成提示词或审阅",
    retry_reference_images_pending: "部分视频费用待参考图就绪后确定",
    retry_quote_partial: "部分费用待素材就绪后确定",
    retry_slot_without_job: "部分失败内容需要重新生成",
};
const technicalText = /原命令|原动作|回执|预检|合同|EXB|SDK|dispatch|admitted|platformclient|record not found|[{}]|https?:\/\//i;
export function dramaFeedback(reason: unknown, fallback: string) {
    if (reason instanceof ApiError && reason.reason && reasons[reason.reason]) return reasons[reason.reason];
    const message = reason instanceof Error ? reason.message.trim() : "";
    return message && /[\u3400-\u9fff]/.test(message) && !technicalText.test(message) ? message : fallback;
}
export function dramaFeedbackError(reason: unknown, fallback: string) {
    const message = dramaFeedback(reason, fallback);
    return reason instanceof ApiError ? new ApiError(message, { status: reason.status, code: reason.code, reason: reason.reason, details: reason.details, retryable: reason.retryable, cause: reason }) : new Error(message, { cause: reason });
}
export function dramaPreviewMessages(items: Array<{ reason: string; message: string }> | undefined) {
    return [
        ...new Set(
            (items || []).flatMap((item) => {
                if (["project_still_running", "recover_original", "reprocess_result"].includes(item.reason)) return [];
                const message = reasons[item.reason] || dramaFeedback(new Error(item.message), "当前配置暂不可用，请检查模型和素材");
                return [message];
            }),
        ),
    ];
}
export function isConfirmedPreviewRejection(reason: unknown, commandId: string, operation: string) {
    return reason instanceof ApiError && reason.reason === "drama_preview_stale" && reason.details?.admitted === false && reason.details.commandState === "rejected" && reason.details.commandId === commandId && reason.details.operation === operation;
}
export function SubmissionStatus({ busy, checking, canContinue, onCheck, onContinue }: { busy: boolean; checking: boolean; canContinue: boolean; onCheck: () => void; onContinue: () => void }) {
    if (busy && !checking) return null;
    return (
        <div className="drama-submission-status" role="status">
            <span>提交结果待确认</span>
            <Button size="small" loading={checking} disabled={busy} onClick={onCheck}>
                查询状态
            </Button>
            {!busy && canContinue ? (
                <Button size="small" onClick={onContinue}>
                    继续本次提交
                </Button>
            ) : null}
        </div>
    );
}
