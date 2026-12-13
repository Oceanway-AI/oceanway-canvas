import { useEffect, useRef, useState } from "react";
import { Button } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import type { DramaCast, DramaCastKind } from "@/services/api/drama";
import { mediaBusy } from "../drama-shared";
import { useDramaActionPreview } from "./action-preview";
import { CastKindBatchGenerate } from "./cast-kind-batch-generate";

type RowState = { ready: boolean; quoted: boolean; accepted: boolean; execute: () => Promise<void> };
type Props = {
    projectId: string;
    productionRevision: number;
    cast: DramaCast[];
    kind?: DramaCastKind;
    restyleSegments: boolean;
    title: string;
    onClose: () => void;
    onChanged: () => void;
};
export function CastBatchGenerate(props: Props) {
    return props.kind ? <CastKindBatchGenerate {...props} kind={props.kind} /> : <CastSelectedGenerate {...props} />;
}
function CastSelectedGenerate({ projectId, productionRevision, cast, restyleSegments, title, onClose, onChanged }: Props) {
    const [targets] = useState(() => cast.filter((item) => !item.locked && !mediaBusy(item.imageStatus)));
    const [skipped] = useState(() => cast.length - targets.length);
    const rows = useRef(new Map<string, RowState>());
    const [states, setStates] = useState<Record<string, Omit<RowState, "execute">>>({});
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const register = (id: string, value: RowState) => {
        rows.current.set(id, value);
        setStates((previous) =>
            JSON.stringify(previous[id]) === JSON.stringify({ ready: value.ready, quoted: value.quoted, accepted: value.accepted }) ? previous : { ...previous, [id]: { ready: value.ready, quoted: value.quoted, accepted: value.accepted } },
        );
    };
    const ready = Object.values(states).filter((item) => item.ready && !item.accepted).length;
    const accepted = Object.values(states).filter((item) => item.accepted).length;
    const execute = async () => {
        setBusy(true);
        setError("");
        try {
            for (const target of targets) {
                const row = rows.current.get(target.id);
                if (row?.ready && !row.accepted) await row.execute();
            }
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "部分项目尚未受理，已受理结果保留");
        } finally {
            setBusy(false);
            onChanged();
        }
    };
    return (
        <AppModal
            open
            title={title}
            width={760}
            onCancel={() => !busy && onClose()}
            maskClosable={!busy}
            closable={!busy}
            footer={
                <>
                    <Button disabled={busy} onClick={onClose}>
                        关闭
                    </Button>
                    <Button type="primary" disabled={!ready} loading={busy} onClick={() => void execute()}>
                        提交已就绪的 {ready} 项
                    </Button>
                </>
            }
        >
            <p role="status">
                已选择 {targets.length} 项{skipped ? ` · 跳过 ${skipped} 项锁定或处理中内容` : ""}
                {accepted ? ` · 已提交 ${accepted} 项` : ""}
            </p>
            {error ? (
                <p role="alert" className="drama-sg-note is-error">
                    {error}
                </p>
            ) : null}
            <div className="drama-batch-preview">
                {targets.map((item) => (
                    <CastBatchRow key={item.id} projectId={projectId} productionRevision={productionRevision} cast={item} restyleSegments={restyleSegments} register={register} />
                ))}
            </div>
        </AppModal>
    );
}
function CastBatchRow({ projectId, productionRevision, cast, restyleSegments, register }: { projectId: string; productionRevision: number; cast: DramaCast; restyleSegments: boolean; register: (id: string, state: RowState) => void }) {
    const [accepted, setAccepted] = useState(false);
    const action = useDramaActionPreview(
        projectId,
        `cast:${cast.id}`,
        accepted ? null : { operation: "cast.regenerate", target: { castId: cast.id }, input: { onlySelected: true, restyleSegments }, expectedProductionRevision: productionRevision, expectedRevision: cast.revision, dispatchPolicy: "selected_only" },
        () => setAccepted(true),
    );
    const registerRef = useRef(register);
    registerRef.current = register;
    useEffect(() => {
        registerRef.current(cast.id, { ready: action.canExecute, quoted: action.quoted, accepted, execute: action.execute });
    });
    return (
        <section>
            <strong>{cast.lookName ? `${cast.name} · ${cast.lookName}` : cast.name}</strong>
            {accepted ? <p role="status">已受理</p> : action.notice}
        </section>
    );
}
