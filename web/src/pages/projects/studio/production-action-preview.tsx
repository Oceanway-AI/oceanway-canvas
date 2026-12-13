import { useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import type { DramaActionPreviewInput } from "@/services/api/drama";
import { useDramaActionPreview } from "./action-preview";
import { useDramaApp } from "./feedback-center";

export type DramaProductionPreview = DramaActionPreviewInput;

// 用户已经点击了明确的生成动作；报价、版本和预算沿原命令校验，不再要求第二次确认。
export function ProductionActionPreview({
    projectId,
    input,
    onClose,
    onSubmitted,
}: {
    projectId: string;
    input: DramaProductionPreview;
    episodeNames?: Map<string, string>;
    assetEpisodeId?: string;
    onAssetScopeChange?: (all: boolean) => void;
    onClose: () => void;
    onSubmitted: () => void;
}) {
    const { message } = useDramaApp();
    const action = useDramaActionPreview(projectId, `production:${input.operation}`, input, () => {
        message.success("制作请求已受理，可在执行队列查看进展");
        onSubmitted();
        onClose();
    });
    const attempted = useRef("");
    const reported = useRef(false);
    const intent = JSON.stringify(input);
    useEffect(() => {
        if (!action.canExecute || action.blockingError || attempted.current === intent) return;
        attempted.current = intent;
        void action.execute().catch(() => {
            /* 原提交组件保留错误及同号恢复入口。 */
        });
    }, [action.canExecute, action.blockingError, action.execute, intent]);
    useEffect(() => {
        if (!action.blockingError || reported.current) return;
        reported.current = true;
        message.error(action.blockingError);
        onClose();
    }, [action.blockingError, message, onClose]);
    return createPortal(
        <section className="drama-submission-banner" aria-label="制作提交状态" role="status" data-canvas-no-zoom>
            {action.busy ? "正在提交制作请求…" : !action.pending && !action.blockingError ? "正在核对素材、配置和预算…" : action.notice}
        </section>,
        document.body,
    );
}
