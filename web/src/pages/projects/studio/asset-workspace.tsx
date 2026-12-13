import { AlertCircle, Box, Check, Image as ImageIcon, Lock, MapPinned, Shirt, UserRound } from "lucide-react";
import type { DramaCast, DramaCastKind, DramaSettings } from "@/services/api/drama";
import { dramaChoiceKey } from "@/lib/drama/model-choice";
import type { DramaCastGroup } from "@/lib/drama/cast-groups";
import { CAST_KIND_LABEL, MediaThumb, mediaBusy } from "../drama-shared";
import { CastVoicePreview } from "./cast-voice";
import "./asset-workspace.css";

const icons = { character: UserRound, scene: MapPinned, prop: Box };
function AssetStatus({ cast }: { cast: DramaCast }) {
    const Icon = cast.imageStatus === "failed" ? AlertCircle : cast.locked ? Lock : cast.imageResourceId ? Check : ImageIcon;
    return (
        <span className={`drama-asset-state is-${cast.imageStatus || "draft"}`}>
            <Icon aria-hidden className="size-3" />
            {mediaBusy(cast.imageStatus) ? "生成中" : cast.imageStatus === "failed" ? "生成失败" : cast.locked ? "已锁定" : cast.imageResourceId ? "已生成" : "待生成"}
        </span>
    );
}

function AssetImage({ cast, resourceId = cast.imageResourceId, alt }: { cast: DramaCast; resourceId?: string; alt?: string }) {
    const Icon = icons[cast.kind];
    return resourceId ? (
        <MediaThumb
            resourceId={resourceId}
            alt={alt || cast.lookName || cast.name}
            loading={
                <span className="drama-asset-image-empty" role="status">
                    正在读取图片
                </span>
            }
            failed={
                <span className="drama-asset-image-empty">
                    <AlertCircle className="size-5" />
                    图片读取失败
                </span>
            }
        />
    ) : (
        <span className="drama-asset-image-empty">
            <Icon className="size-8" aria-hidden />
            <span>{mediaBusy(cast.imageStatus) ? "生成中" : cast.imageStatus === "failed" ? "生成失败" : "待生成"}</span>
        </span>
    );
}

export function AssetWorkspaceGrid({ groups, showLooks, onSelect }: { groups: DramaCastGroup[]; showLooks: boolean; onSelect: (id: string) => void }) {
    return (
        <div className="asset-library-grid" aria-label="作品资产">
            {groups.map(({ primary: item, members }) => {
                const looks = members.filter((look) => look.id !== item.id);
                return (
                    <article className="production-asset-card" key={item.id} data-asset-group={item.id}>
                        <button type="button" className="asset-open" aria-label={`编辑${item.name}`} onClick={() => onSelect(item.id)}>
                            <span className="asset-thumb">
                                <AssetImage cast={item} />
                                {item.imageResourceId || item.locked ? <AssetStatus cast={item} /> : null}
                            </span>
                            <span className="asset-copy">
                                <h3>{item.name}</h3>
                                <span className="asset-variant-count">
                                    {item.category || item.role || CAST_KIND_LABEL[item.kind]} · {members.filter((look) => look.imageResourceId).length}/{members.length} 个形象已完成
                                </span>
                                <p className="asset-description">{item.appearance || item.description || "尚未填写描述"}</p>
                            </span>
                        </button>
                        {item.kind === "character" ? (
                            <div className="drama-asset-card-meta">
                                <span>
                                    <Shirt className="size-3.5" aria-hidden />
                                    {looks.length + 1} 个造型
                                </span>
                                <CastVoicePreview resourceId={item.voiceSampleResourceId} name={item.name} />
                            </div>
                        ) : null}
                        {showLooks && looks.length > 0 ? (
                            <div className="drama-asset-card-looks" role="group" aria-label={`${item.name}的造型`}>
                                {looks.map((look) => (
                                    <button key={look.id} type="button" aria-label={`切换到${look.lookName || look.name}`} onClick={() => onSelect(look.id)}>
                                        <span>
                                            <AssetImage cast={look} />
                                        </span>
                                        <small>{look.lookName || look.name}</small>
                                    </button>
                                ))}
                            </div>
                        ) : null}
                    </article>
                );
            })}
        </div>
    );
}

export { AssetWorkspaceDetail, type AssetWorkspaceActions } from "./asset-detail-workspace";

export function AssetModelSummary({ kind, settings }: { kind: DramaCastKind; settings?: DramaSettings }) {
    const override = settings?.models[kind === "character" ? "characterImage" : kind === "scene" ? "sceneImage" : "propImage"];
    const choice = dramaChoiceKey(override) ? override : settings?.models.image;
    const resolution = settings?.assets?.[kind === "character" ? "resolution" : kind === "scene" ? "sceneResolution" : "propResolution"];
    return (
        <section className="drama-asset-model" aria-label="当前图片模型">
            <div>
                <span>图片模型</span>
                <strong>{choice?.label || choice?.modelKey || choice?.logicalModelId || "尚未读取作品模型"}</strong>
            </div>
            <dl>
                <div>
                    <dt>画幅</dt>
                    <dd>{kind === "character" ? settings?.assets?.characterRatio || "—" : "16:9"}</dd>
                </div>
                {resolution ? (
                    <div>
                        <dt>画质</dt>
                        <dd>{resolution.toUpperCase()}</dd>
                    </div>
                ) : null}
            </dl>
        </section>
    );
}
