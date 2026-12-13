import { useEffect, useRef, useState } from "react";
import { Button, Input, InputNumber, Select } from "antd";
import { TRANSITION_LABEL } from "@/lib/drama/storyboard";
import type { DramaShot, DramaShotEditBaseline, DramaShotPatch, DramaTransition } from "@/services/api/drama";
import { useDramaEditParticipant } from "./edit-guard";
import { useDramaLocalEdit } from "./local-edit-draft";

export type ShotSaveResult = { shot: DramaShot; episodeRevision: number; segmentRevision?: number; segmentId?: string };
type ShotFields = Pick<DramaShot, "dialogue" | "speaker" | "action" | "imagePrompt" | "shotSize" | "camera"> & { durationSeconds: number; transition: DramaTransition };
const fields = (shot: DramaShot): ShotFields => ({
    dialogue: shot.dialogue,
    speaker: shot.speaker,
    action: shot.action,
    imagePrompt: shot.imagePrompt,
    shotSize: shot.shotSize,
    camera: shot.camera,
    transition: shot.transition || "cut",
    durationSeconds: shot.durationMs / 1000,
});
const same = (left: unknown, right: unknown) => JSON.stringify(left) === JSON.stringify(right);

export function ShotEditor({ shot, baseline, onPatch }: { shot: DramaShot; baseline: DramaShotEditBaseline; onPatch: (patch: DramaShotPatch) => Promise<ShotSaveResult> }) {
    const [draft, setDraft] = useState(() => fields(shot));
    const current = useRef(draft);
    const base = useRef({ fields: fields(shot), version: baseline });
    const [pending, setPending] = useState(false);
    const [error, setError] = useState("");
    const [conflict, setConflict] = useState(false);
    const saving = useRef<Promise<void> | null>(null);
    current.current = draft;
    const dirty = !same(draft, base.current.fields);
    const localDraft = useDramaLocalEdit(shot.projectId, `shot:${shot.id}`, base.current, { fields: draft, version: base.current.version }, dirty, (saved) => {
        if (!saved.value.fields || !saved.baseline.fields || typeof saved.value.fields.dialogue !== "string" || typeof saved.value.fields.durationSeconds !== "number") throw new Error("invalid draft");
        base.current = saved.baseline;
        current.current = saved.value.fields;
        setDraft(saved.value.fields);
        setConflict(!same(saved.baseline.version, baseline));
    });
    useEffect(() => {
        if (saving.current) return;
        if (same(current.current, base.current.fields)) {
            base.current = { fields: fields(shot), version: baseline };
            setDraft(base.current.fields);
            setConflict(false);
        } else if (!same(base.current.version, baseline)) setConflict(true);
    }, [shot, baseline.expectedEpisodeRevision, baseline.expectedSegmentRevision, baseline.expectedSegmentId]);
    const save = () => {
        if (saving.current) return saving.current;
        if (same(current.current, base.current.fields)) return Promise.resolve();
        if (conflict) return Promise.reject(new Error("镜头已有新版本，请核对后再保存"));
        setPending(true);
        setError("");
        const value = current.current;
        const patch = Object.fromEntries(Object.entries(value).filter(([key, value]) => value !== base.current.fields[key as keyof ShotFields]));
        const operation = onPatch({ ...patch, ...base.current.version })
            .then((result) => {
                base.current = { fields: fields(result.shot), version: { expectedEpisodeRevision: result.episodeRevision, expectedSegmentRevision: result.segmentRevision, expectedSegmentId: result.segmentId } };
                current.current = base.current.fields;
                setDraft(base.current.fields);
                setConflict(false);
                void localDraft.clear().catch(() => {});
            })
            .catch((reason: unknown) => {
                setError(reason instanceof Error ? reason.message : "保存失败");
                throw reason;
            })
            .finally(() => {
                saving.current = null;
                setPending(false);
            });
        saving.current = operation;
        return operation;
    };
    const discard = () => {
        base.current = { fields: fields(shot), version: baseline };
        current.current = base.current.fields;
        setDraft(base.current.fields);
        setConflict(false);
        setError("");
        void localDraft.clear().catch(() => {});
    };
    useDramaEditParticipant(`shot:${shot.projectId}:${shot.id}`, {
        changed: () => !same(current.current, base.current.fields) || Boolean(saving.current),
        save,
        discard,
        preserve: localDraft.preserve,
        savedSegments: () => {
            const { expectedSegmentId, expectedSegmentRevision } = base.current.version;
            return expectedSegmentId && expectedSegmentRevision !== undefined ? [{ id: expectedSegmentId, revision: expectedSegmentRevision }] : [];
        },
    });
    const update = <K extends keyof ShotFields>(key: K, value: ShotFields[K]) => {
        const next = { ...current.current, [key]: value };
        current.current = next;
        setDraft(next);
    };
    const commit = () => {
        void save().catch(() => {});
    };
    const text = (key: "dialogue" | "action" | "imagePrompt", label: string, rows = 1) => (
        <label className="drama-sd-field">
            <span className="drama-sd-label">{label}</span>
            <Input.TextArea aria-label={label} value={draft[key]} disabled={pending} autoSize={{ minRows: rows, maxRows: 5 }} onChange={(event) => update(key, event.target.value)} onBlur={commit} />
        </label>
    );
    return (
        <div className="drama-sd-form">
            {localDraft.notice}
            {text("dialogue", "台词")}
            <div className="drama-sd-row">
                <label className="drama-sd-field">
                    <span className="drama-sd-label">说话人</span>
                    <Input aria-label="说话人" placeholder="旁白" value={draft.speaker} disabled={pending} onChange={(event) => update("speaker", event.target.value)} onBlur={commit} />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">时长</span>
                    <InputNumber
                        aria-label="镜头时长"
                        className="!w-full"
                        min={1}
                        max={60}
                        step={0.5}
                        precision={1}
                        suffix="秒"
                        value={draft.durationSeconds}
                        disabled={pending}
                        onChange={(value) => value !== null && update("durationSeconds", value)}
                        onBlur={commit}
                        onPressEnter={commit}
                    />
                </label>
            </div>
            <div className="drama-sd-row is-three">
                <label className="drama-sd-field">
                    <span className="drama-sd-label">景别</span>
                    <Select
                        aria-label="景别"
                        className="w-full"
                        placeholder="自动"
                        value={draft.shotSize || undefined}
                        disabled={pending}
                        options={["特写", "近景", "中景", "全景", "远景"].map((value) => ({ value, label: value }))}
                        onChange={(value) => {
                            update("shotSize", value);
                            commit();
                        }}
                    />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">运镜</span>
                    <Select
                        aria-label="运镜"
                        className="w-full"
                        placeholder="自动"
                        value={draft.camera || undefined}
                        disabled={pending}
                        options={["固定", "推", "拉", "摇", "横移", "跟", "环绕", "升降", "手持"].map((value) => ({ value, label: value }))}
                        onChange={(value) => {
                            update("camera", value);
                            commit();
                        }}
                    />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">转场</span>
                    <Select
                        aria-label="转场"
                        className="w-full"
                        value={draft.transition}
                        disabled={pending || shot.position === 0}
                        options={(Object.keys(TRANSITION_LABEL) as DramaTransition[]).map((value) => ({ value, label: TRANSITION_LABEL[value] }))}
                        onChange={(value) => {
                            update("transition", value);
                            commit();
                        }}
                    />
                </label>
            </div>
            {text("action", "动作", 2)}
            {text("imagePrompt", "起幅画面", 2)}
            {shot.sourceQuote ? (
                <div className="drama-sd-quote">
                    <span className="drama-sd-label">原文</span>
                    <p>「{shot.sourceQuote}」</p>
                </div>
            ) : null}
            {conflict ? (
                <div role="alert">
                    <p>镜头已有新版本，当前修改已保留。</p>
                    <Button
                        size="small"
                        onClick={() => {
                            base.current.version = baseline;
                            setConflict(false);
                        }}
                    >
                        核对后按当前版本保存
                    </Button>
                    <Button size="small" onClick={discard}>
                        载入当前版本
                    </Button>
                </div>
            ) : null}
            {error ? (
                <p role="alert" className="drama-sg-note is-error">
                    {error}
                </p>
            ) : null}
            {dirty || pending ? (
                <Button size="small" loading={pending} disabled={conflict} onClick={commit}>
                    保存镜头修改
                </Button>
            ) : null}
        </div>
    );
}
