import { useEffect, useState } from "react";
import { App, Button, Checkbox, Select, Spin } from "antd";
import { Check, WandSparkles } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { findDramaAssetMatches, buildDramaAssetCompletion, type DramaAssetMatch } from "@/lib/drama/asset-match";
import { updateDramaSegmentReferences, getDramaEpisode, type DramaCast, type DramaEpisodeRow, type DramaSegment } from "@/services/api/drama";
import { CAST_KIND_LABEL } from "../drama-shared";

type Row = { episodeId: string; episodeNumber: number; segment: DramaSegment; matches: DramaAssetMatch[] };
const choiceKey = (row: Row, name: string) => `${row.episodeId}:${row.segment.index}:${name}`;
export function AssetMatchDialog({ projectId, episodes, segmentIndex, cast, onClose, onChanged }: { projectId: string; episodes: DramaEpisodeRow[]; segmentIndex?: number; cast: DramaCast[]; onClose: () => void; onChanged: () => void }) {
    const { message } = App.useApp();
    const [rows, setRows] = useState<Row[]>([]);
    const [choices, setChoices] = useState<Record<string, string>>({});
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");
    const [skipped, setSkipped] = useState(0);
    const [completed, setCompleted] = useState<string[]>([]);
    const [result, setResult] = useState("");
    useEffect(() => {
        const abort = new AbortController();
        async function load() {
            const next: Row[] = [];
            const defaults: Record<string, string> = {};
            let skip = 0;
            for (const episode of episodes) {
                const detail = await getDramaEpisode(projectId, episode.id, abort.signal);
                for (const segment of detail.segments) {
                    if (segmentIndex !== undefined && segment.index !== segmentIndex) continue;
                    if (!segment.videoPrompt || ["running", "queued"].includes(segment.promptStatus) || ["running", "queued"].includes(segment.videoStatus)) {
                        skip++;
                        continue;
                    }
                    const matches = findDramaAssetMatches(
                        segment,
                        detail.shots.filter((shot) => shot.segmentIndex === segment.index),
                        cast,
                    );
                    if (!matches.length) continue;
                    const row = { episodeId: episode.id, episodeNumber: episode.number, segment, matches };
                    next.push(row);
                    for (const match of matches) if (!match.ambiguous) defaults[choiceKey(row, match.name)] = match.candidates[0].id;
                }
            }
            if (!abort.signal.aborted) {
                setRows(next);
                setChoices(defaults);
                setSkipped(skip);
                setLoading(false);
            }
        }
        void load().catch((error: unknown) => {
            if (!abort.signal.aborted) {
                setError(error instanceof Error ? error.message : "读取资产失败");
                setLoading(false);
            }
        });
        return () => abort.abort();
        // Scope is fixed for the lifetime of this dialog; polling must not erase selections.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);
    const apply = async () => {
        setSaving(true);
        setError("");
        setResult("");
        let saved = 0;
        try {
            for (const row of rows) {
                const rowId = `${row.episodeId}:${row.segment.index}`;
                if (completed.includes(rowId)) continue;
                const selected = [...new Set(row.matches.map((match) => choices[choiceKey(row, match.name)]).filter(Boolean))].map((id) => cast.find((item) => item.id === id)!).filter(Boolean);
                if (!selected.length) continue;
                const latest = (await getDramaEpisode(projectId, row.episodeId)).segments.find((item) => item.index === row.segment.index);
                if (
                    !latest ||
                    latest.revision !== row.segment.revision ||
                    latest.videoPrompt !== row.segment.videoPrompt ||
                    JSON.stringify(latest.request.references) !== JSON.stringify(row.segment.request.references) ||
                    ["running", "queued"].includes(latest.promptStatus) ||
                    ["running", "queued"].includes(latest.videoStatus)
                )
                    throw new Error(`第 ${row.episodeNumber} 集第 ${row.segment.index + 1} 段已发生变化，请关闭后重新匹配，避免覆盖编辑。`);
                const patch = buildDramaAssetCompletion(latest, selected, cast);
                if (patch.referenceCastIds || patch.videoPromptOverride !== undefined) {
                    await updateDramaSegmentReferences(projectId, row.episodeId, latest.index, { referenceCastIds: patch.referenceCastIds, videoPromptOverride: patch.videoPromptOverride });
                    saved++;
                }
                setCompleted((current) => [...current, rowId]);
            }
            const text = saved ? `已补齐 ${saved} 个片段的资产引用` : "引用已完整，无需重复保存";
            setResult(text);
            message.success(text);
        } catch (error) {
            setError(`${saved ? `已保存 ${saved} 段。` : ""}${error instanceof Error ? error.message : "保存失败"}`);
        } finally {
            onChanged();
            setSaving(false);
        }
    };
    return (
        <AppModal
            open
            onCancel={saving ? undefined : onClose}
            title="匹配资产引用"
            width={680}
            footer={
                <>
                    <Button disabled={saving} onClick={onClose}>
                        {result ? "完成" : "关闭"}
                    </Button>
                    <Button type="primary" icon={<WandSparkles className="size-4" />} loading={saving} disabled={loading || !rows.length || !Object.values(choices).some(Boolean) || Boolean(result)} onClick={() => void apply()}>
                        补齐引用
                    </Button>
                </>
            }
            rootClassName="drama-root"
        >
            <p className="drama-match-intro">为{segmentIndex === undefined ? `全部 ${episodes.length} 集` : "当前片段"}匹配角色、场景和道具，有重名时选择对应资产。</p>
            {loading ? (
                <Spin description="正在核对分镜和资产…">
                    <div className="drama-match-loading" />
                </Spin>
            ) : null}
            {skipped ? <p className="drama-match-note">{skipped} 个片段尚未就绪或正在生成，本次跳过。</p> : null}
            <div className="drama-match-rows thin-scrollbar">
                {rows.map((row) => (
                    <section key={`${row.episodeId}:${row.segment.index}`}>
                        <strong>
                            第 {row.episodeNumber} 集 / 片段 {row.segment.index + 1} · {row.segment.title}
                            {completed.includes(`${row.episodeId}:${row.segment.index}`) ? <Check className="size-4" /> : null}
                        </strong>
                        {row.matches.map((match) => (
                            <div className="drama-match-option" key={match.name}>
                                <span>{match.name}</span>
                                {match.ambiguous ? (
                                    <Select
                                        aria-label={`${match.name}匹配资产`}
                                        disabled={saving || completed.includes(`${row.episodeId}:${row.segment.index}`)}
                                        placeholder="存在重名，请选择"
                                        allowClear
                                        value={choices[choiceKey(row, match.name)] || undefined}
                                        options={match.candidates.map((cast) => ({ value: cast.id, label: `${cast.name} · ${CAST_KIND_LABEL[cast.kind]} · ${cast.role || cast.description.slice(0, 24)}` }))}
                                        onChange={(id) => setChoices((current) => ({ ...current, [choiceKey(row, match.name)]: id || "" }))}
                                    />
                                ) : (
                                    <Checkbox
                                        checked={Boolean(choices[choiceKey(row, match.name)])}
                                        disabled={saving || completed.includes(`${row.episodeId}:${row.segment.index}`)}
                                        onChange={(event) => setChoices((current) => ({ ...current, [choiceKey(row, match.name)]: event.target.checked ? match.candidates[0].id : "" }))}
                                    >
                                        {CAST_KIND_LABEL[match.candidates[0].kind]} · {match.candidates[0].name}
                                    </Checkbox>
                                )}
                            </div>
                        ))}
                    </section>
                ))}
            </div>
            {!loading && !rows.length && !error ? <p>没有发现可匹配的资产名称。可在提示词里输入 @ 手动插入已有参考图。</p> : null}
            {error ? (
                <p className="drama-sg-note is-error" role="alert">
                    {error}
                </p>
            ) : null}
            {result ? <p role="status">{result}</p> : null}
        </AppModal>
    );
}
