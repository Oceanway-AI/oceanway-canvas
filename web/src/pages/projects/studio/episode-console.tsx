import { useState } from "react";
import { Button, Dropdown } from "antd";
import { Brush, ChevronLeft, ChevronRight, History, MoreHorizontal, PanelLeftClose, PanelLeftOpen, RotateCcw, WandSparkles, ScrollText, Settings2 } from "lucide-react";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { SegmentPrompt, SegmentReceipt, SegmentToolbar, ShotCard, type SegmentDialogProps } from "./segment-dialog";
import { ReferenceBoard } from "./segment-references";
import { SegmentStatus, SegmentVideo, secondsLabel } from "./segment-parts";
import { DramaTakeList } from "./take-list";
import { MediaThumb } from "../drama-shared";

/** Native segment editor arranged like the Drama workbench; commands stay on native callbacks. */
export function EpisodeConsole(props: SegmentDialogProps & { onMatch: () => void }) {
    const [collapsed, setCollapsed] = useState(false);
    const [history, setHistory] = useState(false);
    const [tool, setTool] = useState<"shots" | "receipt">("shots");
    const [toolOpen, setToolOpen] = useState(false);
    const activeTool = props.shotId ? "shots" : tool;
    const { detail, castById, busy, onNavigate } = props;
    if (!detail?.segments.length) return null;
    const segments = detail.segments;
    const segment = segments.find((item) => item.index === props.segmentIndex) || segments[0];
    const position = segments.indexOf(segment);
    const shots = detail.shots.filter((item) => item.segmentIndex === segment.index);
    return (
        <div className={`drama-console ${collapsed ? "is-assets-collapsed" : ""}`}>
            <aside className="drama-console-assets thin-scrollbar" aria-label="片段资产">
                <header>
                    <strong>{collapsed ? "" : "本段资产"}</strong>
                    <button aria-label={collapsed ? "展开资产栏" : "收起资产栏"} aria-expanded={!collapsed} onClick={() => setCollapsed(!collapsed)}>
                        {collapsed ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}
                    </button>
                </header>
                {!collapsed ? (
                    <>
                        <Button type="text" block icon={<WandSparkles className="size-3.5" />} disabled={busy || props.writing || !segment.videoPrompt} onClick={props.onMatch}>
                            匹配资产引用
                        </Button>
                        <ReferenceBoard compact key={segment.id} segment={segment} shots={shots} castById={castById} busy={busy} onSave={(patch) => props.onSaveReferences(segment, patch)} onOpenCast={props.onOpenCast} />
                    </>
                ) : null}
            </aside>
            <main className="drama-console-editor thin-scrollbar">
                <header className="drama-console-heading">
                    <div>
                        <h3>片段 {segment.index + 1}</h3>
                        <span className="drama-console-segment-title">{segment.title}</span>
                    </div>
                    <div className="drama-console-tools">
                        <Button
                            type="text"
                            size="small"
                            icon={<ScrollText className="size-3.5" />}
                            onClick={() => {
                                setTool("shots");
                                setToolOpen(true);
                            }}
                        >
                            镜头脚本
                        </Button>
                        <Button
                            type="text"
                            size="small"
                            icon={<Settings2 className="size-3.5" />}
                            aria-label="生成详情"
                            onClick={() => {
                                setTool("receipt");
                                setToolOpen(true);
                            }}
                        />
                    </div>
                </header>
                <div className="drama-console-editor-content thin-scrollbar">
                    <SegmentPrompt compact key={segment.id} segment={segment} castById={castById} writing={props.writing} onSave={(prompt) => props.onSavePrompt(segment, prompt)} onWrite={() => props.onWritePrompt(segment)} />
                    {segment.request.warning ? (
                        <p className="drama-sg-note is-error" role="alert">
                            {segment.request.warning}
                        </p>
                    ) : null}
                </div>
                <AppDrawer
                    open={toolOpen || Boolean(props.shotId)}
                    onClose={() => {
                        setToolOpen(false);
                        if (props.shotId) onNavigate(segment.index);
                    }}
                    title={activeTool === "receipt" ? "生成详情" : "镜头脚本"}
                    size={600}
                    destroyOnHidden={false}
                >
                    <div className="drama-root drama-console-details">
                        <div hidden={activeTool === "receipt"}>
                            <ol className="drama-sdx-shots">
                                {shots.map((shot, index) => (
                                    <ShotCard
                                        key={shot.id}
                                        shot={shot}
                                        number={index + 1}
                                        startMs={shots.slice(0, index).reduce((sum, item) => sum + item.durationMs, 0)}
                                        castById={castById}
                                        editing={shot.id === props.shotId}
                                        busy={busy}
                                        deletable={shots.length > 1}
                                        onEdit={() => onNavigate(segment.index, shot.id === props.shotId ? undefined : shot.id)}
                                        onPatch={(patch) => props.onPatchShot(shot, patch)}
                                        onInsert={props.onInsertShot ? (where) => props.onInsertShot?.(shot, where) : undefined}
                                        onDelete={props.onDeleteShot ? () => props.onDeleteShot?.(shot) : undefined}
                                    />
                                ))}
                            </ol>
                        </div>
                        <div hidden={activeTool !== "receipt"}>
                            <SegmentReceipt segment={segment} />
                        </div>
                    </div>
                </AppDrawer>
                <SegmentToolbar
                    compact
                    key={`toolbar:${segment.id}`}
                    segment={segment}
                    aspectRatio={props.aspectRatio}
                    busy={busy}
                    writing={props.writing}
                    generating={props.generating}
                    defaultVideoModel={props.defaultVideoModel}
                    videoResolution={props.videoResolution}
                    onGenerate={(model) => props.onGenerate(segment, model)}
                    onWritePrompt={() => props.onWritePrompt(segment)}
                />
            </main>
            <aside className="drama-console-preview thin-scrollbar" aria-label="视频预览">
                <header>
                    <div>
                        <strong>画面预览</strong>
                    </div>
                    <Dropdown trigger={["click"]} menu={{ items: [{ key: "canvas", icon: <Brush className="size-4" />, label: "在画布中精修", disabled: props.canvasOpening, onClick: () => props.onOpenCanvas(segment) }] }}>
                        <button aria-label="预览更多工具">
                            <MoreHorizontal className="size-4" />
                        </button>
                    </Dropdown>
                </header>
                <div className="drama-console-video-stage">
                    <SegmentVideo segment={segment} aspectRatio={props.aspectRatio} showPoster />
                </div>
                <div className="drama-console-preview-meta">
                    <span>{props.aspectRatio}</span>
                    <span>{secondsLabel(segment.durationMs)}</span>
                    <SegmentStatus segment={segment} />
                </div>
                {segment.videoError ? (
                    <div className="drama-sd-error" role="alert">
                        <strong>{segment.videoReprocessable ? "视频整理失败" : "视频生成失败"}</strong>
                        <span>{segment.videoError}</span>
                        {segment.videoReprocessable ? (
                            <Button loading={props.reprocessing} disabled={busy} icon={<RotateCcw className="size-4" />} onClick={() => props.onReprocess(segment)}>
                                重新处理已有视频
                            </Button>
                        ) : null}
                    </div>
                ) : null}
                {segment.videoWait ? (
                    <p className="drama-sg-note" role="status">
                        {segment.videoWait}
                    </p>
                ) : null}
                <button className="drama-console-history" aria-expanded={history} onClick={() => setHistory(!history)}>
                    <History className="size-4" />
                    版本记录
                    <ChevronRight className="size-3.5" />
                </button>
                {history ? <DramaTakeList key={segment.id} projectId={detail.episode.projectId} ownerId={segment.id} kind="video" /> : null}
            </aside>
            <section className="drama-console-timeline" aria-label="本集片段">
                <header>
                    <strong>
                        本集片段 <span>{segments.length}</span>
                    </strong>
                    <div>
                        <Button aria-label="上一片段" icon={<ChevronLeft className="size-3.5" />} disabled={!position} onClick={() => onNavigate(segments[position - 1].index)} />
                        <Button aria-label="下一片段" icon={<ChevronRight className="size-3.5" />} disabled={position === segments.length - 1} onClick={() => onNavigate(segments[position + 1].index)} />
                    </div>
                </header>
                <div className="drama-console-track thin-scrollbar">
                    {segments.map((item) => (
                        <button key={item.id} className="drama-console-clip" aria-pressed={item.index === segment.index} onClick={() => onNavigate(item.index)}>
                            <div className="drama-console-clip-image">
                                {item.videoResourceId ? <MediaThumb resourceId={item.videoResourceId} alt={item.title} /> : null}
                                <span>{String(item.index + 1).padStart(2, "0")}</span>
                                <small>{secondsLabel(item.durationMs)}</small>
                            </div>
                            <strong>{item.title}</strong>
                            <SegmentStatus segment={item} />
                            <i>{item.shotIds.length} 镜头</i>
                        </button>
                    ))}
                </div>
            </section>
        </div>
    );
}
