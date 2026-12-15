import { useCallback, useEffect, useRef, useState, type PointerEvent } from "react";
import { createPortal } from "react-dom";
import { Button } from "antd";
import { FolderOpen, ImagePlus, Plus, X } from "lucide-react";
import { AppModal } from "@/components/ui/product/app-modal";
import { resourceFileUrl } from "@/services/api/resources";
import type { RecreationInput } from "@/services/api/viral-recreations";

type ReferenceImage = RecreationInput["referenceImages"][number];
type Drag = { pointerId: number; id: string; startX: number; startY: number; x: number; y: number; left: number; top: number; size: number; active: boolean; order: string[]; slots: { left: number; top: number }[] };

export function ReferenceImages({
    images,
    onAdd,
    onLibrary,
    onReplace,
    onRemove,
    onReset,
    onReorder,
    onUpload,
}: {
    images: ReferenceImage[];
    onAdd: () => void;
    onLibrary: () => void;
    onReplace: (id: string) => void;
    onRemove: (id: string) => void;
    onReset: () => void;
    onReorder: (from: number, to: number) => void;
    onUpload: (files: FileList) => void;
}) {
    const grid = useRef<HTMLDivElement>(null);
    const drag = useRef<Drag | null>(null);
    const suppressClick = useRef(false);
    const [dragView, setDragView] = useState<Drag | null>(null);
    const [previewId, setPreviewId] = useState<string>();
    const [dropping, setDropping] = useState(false);
    const [announcement, setAnnouncement] = useState("");
    const byId = new Map(images.map((image) => [image.refId, image]));
    const preview = images.find((image) => image.refId === previewId);
    const dragged = dragView && byId.get(dragView.id);

    const cancelDrag = useCallback(() => {
        if (drag.current?.active) suppressClick.current = true;
        drag.current = null;
        setDragView(null);
    }, []);
    useEffect(() => {
        const cancelOnEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape" && drag.current) {
                event.preventDefault();
                cancelDrag();
            }
        };
        window.addEventListener("keydown", cancelOnEscape, true);
        return () => window.removeEventListener("keydown", cancelOnEscape, true);
    }, [cancelDrag]);
    const startDrag = (event: PointerEvent<HTMLButtonElement>, id: string) => {
        if (event.button !== 0 || !event.isPrimary) return;
        event.preventDefault();
        event.currentTarget.focus({ preventScroll: true });
        const rect = event.currentTarget.getBoundingClientRect();
        suppressClick.current = false;
        const slots = [...(grid.current?.querySelectorAll<HTMLElement>("[data-vr-ref-id]") ?? [])].map((tile) => ({ left: tile.offsetLeft, top: tile.offsetTop }));
        drag.current = { pointerId: event.pointerId, id, startX: event.clientX, startY: event.clientY, x: event.clientX, y: event.clientY, left: rect.left, top: rect.top, size: rect.width, active: false, order: images.map((image) => image.refId), slots };
        // Capture on the stable grid: React moves the keyed tile while sorting,
        // and a capture on that moving tile is lost when its DOM order changes.
        grid.current?.setPointerCapture(event.pointerId);
    };
    const moveDrag = (event: PointerEvent<HTMLDivElement>) => {
        const current = drag.current;
        if (!current || current.pointerId !== event.pointerId) return;
        if (!current.active && Math.hypot(event.clientX - current.startX, event.clientY - current.startY) < 6) return;
        current.active = true;
        current.x = event.clientX;
        current.y = event.clientY;
        suppressClick.current = true;
        const first = grid.current?.firstElementChild?.getBoundingClientRect();
        const frame = grid.current?.getBoundingClientRect();
        if (grid.current && first && frame && event.clientX >= frame.left && event.clientX <= frame.right && event.clientY >= frame.top && event.clientY <= frame.bottom) {
            // Use stable grid cells, not the animated neighbour under the
            // pointer: hit-testing animated tiles can swap them back and forth.
            const gap = parseFloat(getComputedStyle(grid.current).columnGap) || 0;
            const column = Math.max(0, Math.min(3, Math.floor((event.clientX - first.left + gap / 2) / (first.width + gap))));
            const row = Math.max(0, Math.floor((event.clientY - first.top + gap / 2) / (first.height + gap)));
            const from = current.order.indexOf(current.id);
            const to = Math.max(0, Math.min(current.order.length - 1, row * 4 + column - 1));
            if (to >= 0 && from !== to) {
                current.order = [...current.order];
                current.order.splice(to, 0, current.order.splice(from, 1)[0]);
            }
        }
        const scroll = grid.current?.closest<HTMLElement>(".vr-composer-scroll");
        if (scroll) {
            const bounds = scroll.getBoundingClientRect();
            if (event.clientY < bounds.top + 32) scroll.scrollTop -= 12;
            else if (event.clientY > bounds.bottom - 32) scroll.scrollTop += 12;
        }
        setDragView({ ...current });
    };
    const finishDrag = (event: PointerEvent<HTMLDivElement>) => {
        const current = drag.current;
        if (!current || current.pointerId !== event.pointerId) return;
        if (current.active) {
            const from = images.findIndex((image) => image.refId === current.id);
            const to = current.order.indexOf(current.id);
            if (from !== to) onReorder(from, to);
            setAnnouncement(`图片已移至第 ${to + 1} 位`);
        } else {
            setPreviewId(current.id);
        }
        suppressClick.current = true;
        cancelDrag();
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    return (
        <section
            className={`vr-section vr-image-section${dropping ? " is-dropping" : ""}`}
            onDragOver={(event) => {
                if (event.dataTransfer.types.includes("Files")) {
                    event.preventDefault();
                    setDropping(true);
                }
            }}
            onDragLeave={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDropping(false);
            }}
            onDrop={(event) => {
                event.preventDefault();
                setDropping(false);
                if (event.dataTransfer.files.length) onUpload(event.dataTransfer.files);
            }}
            onKeyDown={(event) => {
                if (event.key === "Escape" && drag.current) {
                    event.preventDefault();
                    cancelDrag();
                }
            }}
        >
            <div className="vr-section-title">
                <span>人物与对象</span>
                {images.length > 0 && <button onClick={onReset}>重置</button>}
            </div>
            {images.length ? (
                <div className="vr-reference-images" ref={grid} onPointerMove={moveDrag} onPointerUp={finishDrag} onPointerCancel={cancelDrag} onLostPointerCapture={cancelDrag}>
                    <button className="vr-add-image" onClick={onAdd} aria-label="上传人物或对象图片" title="添加图片">
                        <Plus size={22} />
                    </button>
                    {images.map((image, index) => {
                        const number = index + 1;
                        // Keep DOM order fixed until release. Only translate neighbours
                        // between stable slots, so moving tiles cannot steal the gesture.
                        const original = dragView?.slots[index];
                        const target = dragView?.slots[dragView.order.indexOf(image.refId)];
                        const transform = dragView?.active && original && target ? `translate(${target.left - original.left}px, ${target.top - original.top}px)` : undefined;
                        return (
                            <div key={image.refId} data-vr-ref-id={image.refId} style={{ transform, transition: dragView?.active ? undefined : "none" }} className={`vr-ref${dragView?.active && dragView.id === image.refId ? " is-dragging" : ""}`}>
                                <button
                                    className="vr-ref-preview"
                                    aria-label={`预览参考图 ${number}`}
                                    aria-describedby="vr-ref-sort-help"
                                    title="点击预览，拖动排序"
                                    onPointerDown={(event) => startDrag(event, image.refId)}
                                    onClick={() => {
                                        if (suppressClick.current) {
                                            suppressClick.current = false;
                                            return;
                                        }
                                        setPreviewId(image.refId);
                                    }}
                                    onKeyDown={(event) => {
                                        if (event.key === "Enter" || event.key === " ") suppressClick.current = false;
                                        if (event.altKey && ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) {
                                            event.preventDefault();
                                            const from = number - 1;
                                            const to = Math.max(0, Math.min(images.length - 1, from + (event.key === "ArrowLeft" ? -1 : event.key === "ArrowRight" ? 1 : event.key === "ArrowUp" ? -4 : 4)));
                                            onReorder(from, to);
                                            setAnnouncement(`图片已移至第 ${to + 1} 位`);
                                            requestAnimationFrame(() => grid.current?.querySelector<HTMLButtonElement>(`[data-vr-ref-id="${CSS.escape(image.refId)}"] .vr-ref-preview`)?.focus({ preventScroll: true }));
                                        }
                                    }}
                                >
                                    <img src={resourceFileUrl(image.resourceId)} alt={`参考图 ${number}`} draggable={false} />
                                </button>
                                <span className="vr-ref-number" aria-hidden>
                                    {number}
                                </span>
                                <button className="vr-ref-remove" aria-label={`移除参考图 ${number}`} onClick={() => onRemove(image.refId)}>
                                    <X size={13} />
                                </button>
                            </div>
                        );
                    })}
                </div>
            ) : (
                <button className="vr-upload-zone vr-images-empty" onClick={onAdd}>
                    <ImagePlus size={25} strokeWidth={1.5} />
                    <strong>添加人物或对象</strong>
                    <small>点击上传或拖入图片</small>
                </button>
            )}
            <div className="vr-image-tools">
                <Button type="text" size="small" icon={<FolderOpen size={13} />} onClick={onLibrary}>
                    素材库
                </Button>
            </div>
            <span id="vr-ref-sort-help" className="sr-only">
                拖动图片排序，或按 Alt 加方向键调整顺序。点击查看完整图片。
            </span>
            <span className="sr-only" role="status">
                {announcement}
            </span>
            {dragView?.active &&
                dragged &&
                createPortal(
                    <img
                        className="vr-ref-drag-ghost"
                        src={resourceFileUrl(dragged.resourceId)}
                        alt=""
                        draggable={false}
                        style={{ left: dragView.left + dragView.x - dragView.startX, top: dragView.top + dragView.y - dragView.startY, width: dragView.size, height: dragView.size }}
                    />,
                    document.body,
                )}
            <AppModal
                open={Boolean(preview)}
                centered
                title={preview ? `参考图 ${images.indexOf(preview) + 1}` : "参考图"}
                width={760}
                onCancel={() => setPreviewId(undefined)}
                footer={
                    <Button
                        onClick={() => {
                            if (previewId) onReplace(previewId);
                            setPreviewId(undefined);
                        }}
                    >
                        替换这张图片
                    </Button>
                }
            >
                {preview && <img className="vr-reference-full" src={resourceFileUrl(preview.resourceId)} alt="参考图完整画面" />}
            </AppModal>
        </section>
    );
}
