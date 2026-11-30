import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { BookOpen, GripHorizontal, Minus, Plus, RotateCcw, X } from "lucide-react";

type Point = { x: number; y: number };

/** Adapt the source workbench's movable, nonmodal script reference window. */
export function ScriptWindow({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
    const id = useId();
    const panel = useRef<HTMLElement>(null);
    const handle = useRef<HTMLButtonElement>(null);
    const drag = useRef<{ id: number; start: Point; origin: Point } | null>(null);
    const last = useRef<Point | undefined>(undefined);
    const [point, setPoint] = useState<Point>();
    const [collapsed, setCollapsed] = useState(false);
    function place(next?: Point) {
        if (!panel.current) return;
        const { width, height } = panel.current.getBoundingClientRect();
        const maxX = Math.max(8, document.documentElement.clientWidth - width - 8);
        const maxY = Math.max(8, window.innerHeight - height - 8);
        const value = { x: Math.min(maxX, Math.max(8, next?.x ?? maxX - 16)), y: Math.min(maxY, Math.max(8, next?.y ?? 120)) };
        last.current = value;
        setPoint((previous) => (previous?.x === value.x && previous.y === value.y ? previous : value));
    }
    useLayoutEffect(() => {
        const element = panel.current;
        if (!element) return;
        const opener = document.activeElement as HTMLElement | null;
        const fit = () => place(last.current);
        const observer = new ResizeObserver(fit);
        observer.observe(element);
        fit();
        handle.current?.focus({ preventScroll: true });
        window.addEventListener("resize", fit);
        return () => {
            observer.disconnect();
            window.removeEventListener("resize", fit);
            if (element.contains(document.activeElement) && opener?.isConnected) opener.focus({ preventScroll: true });
        };
    }, []);
    function pointerDown(event: PointerEvent<HTMLButtonElement>) {
        if (event.button !== 0 || !panel.current) return;
        event.preventDefault();
        event.currentTarget.focus();
        event.currentTarget.setPointerCapture(event.pointerId);
        const box = panel.current.getBoundingClientRect();
        drag.current = { id: event.pointerId, start: { x: event.clientX, y: event.clientY }, origin: { x: box.left, y: box.top } };
    }
    function pointerMove(event: PointerEvent<HTMLButtonElement>) {
        const start = drag.current;
        if (start?.id !== event.pointerId) return;
        place({ x: start.origin.x + event.clientX - start.start.x, y: start.origin.y + event.clientY - start.start.y });
    }
    function pointerEnd(event: PointerEvent<HTMLButtonElement>) {
        drag.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    }
    function keyboard(event: KeyboardEvent<HTMLButtonElement>) {
        if (event.key === "Home") {
            event.preventDefault();
            place();
            return;
        }
        const step = event.shiftKey ? 4 : 16;
        const vector: Record<string, Point> = { ArrowLeft: { x: -step, y: 0 }, ArrowRight: { x: step, y: 0 }, ArrowUp: { x: 0, y: -step }, ArrowDown: { x: 0, y: step } };
        const direction = vector[event.key];
        if (!direction || !last.current) return;
        event.preventDefault();
        place({ x: last.current.x + direction.x, y: last.current.y + direction.y });
    }
    return (
        <section
            ref={panel}
            className="drama-script-window"
            role="dialog"
            aria-modal="false"
            aria-labelledby={id}
            data-collapsed={collapsed}
            style={point ? { left: point.x, top: point.y } : undefined}
            onKeyDown={(event) => {
                if (event.key === "Escape") {
                    event.stopPropagation();
                    onClose();
                }
            }}
        >
            <header>
                <button
                    ref={handle}
                    className="drama-script-window-drag"
                    aria-label="移动剧本窗口"
                    title="拖动移动，方向键微调，Home 恢复位置"
                    onPointerDown={pointerDown}
                    onPointerMove={pointerMove}
                    onPointerUp={pointerEnd}
                    onPointerCancel={pointerEnd}
                    onLostPointerCapture={() => {
                        drag.current = null;
                    }}
                    onKeyDown={keyboard}
                >
                    <BookOpen className="size-3.5" />
                    <span id={id}>{title}</span>
                    <GripHorizontal className="size-3.5" />
                </button>
                <button aria-label="恢复剧本窗口位置" onClick={() => place()}>
                    <RotateCcw className="size-3.5" />
                </button>
                <button aria-label={collapsed ? "展开剧本" : "收起剧本"} aria-expanded={!collapsed} onClick={() => setCollapsed(!collapsed)}>
                    {collapsed ? <Plus className="size-3.5" /> : <Minus className="size-3.5" />}
                </button>
                <button aria-label="关闭剧本窗口" onClick={onClose}>
                    <X className="size-3.5" />
                </button>
            </header>
            <div className="drama-script-window-content thin-scrollbar" hidden={collapsed}>
                {children}
            </div>
        </section>
    );
}
