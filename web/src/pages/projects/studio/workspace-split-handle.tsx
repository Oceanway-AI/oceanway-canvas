import { useRef, type PointerEvent } from "react";
import styles from "./workspace-split-handle.module.css";
export function clampWorkspaceSplit(value: number, min = 24, max = 76) {
    return Math.min(max, Math.max(min, Number.isFinite(value) ? value : 50));
}
/** Resize is presentational only; it never changes a business draft or selection. */
export function WorkspaceSplitHandle({ orientation, value, onChange, label, min = 24, max = 76 }: { orientation: "vertical" | "horizontal"; value: number; onChange: (value: number) => void; label: string; min?: number; max?: number }) {
    const drag = useRef<{ id: number; start: number; value: number; length: number } | null>(null);
    const vertical = orientation === "vertical";
    const end = (event: PointerEvent<HTMLDivElement>) => {
        if (drag.current?.id !== event.pointerId) return;
        drag.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    return (
        <div
            className={`${styles.handle} ${vertical ? styles.vertical : styles.horizontal}`}
            role="separator"
            tabIndex={0}
            aria-label={label}
            aria-orientation={orientation}
            aria-valuenow={Math.round(value)}
            aria-valuemin={min}
            aria-valuemax={max}
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                const box = event.currentTarget.parentElement?.getBoundingClientRect();
                if (!box) return;
                event.preventDefault();
                event.currentTarget.focus();
                event.currentTarget.setPointerCapture(event.pointerId);
                drag.current = { id: event.pointerId, start: vertical ? event.clientX : event.clientY, value, length: vertical ? box.width : box.height };
            }}
            onPointerMove={(event) => {
                const origin = drag.current;
                if (!origin || origin.id !== event.pointerId || !origin.length) return;
                onChange(clampWorkspaceSplit(origin.value + (((vertical ? event.clientX : event.clientY) - origin.start) / origin.length) * 100, min, max));
            }}
            onPointerUp={end}
            onPointerCancel={end}
            onLostPointerCapture={() => {
                drag.current = null;
            }}
            onKeyDown={(event) => {
                const backwards = vertical ? "ArrowLeft" : "ArrowUp",
                    forwards = vertical ? "ArrowRight" : "ArrowDown";
                if (![backwards, forwards, "Home", "End"].includes(event.key)) return;
                event.preventDefault();
                onChange(event.key === "Home" ? min : event.key === "End" ? max : clampWorkspaceSplit(value + (event.key === backwards ? -2 : 2), min, max));
            }}
        >
            <span />
        </div>
    );
}
