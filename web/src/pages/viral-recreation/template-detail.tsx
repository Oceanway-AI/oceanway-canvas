import { useState } from "react";
import { Button, Tag } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import type { RecreationTemplate } from "@/services/api/viral-recreations";
import { DownloadMediaButton, mediaURL, RecreationPlayer } from "./media";
import { displayParameter } from "./options";

export function TemplateDetail({
    template,
    onClose,
    onApply,
    busy,
    report,
    adminPreview = false,
}: {
    template: RecreationTemplate;
    onClose: () => void;
    onApply: (exampleId?: string) => void;
    busy: boolean;
    report: (e: unknown) => void;
    adminPreview?: boolean;
}) {
    const [exampleId, setExampleId] = useState("");
    const example = template.examples.find((e) => e.id === exampleId);
    return (
        <AppModal open centered flush title={null} footer={null} width={1120} onCancel={onClose}>
            <div className="vr-detail">
                <div className="vr-detail-media">
                    <RecreationPlayer media={example?.video ?? template.video} label={example ? "配套示例" : "原参考视频"} key={example?.id ?? "source"} />
                    <div className="vr-example-strip">
                        <button aria-pressed={!exampleId} onClick={() => setExampleId("")}>
                            原参考
                        </button>
                        {template.examples.map((e, n) => (
                            <button key={e.id} aria-pressed={exampleId === e.id} onClick={() => setExampleId(e.id)}>
                                示例 {n + 1}
                            </button>
                        ))}
                    </div>
                    <DownloadMediaButton media={example?.video ?? template.video} name={example ? "下载配套示例" : "下载参考视频"} onError={report} />
                </div>
                <div className="vr-detail-info">
                    <span className="vr-eyebrow">爆款模板</span>
                    <h2>{template.title}</h2>
                    <p>{template.originalTitle}</p>
                    <div>
                        {template.tags.map((tag) => (
                            <Tag key={tag}>{tag}</Tag>
                        ))}
                    </div>
                    <p className="vr-muted">
                        参考热度 · {template.remixes.toLocaleString()} 次复刻 · {template.likes.toLocaleString()} 赞
                    </p>
                    <h3>人物与对象</h3>
                    <div className="vr-detail-images">
                        {(example?.images ?? template.images).map((image) => (
                            <img key={image.resourceId} src={mediaURL(image)} alt="模板配套参考图" />
                        ))}
                    </div>
                    <h3>提示词</h3>
                    <p className="vr-prompt-text">{(example?.prompt ?? template.prompt) || "由模式基础说明生成，可在草稿中添加细节。"}</p>
                    <h3>建议参数</h3>
                    <dl>
                        {Object.entries(example?.parameters ?? template.parameters).map(([k, v]) => (
                            <div key={k}>
                                <dt>{displayParameter(k, v).label}</dt>
                                <dd>{displayParameter(k, v).value}</dd>
                            </div>
                        ))}
                    </dl>
                    <Button className="vr-primary-action" block type="primary" size="large" loading={busy} onClick={() => onApply(exampleId || undefined)}>
                        {adminPreview ? "编辑此模板" : example ? "使用此示例" : "使用模板"}
                    </Button>
                </div>
            </div>
        </AppModal>
    );
}
