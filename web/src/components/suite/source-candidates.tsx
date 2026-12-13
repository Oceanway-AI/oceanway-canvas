import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "antd";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { AppModal } from "@/components/ui/product/app-modal";
import { useUserStore } from "@/stores/use-user-store";
import { appProduct } from "@/lib/app-product";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { adoptSuiteCandidate, enableSuiteProduct, getSuiteSourceCandidates, getSuiteSourceProject, type SuiteAdoptInput, type SuiteCandidate } from "@/services/api/suite";
import { readSuiteCommand, submitSuiteCommand } from "@/services/suite-command";
import { SuiteSourceLauncher } from "./source-launcher";
import { candidateSlot, SuiteCandidateMedia } from "./candidate-media";

export function SuiteSourceCandidates({ projectId, open: controlledOpen, onOpenChange }: { projectId: string; open?: boolean; onOpenChange?: (open: boolean) => void }) {
    const enabled = useUserStore((state) => Boolean(state.user));
    const scope = useUserStore((state) => `${state.user?.id || ""}:${state.workspaceContext?.workspaceId || ""}`);
    const [localOpen, setLocalOpen] = useState(false);
    const open = controlledOpen ?? localOpen;
    const setOpen = onOpenChange ?? setLocalOpen;
    if (!enabled || appProduct === "studio") return null;
    return (
        <>
            {controlledOpen === undefined && <Button onClick={() => setOpen(true)}>候选与采用</Button>}
            <AppDrawer title="候选与采用" open={open} onClose={() => setOpen(false)} size={540}>
                {open ? <SourceCandidateContent key={`${scope}:${projectId}`} projectId={projectId} scope={scope} /> : null}
            </AppDrawer>
        </>
    );
}

export function SourceCandidateContent({ projectId, scope }: { projectId: string; scope: string }) {
    const client = useQueryClient();
    const [selected, setSelected] = useState<SuiteCandidate | null>(null);
    const sourceKey = ["suite-source", scope, projectId];
    const candidateKey = ["suite-inbox", scope, projectId];
    const recoveryKey = ["suite-adopt-recovery", scope, projectId];
    const source = useQuery({ queryKey: sourceKey, queryFn: ({ signal }) => getSuiteSourceProject(projectId, signal), retry: false, gcTime: 0, staleTime: 0 });
    const candidates = useQuery({ queryKey: candidateKey, queryFn: ({ signal }) => getSuiteSourceCandidates(projectId, signal), retry: false, gcTime: 0, staleTime: 0 });
    const recovery = useQuery({ queryKey: recoveryKey, queryFn: () => readSuiteCommand<SuiteAdoptInput>("candidate-adopt", projectId), retry: false, gcTime: 0 });
    const refresh = () => {
        void client.invalidateQueries({ queryKey: sourceKey });
        void client.invalidateQueries({ queryKey: candidateKey });
    };
    const adopt = useMutation({
        mutationFn: (input: SuiteAdoptInput) => submitSuiteCommand("candidate-adopt", projectId, input, (request) => adoptSuiteCandidate(projectId, request)),
        onSuccess: () => {
            setSelected(null);
            refresh();
            void client.invalidateQueries({ predicate: (query) => query.queryKey[0] === "drama" });
        },
        onSettled: () => {
            void client.invalidateQueries({ queryKey: recoveryKey });
        },
    });
    const enable = useMutation({
        mutationFn: async () => {
            const session = captureUserSession();
            if (!source.data) throw new Error("请重新核对项目");
            await enableSuiteProduct(projectId, source.data.revision);
            assertCurrentUserSession(session);
        },
        onSuccess: refresh,
    });
    if (source.isPending || candidates.isPending) return <p role="status">正在核对当前项目、候选和采用历史…</p>;
    if (source.error || candidates.error)
        return (
            <div>
                <p role="alert" className="text-destructive">
                    {(source.error || candidates.error)!.message}
                </p>
                <Button onClick={refresh}>重新核对</Button>
            </div>
        );
    const snapshot = source.data;
    const compare = selected ? candidateSlot(snapshot.slots, selected.payload.target) : undefined;
    return (
        <section aria-label="来源候选与采用">
            <div className="mb-3 flex flex-wrap gap-2">
                <Button onClick={refresh} loading={source.isFetching || candidates.isFetching}>
                    刷新比较
                </Button>
                <SuiteSourceLauncher projectId={projectId} />
            </div>
            <p className="mb-3 text-sm text-muted-foreground">保存候选不会改动当前采用。确认采用时会核对候选固定的源版本、槽位版本与图片。</p>
            {!snapshot.slots.length && snapshot.ref.ownerProduct === "commerce" ? (
                <div className="my-3">
                    <p>此项目尚未登记目标商品。确认后会沿用已保存的商品事实。</p>
                    <Button loading={enable.isPending} onClick={() => enable.mutate()}>
                        确认本项目目标商品
                    </Button>
                </div>
            ) : null}
            {!snapshot.slots.length && snapshot.ref.ownerProduct === "drama" ? <p>请先在项目中准备首个镜头。</p> : null}
            {[adopt.error, enable.error, recovery.error].filter(Boolean).map((error, index) => (
                <p key={index} role="alert" className="my-2 text-destructive">
                    {error!.message}
                </p>
            ))}
            {adopt.isSuccess ? (
                <p role="status" className="my-2">
                    采用已确认，当前槽位和历史已更新。原草稿与方案内容保留。
                </p>
            ) : null}
            {recovery.data ? (
                <div className="my-3 rounded-lg border border-border p-3">
                    <p>上次采用结果尚未确认，请先恢复原命令。</p>
                    <Button loading={adopt.isPending} onClick={() => adopt.mutate(recovery.data!)}>
                        恢复上次采用结果
                    </Button>
                </div>
            ) : null}
            <h3 className="my-3 font-medium">当前采用</h3>
            {snapshot.slots.map((slot) => (
                <article key={JSON.stringify(slot.target)} className="mb-3 rounded-lg border border-border p-3">
                    <h4 className="font-medium">{slot.label}</h4>
                    <p className="my-2 whitespace-pre-wrap text-sm">{slot.excerpt}</p>
                    <p className="text-xs">
                        源版本 {slot.baseline.sourceRevision} / 槽位版本 {slot.baseline.slotRevision}
                    </p>
                    {slot.current ? <SuiteCandidateMedia media={slot.current} label="当前采用" /> : <p>尚未采用图片</p>}
                    <SuiteSourceLauncher projectId={projectId} target={slot.target} label="在主画布为此槽准备候选" />
                </article>
            ))}
            {snapshot.truncated ? <p>仅展示前 100 个镜头。</p> : null}
            <h3 className="my-3 font-medium">项目候选</h3>
            {candidates.data.items.map((candidate) => {
                const p = candidate.payload,
                    slot = candidateSlot(snapshot.slots, p.target);
                const stale = !slot || slot.baseline.sourceRevision !== p.baseline.sourceRevision || slot.baseline.slotRevision !== p.baseline.slotRevision || (slot.baseline.factsDigest || "") !== (p.baseline.factsDigest || "");
                const current = snapshot.slots.some((item) => item.current?.candidateId === p.id && item.current?.candidateVersion === p.version);
                return (
                    <article key={`${p.id}:${p.version}`} className="mb-3 rounded-lg border border-border p-3">
                        <h4 className="font-medium">
                            {slot?.label || "原目标不可用"} · 候选 v{p.version}
                        </h4>
                        <p className="text-xs">
                            比较基线：源 {p.baseline.sourceRevision} / 槽位 {p.baseline.slotRevision}
                            {p.target.targetSkuId ? ` · SKU ${p.target.targetSkuId}` : ""}
                        </p>
                        <SuiteCandidateMedia media={p.media} label={`候选 v${p.version}`} />
                        <p className="my-2 text-sm">{current ? "当前正在采用此候选" : stale ? "源内容或采用已变化，请回主画布重新比较并保存新候选版本。" : "可比较并明确采用"}</p>
                        <div className="flex flex-wrap gap-2">
                            <Button
                                disabled={stale || current || adopt.isPending || recovery.isPending || Boolean(recovery.data)}
                                onClick={() => {
                                    adopt.reset();
                                    setSelected(candidate);
                                }}
                            >
                                比较并采用此版本
                            </Button>
                            {slot ? <SuiteSourceLauncher projectId={projectId} target={p.target} label="返回主画布比较" /> : null}
                        </div>
                    </article>
                );
            })}
            {!candidates.data.items.length ? <p>还没有候选。可在主画布保存图片候选后返回比较。</p> : null}
            {candidates.data.truncated ? <p>仅展示最近 100 个收到的候选版本。</p> : null}
            <h3 className="my-3 font-medium">采用历史</h3>
            {candidates.data.history.map((item) => (
                <article className="mb-3 rounded-lg border border-border p-3" key={item.id}>
                    <p className="text-sm">
                        {new Date(item.createdAt).toLocaleString()} · 候选 v{item.candidateVersion} · 槽位版本 {item.slotRevision}
                    </p>
                    <SuiteCandidateMedia media={item} label="历史采用" />
                </article>
            ))}
            {!candidates.data.history.length ? <p>尚无采用记录。</p> : null}
            {candidates.data.historyTruncated ? <p>仅展示最近 100 条采用历史。</p> : null}
            <AppModal
                title="确认采用固定图片版本"
                open={Boolean(selected)}
                onCancel={() => {
                    if (!adopt.isPending) setSelected(null);
                }}
                footer={null}
            >
                {selected ? (
                    <div className="space-y-3">
                        <p>{compare?.label || "原目标已不可用"}</p>
                        <p className="whitespace-pre-wrap text-sm">{compare?.excerpt}</p>
                        <div className="grid grid-cols-2 gap-3">
                            <div>{compare?.current ? <SuiteCandidateMedia media={compare.current} label="当前采用" /> : <p>当前尚未采用</p>}</div>
                            <SuiteCandidateMedia media={selected.payload.media} label={`待采用候选 v${selected.payload.version}`} />
                        </div>
                        <p>将替换此槽的当前图片，并保留原采用历史。商品事实、原剧本和方案不因采用而改写。</p>
                        {adopt.error ? (
                            <p role="alert" className="text-destructive">
                                {adopt.error.message}
                            </p>
                        ) : null}
                        <div className="flex gap-2">
                            <Button type="primary" loading={adopt.isPending} disabled={!compare || Boolean(recovery.data)} onClick={() => adopt.mutate({ candidateId: selected.payload.id, candidateVersion: selected.payload.version })}>
                                确认采用此版本
                            </Button>
                            <Button disabled={adopt.isPending} onClick={() => setSelected(null)}>
                                取消
                            </Button>
                        </div>
                    </div>
                ) : null}
            </AppModal>
        </section>
    );
}
