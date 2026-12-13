import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Select } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { AssetLibraryPickerModal } from "@/components/assets/asset-library-picker-modal";
import { getSuiteCanvasCandidates, saveSuiteCandidate, type SuiteCandidate, type SuiteSaveInput, type SuiteSlot, type SuiteSnapshot } from "@/services/api/suite";
import { readSuiteCommand, submitSuiteCommand } from "@/services/suite-command";
import { candidateSlot, SuiteCandidateMedia } from "./candidate-media";

type Editor = { slot: SuiteSlot; input: SuiteSaveInput };
export function SuiteCanvasCandidates({ canvasId, scope, source }: { canvasId: string; scope: string; source: SuiteSnapshot }) {
    const client = useQueryClient();
    const [editor, setEditor] = useState<Editor | null>(null);
    const [picker, setPicker] = useState(false);
    const key = ["suite-candidates", scope, canvasId];
    const recoveryKey = ["suite-save-recovery", scope, canvasId];
    const candidates = useQuery({ queryKey: key, queryFn: ({ signal }) => getSuiteCanvasCandidates(canvasId, signal), retry: false, staleTime: 0, gcTime: 0 });
    const recovery = useQuery({ queryKey: recoveryKey, queryFn: () => readSuiteCommand<SuiteSaveInput>("candidate-save", canvasId), retry: false, gcTime: 0 });
    const save = useMutation({
        mutationFn: (input: SuiteSaveInput) => submitSuiteCommand("candidate-save", canvasId, input, saveSuiteCandidate),
        onSuccess: () => {
            setEditor(null);
            void client.invalidateQueries({ queryKey: key });
        },
        onSettled: () => {
            void client.invalidateQueries({ queryKey: recoveryKey });
        },
    });
    const edit = (slot: SuiteSlot, old?: SuiteCandidate) => {
        save.reset();
        setEditor({
            slot,
            input: {
                canvasId,
                ...(old ? { candidateId: old.payload.id } : {}),
                expectedVersion: old?.payload.version || 0,
                target: { ...slot.target, ...(old?.payload.target.targetSkuId ? { targetSkuId: old.payload.target.targetSkuId } : {}) },
                baseline: { ...slot.baseline },
                media: old?.payload.media || { assetId: "", versionId: "", fileId: "", sha256: "" },
            },
        });
    };
    return (
        <section aria-label="私人图片候选">
            <h3 className="mb-2 font-medium">目标槽与私人候选</h3>
            <p className="mb-3 text-sm text-muted-foreground">保存候选后，同一项目的各站视图都可比较；只有明确采用才更新当前结果。</p>
            {source.slots.map((slot) => (
                <article key={JSON.stringify(slot.target)} className="mb-3 rounded-lg border border-border p-3">
                    <h4 className="font-medium">{slot.label}</h4>
                    <p className="my-2 whitespace-pre-wrap text-sm text-muted-foreground">{slot.excerpt}</p>
                    <p className="text-xs">
                        源版本 {slot.baseline.sourceRevision} · 槽位版本 {slot.baseline.slotRevision}
                    </p>
                    {slot.current ? <SuiteCandidateMedia media={slot.current} label="当前采用" /> : <p className="my-2 text-sm">尚未采用图片</p>}
                    <Button disabled={Boolean(recovery.data) || recovery.isPending} onClick={() => edit(slot)}>
                        保存图片候选
                    </Button>
                </article>
            ))}
            {!source.slots.length ? <p>请先回来源项目准备镜头或确认商品。</p> : null}
            {source.truncated ? <p>仅展示前 100 个镜头。</p> : null}
            {recovery.data ? (
                <div role="status" className="my-3 rounded-lg border border-border p-3">
                    <p>上次保存结果尚未确认。可恢复原目标、图片与命令。</p>
                    <Button loading={save.isPending} onClick={() => save.mutate(recovery.data!)}>
                        恢复上次保存
                    </Button>
                </div>
            ) : null}
            {[candidates.error, recovery.error, save.error].filter(Boolean).map((error, index) => (
                <p key={index} role="alert" className="my-2 text-destructive">
                    {error!.message}
                </p>
            ))}
            <div className="my-3 flex items-center justify-between">
                <h3 className="font-medium">已保存候选</h3>
                <Button loading={candidates.isFetching} onClick={() => void candidates.refetch()}>
                    刷新候选
                </Button>
            </div>
            {candidates.data?.items.map((candidate) => {
                const p = candidate.payload;
                const slot = candidateSlot(source.slots, p.target);
                const latest = !candidates.data!.items.some((other) => other.payload.id === p.id && other.payload.version > p.version);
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
                        <p role="status" className="my-2 text-sm">
                            已保存在本项目，等待明确采用
                        </p>
                        <div className="flex flex-wrap gap-2">
                            {latest && slot ? (
                                <Button disabled={Boolean(recovery.data) || recovery.isPending} onClick={() => edit(slot, candidate)}>
                                    重新比较并保存新版本
                                </Button>
                            ) : null}
                        </div>
                    </article>
                );
            })}
            {candidates.data && !candidates.data.items.length ? <p className="text-sm text-muted-foreground">还没有私人候选。</p> : null}
            {candidates.data?.truncated ? <p>仅展示最近 100 个候选版本。</p> : null}
            <AppModal
                title={editor ? `${editor.slot.label} · ${editor.input.candidateId ? "保存新候选版本" : "保存私人候选"}` : "保存候选"}
                open={Boolean(editor)}
                onCancel={() => {
                    if (!save.isPending) setEditor(null);
                }}
                footer={null}
            >
                {editor ? (
                    <div className="space-y-3">
                        <p>
                            比较基线：源版本 {editor.input.baseline.sourceRevision} / 槽位版本 {editor.input.baseline.slotRevision}
                        </p>
                        <p className="whitespace-pre-wrap text-sm">{editor.slot.excerpt}</p>
                        {editor.slot.skuIds?.length ? (
                            <label className="block">
                                目标 SKU
                                <Select
                                    className="mt-1 w-full"
                                    value={editor.input.target.targetSkuId || ""}
                                    options={[{ value: "", label: "商品主图（不限定 SKU）" }, ...editor.slot.skuIds.map((sku) => ({ value: sku, label: sku }))]}
                                    onChange={(value) => setEditor({ ...editor, input: { ...editor.input, target: { ...editor.input.target, targetSkuId: value } } })}
                                />
                            </label>
                        ) : null}
                        {editor.input.media.assetId ? <SuiteCandidateMedia media={editor.input.media} label="待保存图片" /> : <p>请选择一张已就绪图片。</p>}
                        <Button disabled={save.isPending} onClick={() => setPicker(true)}>
                            从素材库选择图片
                        </Button>
                        {save.error ? (
                            <p role="alert" className="text-destructive">
                                {save.error.message}
                            </p>
                        ) : null}
                        <div className="flex gap-2">
                            <Button type="primary" disabled={!editor.input.media.assetId || recovery.isPending || Boolean(recovery.data)} loading={save.isPending} onClick={() => save.mutate(editor.input)}>
                                仅保存私人候选
                            </Button>
                            <Button disabled={save.isPending} onClick={() => setEditor(null)}>
                                取消
                            </Button>
                        </div>
                    </div>
                ) : null}
            </AppModal>
            <AssetLibraryPickerModal
                open={picker && Boolean(editor)}
                remoteLibrary
                platformLibrary
                acceptRemoteItems
                remoteKind="image"
                mediaKinds={["image"]}
                multiple={false}
                items={[]}
                categoryLabels={{ material: "图片素材" }}
                title="选择固定图片版本"
                confirmLabel={() => "选择此图片"}
                onClose={() => setPicker(false)}
                remoteItemDisabledReason={(asset) => (asset.kind !== "image" || !asset.primaryVersionId || !asset.metadata?.platformFileId || !asset.metadata?.platformFileSHA256 ? "缺少固定图片版本" : undefined)}
                onConfirm={(_ids, items) => {
                    const asset = items?.[0]?.asset;
                    if (!editor || !asset || !asset.primaryVersionId || typeof asset.metadata?.platformFileId !== "string" || typeof asset.metadata?.platformFileSHA256 !== "string") throw new Error("请选择有完整版本信息的图片");
                    setEditor({ ...editor, input: { ...editor.input, media: { assetId: asset.id, versionId: asset.primaryVersionId, fileId: asset.metadata.platformFileId, sha256: asset.metadata.platformFileSHA256 } } });
                    setPicker(false);
                }}
            />
        </section>
    );
}
