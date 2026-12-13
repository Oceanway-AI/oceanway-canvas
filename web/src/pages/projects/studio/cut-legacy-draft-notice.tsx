import { useDramaApp } from "./feedback-center";
import { Button } from "antd";
import { useUserStore } from "@/stores/use-user-store";

export function CutLegacyDraftNotice({ available, busy, onRestore }: { available: boolean; busy: boolean; onRestore: () => Promise<void> }) {
    const { modal, message } = useDramaApp();
    const workspaceName = useUserStore((state) => state.workspaceContext?.workspaceName || "当前付款空间");
    if (!available) return null;
    return (
        <div className="drama-sg-note" role="status">
            <p>发现这部作品的旧本机剪辑稿，尚未记录付款空间，未自动载入。</p>
            <Button
                size="small"
                loading={busy}
                onClick={() =>
                    modal.confirm({
                        title: "确认旧剪辑稿的归属",
                        content: `请确认这份旧稿属于「${workspaceName}」。恢复会复制剪辑稿和其引用的全部本机文件，原稿与原文件保留，不上传或生成。`,
                        okText: "确认属于此空间并恢复",
                        cancelText: "暂不恢复",
                        onOk: async () => {
                            try {
                                await onRestore();
                            } catch (reason) {
                                message.error(reason instanceof Error ? reason.message : "旧稿恢复失败");
                                throw reason;
                            }
                        },
                    })
                }
            >
                恢复旧本机稿
            </Button>
        </div>
    );
}
