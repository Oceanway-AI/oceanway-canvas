import { useEffect, useState } from "react";
import { Button, Input } from "antd";
import { ArrowDown, ArrowUp, X } from "lucide-react";
import { PlatformMaterialPicker } from "@/components/assets/platform-material-picker";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import { viralRecreations as api, type RecreationMedia } from "@/services/api/viral-recreations";
import { mediaURL, RecreationPlayer } from "./media";

export function CatalogMediaField({ title, kind, value, max = 1, onChange }: { title: string; kind: "image" | "video"; value: RecreationMedia[]; max?: number; onChange: (value: RecreationMedia[]) => void }) {
    const [picking, setPicking] = useState(false);
    return (
        <section>
            <div className="vr-section-title">
                <span>
                    {title} · {value.length}/{max}
                </span>
                <Button size="small" onClick={() => setPicking(true)}>
                    {max === 1 ? "选择 / 替换" : "添加图片"}
                </Button>
            </div>
            <div className={kind === "image" ? "vr-reference-images" : "vr-catalog-video"}>
                {value.map((item, index) => (
                    <div className="vr-ref" key={item.resourceId}>
                        {kind === "image" ? <img src={mediaURL(item)} alt={`${title} ${index + 1}`} /> : <RecreationPlayer media={item} label={title} />}
                        <div className="vr-inline">
                            {max > 1 && (
                                <>
                                    <Button
                                        size="small"
                                        aria-label="前移图片"
                                        icon={<ArrowUp size={12} />}
                                        disabled={!index}
                                        onClick={() => {
                                            const next = [...value];
                                            [next[index - 1], next[index]] = [next[index], next[index - 1]];
                                            onChange(next);
                                        }}
                                    />
                                    <Button
                                        size="small"
                                        aria-label="后移图片"
                                        icon={<ArrowDown size={12} />}
                                        disabled={index === value.length - 1}
                                        onClick={() => {
                                            const next = [...value];
                                            [next[index + 1], next[index]] = [next[index], next[index + 1]];
                                            onChange(next);
                                        }}
                                    />
                                </>
                            )}
                            <Button size="small" aria-label={`移除${title}`} icon={<X size={12} />} onClick={() => onChange(value.filter((_, i) => i !== index))} />
                        </div>
                    </div>
                ))}
            </div>
            {picking && (
                <PlatformMaterialPicker
                    open
                    multiple={max > 1}
                    imageReferences={kind === "image"}
                    title={title}
                    onClose={() => setPicking(false)}
                    disabledReason={(type) => (type !== kind ? "请选择对应类型的素材" : undefined)}
                    onInsert={async (items) => {
                        const next = max === 1 ? [] : [...value];
                        for (const item of items) {
                            if (!("storageKey" in item)) throw new Error("素材尚未保存完成");
                            const id = resourceIdFromStorageKey(item.storageKey);
                            if (!id) throw new Error("素材尚未保存完成");
                            const media = await api.media(id);
                            if (media.kind !== kind) throw new Error("素材类型不匹配");
                            if (!next.some((old) => old.assetId === media.assetId && old.versionId === media.versionId)) next.push(media);
                        }
                        if (next.length > max) throw new Error(`最多选择 ${max} 项素材`);
                        onChange(next);
                        setPicking(false);
                    }}
                />
            )}
        </section>
    );
}

export function CatalogParameters({ value, onChange, onValidityChange }: { value: Record<string, unknown>; onChange: (value: Record<string, unknown>) => void; onValidityChange: (valid: boolean) => void }) {
    const [text, setText] = useState(() => JSON.stringify(value, null, 2));
    const [error, setError] = useState("");
    useEffect(() => {
        onValidityChange(!error);
    }, [error, onValidityChange]);
    return (
        <section>
            <h3>建议输出参数</h3>
            <p className="vr-muted">建议值会映射到用户所选模型；不会替用户更换型号。</p>
            <Input.TextArea
                aria-label="建议输出参数 JSON"
                value={text}
                status={error ? "error" : undefined}
                autoSize={{ minRows: 3, maxRows: 12 }}
                onChange={(event) => {
                    setText(event.target.value);
                    try {
                        const parsed: unknown = JSON.parse(event.target.value);
                        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error('请填写 JSON 对象，例如 {"/duration": 5}。');
                        setError("");
                        onChange(parsed as Record<string, unknown>);
                    } catch (cause) {
                        setError(cause instanceof SyntaxError ? "JSON 格式有误，请检查引号、逗号和括号。" : (cause as Error).message);
                    }
                }}
            />
            {error && <p role="alert">{error}</p>}
        </section>
    );
}
