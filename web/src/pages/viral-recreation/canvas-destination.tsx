import { useState } from "react";
import { useNavigate } from "react-router";
import { useInfiniteQuery } from "@tanstack/react-query";
import { App, Button, Input, Radio, Spin } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { getActiveUserScope } from "@/lib/user-scope";
import { listRemoteCanvasProjectsPage } from "@/services/api/user-data";
import { loadCanvasResourceHandoffPayloads } from "@/services/canvas-resource-handoff";
import { createCanvasProjectWithRemoteSync } from "@/services/user-data-sync";
import type { RecreationRun } from "@/services/api/viral-recreations";
import { recreationCanvasPath } from "@/lib/canvas/canvas-asset-handoff";

export function CanvasDestination({ run, onClose, report }: { run: RecreationRun; onClose: () => void; report: (error: unknown) => void }) {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [owner] = useState(getActiveUserScope);
    const [query, setQuery] = useState("");
    const [target, setTarget] = useState("");
    const [sending, setSending] = useState(false);
    const [createdId, setCreatedId] = useState("");
    const list = useInfiniteQuery({
        queryKey: ["recreation", owner, "canvas-destination", query],
        initialPageParam: 1,
        queryFn: ({ pageParam, signal }) => listRemoteCanvasProjectsPage({ page: pageParam, pageSize: 30, sort: "updated", query, signal }),
        getNextPageParam: (page) => (page.hasMore ? page.page + 1 : undefined),
    });
    const send = async () => {
        setSending(true);
        try {
            if (!run.finalOutput || run.outputState !== "ready") throw new Error("请等待成品保存完成");
            await loadCanvasResourceHandoffPayloads([run.finalOutput.resourceId]);
            if (getActiveUserScope() !== owner) throw new Error("账号已切换，请重新选择画布");
            let canvasId = target || createdId;
            if (!canvasId) {
                const created = await createCanvasProjectWithRemoteSync("爆款视频复刻");
                canvasId = created.id;
                setCreatedId(canvasId);
                if (created.syncError) void message.warning("画布已在本地创建，打开后将继续同步到云端");
            }
            if (getActiveUserScope() !== owner) throw new Error("账号已切换，请重新选择画布");
            navigate(recreationCanvasPath(canvasId, run.taskId, run.finalOutput.resourceId));
            onClose();
        } catch (error) {
            report(error);
        } finally {
            setSending(false);
        }
    };
    return (
        <AppModal open title="发送到画布" onCancel={onClose} okText="打开画布并添加" confirmLoading={sending} onOk={() => void send()}>
            <div className="vr-form">
                <Input.Search placeholder="搜索我的画布" allowClear onSearch={setQuery} />
                <Radio.Group value={target} onChange={(event) => setTarget(event.target.value)} className="vr-canvas-destinations">
                    <Radio value="">新建画布</Radio>
                    {list.data?.pages
                        .flatMap((page) => page.projects)
                        .map((project) => (
                            <Radio key={project.id} value={project.id}>
                                {project.title}
                            </Radio>
                        ))}
                </Radio.Group>
                {list.isLoading && <Spin />}
                {list.isError && <Button onClick={() => void list.refetch()}>重新加载画布</Button>}
                {list.hasNextPage && (
                    <Button loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
                        加载更多
                    </Button>
                )}
            </div>
        </AppModal>
    );
}
