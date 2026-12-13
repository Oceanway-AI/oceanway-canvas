import { useDramaApp } from "./feedback-center";
import { useEffect, useState } from "react";
import { Button } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import type { DramaCast, DramaCastKind } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { listPendingCastActions, subscribeDramaActions, useDramaActionPreview, type PendingAction } from "./action-preview";

type Issue = { objectId: string; message: string };
function issues(value: unknown): Issue[] {
    return Array.isArray(value) ? value.filter((item): item is Issue => Boolean(item && typeof item.objectId === "string" && typeof item.message === "string")) : [];
}
function ids(value: unknown): string[] {
    return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];
}
export function CastKindBatchGenerate({
    projectId,
    productionRevision,
    cast,
    kind,
    restyleSegments,
    title,
    onClose,
    onChanged,
}: {
    projectId: string;
    productionRevision: number;
    cast: DramaCast[];
    kind: DramaCastKind;
    restyleSegments: boolean;
    title: string;
    onClose: () => void;
    onChanged: () => void;
}) {
    const { message } = useDramaApp();
    const userId = useUserStore((state) => state.user?.id),
        workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const [oldPending, setOldPending] = useState<PendingAction[]>([]),
        [loaded, setLoaded] = useState(false),
        [readError, setReadError] = useState(""),
        [readAttempt, setReadAttempt] = useState(0);
    const [result, setResult] = useState<Record<string, unknown> | null>(null);
    useEffect(() => {
        let current = true;
        const read = () =>
            void listPendingCastActions(projectId)
                .then((value) => {
                    if (current) {
                        setOldPending(value);
                        setLoaded(true);
                        setReadError("");
                    }
                })
                .catch((reason) => {
                    if (current) {
                        setLoaded(false);
                        setReadError(reason instanceof Error ? reason.message : "无法读取上次生成的进度");
                    }
                });
        setLoaded(false);
        read();
        const unsubscribe = subscribeDramaActions(read);
        return () => {
            current = false;
            unsubscribe();
        };
    }, [projectId, userId, workspaceId, readAttempt]);
    const action = useDramaActionPreview(
        projectId,
        `cast-batch:${kind}`,
        loaded && !oldPending.length && !result
            ? { operation: "cast.regenerate_all", target: {}, input: { onlySelected: false, regenerateAll: { kind, restyleSegments, dispatchPolicy: "selected_only" } }, expectedProductionRevision: productionRevision, dispatchPolicy: "selected_only" }
            : null,
        (receipt) => {
            setResult(receipt?.result && typeof receipt.result === "object" ? (receipt.result as Record<string, unknown>) : {});
            onChanged();
        },
    );
    const source = result || action.preview?.effects;
    const skipped = issues(source?.skipped),
        failed = issues(source?.failed);
    const castIds = ids(result?.castIds || (!action.pending ? action.preview?.scope?.castIds : undefined));
    const affected = result?.affectedSegments || (!action.pending ? action.preview?.effects?.marksStale : undefined);
    const name = (id: string) => {
        const item = cast.find((value) => value.id === id);
        return item ? (item.lookName ? `${item.name} · ${item.lookName}` : item.name) : "资产";
    };
    return (
        <AppModal
            open
            centered
            width={720}
            rootClassName="drama-root"
            title={title}
            onCancel={() => {
                if (!action.busy) onClose();
            }}
            footer={
                <>
                    <Button disabled={action.busy} onClick={onClose}>
                        关闭
                    </Button>
                    {!result ? (
                        <Button
                            type="primary"
                            disabled={!loaded || Boolean(oldPending.length) || !action.canExecute}
                            loading={action.busy}
                            onClick={() => void action.execute().catch((reason) => message.error(reason instanceof Error ? reason.message : "本次提交的结果尚未确认"))}
                        >
                            确认重做所列资产
                        </Button>
                    ) : null}
                </>
            }
        >
            <div className="drama-production-preview">
                <p>只重做本类资产参考图，其他制作保持原状态；旧图保留到新结果就绪。</p>
                {!loaded ? (
                    <p role="status">
                        正在读取上次生成的进度
                        {readError ? (
                            <>
                                <span role="alert">：{readError}</span>
                                <Button onClick={() => setReadAttempt((value) => value + 1)}>重新读取</Button>
                            </>
                        ) : null}
                    </p>
                ) : null}
                {oldPending.length ? (
                    <section aria-label="未确认的生成任务">
                        <p>还有 {oldPending.length} 项生成结果待确认，请先查询进度，再开始新的生成。</p>
                        {oldPending.map((record) => (
                            <LegacyCastRecovery key={record.input.commandId} projectId={projectId} castId={record.input.target.castId || ""} label={name(record.input.target.castId || "")} onChanged={onChanged} />
                        ))}
                    </section>
                ) : null}
                {loaded && !oldPending.length && !result ? action.notice : null}
                {result ? <p role="status">已提交，可在任务中查看生成进度和费用。</p> : null}
                {Array.isArray(affected) && affected.length ? <p>{affected.length} 个关联片段会标记为待核对，既有结果保留。</p> : null}
                {castIds.length ? (
                    <section>
                        <strong>
                            {result ? "已受理" : "计划重做"} {castIds.length} 项
                        </strong>
                        <ul>
                            {castIds.map((id) => (
                                <li key={id}>{name(id)}</li>
                            ))}
                        </ul>
                    </section>
                ) : null}
                {skipped.length ? (
                    <section>
                        <strong>跳过 {skipped.length} 项</strong>
                        <ul>
                            {skipped.map((item, index) => (
                                <li key={`${item.objectId}:${index}`}>
                                    {name(item.objectId)}：{item.message}
                                </li>
                            ))}
                        </ul>
                    </section>
                ) : null}
                {failed.length ? (
                    <section>
                        <strong>未受理 {failed.length} 项</strong>
                        <ul>
                            {failed.map((item, index) => (
                                <li key={`${item.objectId}:${index}`}>
                                    {name(item.objectId)}：{item.message}
                                </li>
                            ))}
                        </ul>
                    </section>
                ) : null}
            </div>
        </AppModal>
    );
}
function LegacyCastRecovery({ projectId, castId, label, onChanged }: { projectId: string; castId: string; label: string; onChanged: () => void }) {
    const action = useDramaActionPreview(projectId, `cast:${castId}`, null, onChanged);
    return (
        <div>
            <strong>{label}</strong>
            {action.notice}
        </div>
    );
}
