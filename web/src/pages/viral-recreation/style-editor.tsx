import { useState } from "react";
import { Input, InputNumber, Switch } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { viralRecreations as api, type RecreationStyle } from "@/services/api/viral-recreations";
import { CatalogMediaField } from "./catalog-fields";

export function StyleEditor({ value, onClose, onSave, report }: { value: RecreationStyle; onClose: () => void; onSave: (style: RecreationStyle) => void; report: (e: unknown) => void }) {
    const [style, setStyle] = useState(value);
    const [saving, setSaving] = useState(false);
    return (
        <AppModal
            open
            width={760}
            title={value.preset ? "编辑预置风格" : value.id ? "编辑个人风格" : "创建个人风格"}
            onCancel={onClose}
            okText={value.preset ? "保存版本" : "保存并使用"}
            confirmLoading={saving}
            onOk={() => {
                setSaving(true);
                void api
                    .saveStyle(style, value.version)
                    .then(onSave)
                    .catch(report)
                    .finally(() => setSaving(false));
            }}
        >
            <div className="vr-form">
                <label>
                    风格名称
                    <Input value={style.name} onChange={(event) => setStyle({ ...style, name: event.target.value })} maxLength={200} />
                </label>
                <label>
                    风格说明
                    <Input.TextArea value={style.description} onChange={(event) => setStyle({ ...style, description: event.target.value })} autoSize={{ minRows: 3 }} placeholder="描述画面质感、色彩、光线与表现方式" />
                </label>
                <CatalogMediaField title="风格参考图（首张为封面）" kind="image" max={8} value={style.images} onChange={(images) => setStyle({ ...style, images })} />
                {value.preset && (
                    <>
                        <CatalogMediaField title="风格预览视频" kind="video" value={style.preview ? [style.preview] : []} onChange={(items) => setStyle({ ...style, preview: items[0] })} />
                        <label>
                            排序权重
                            <InputNumber value={style.weight} onChange={(weight) => setStyle({ ...style, weight: weight ?? 0 })} />
                        </label>
                        <label className="vr-inline">
                            上架
                            <Switch checked={style.published} onChange={(published) => setStyle({ ...style, published })} />
                        </label>
                    </>
                )}
                <p className="vr-muted">保存风格不会触发生成或扣费。调整图片、顺序或说明会保存新版本，已有作品保留原始输入。</p>
            </div>
        </AppModal>
    );
}
