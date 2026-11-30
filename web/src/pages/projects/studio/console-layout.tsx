import { useLayoutEffect, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode } from "react";

type Split = "assets" | "preview" | "timeline";

/** Panel sizing is presentation state and does not replace the active segment editor. */
export function ConsoleLayout({ collapsed, children }: { collapsed: boolean; children: ReactNode }) {
    const root = useRef<HTMLDivElement>(null);
    const drag = useRef<{ id: number; split: Split; start: number; value: number } | null>(null);
    const [size, setSize] = useState({ width: 1280, height: 800 });
    const [panels, setPanels] = useState<Partial<Record<Split, number>>>({});
    useLayoutEffect(() => {
        const node = root.current;
        if (!node) return;
        const update = () => setSize({ width: node.clientWidth, height: node.clientHeight });
        update();
        const observer = new ResizeObserver(update);
        observer.observe(node);
        return () => observer.disconnect();
    }, []);
    const defaults = { assets: size.width <= 1200 ? 230 : 300, preview: size.width <= 1200 ? 240 : 277, timeline: 229 };
    const limits = (split: Split) =>
        split === "timeline"
            ? { min: 190, max: Math.max(190, size.height - 300) }
            : { min: split === "assets" ? 200 : 220, max: Math.max(220, size.width - 360 - 32 - (split === "assets" ? (panels.preview ?? defaults.preview) : collapsed ? 48 : (panels.assets ?? defaults.assets))) };
    const clamp = (split: Split, value: number) => Math.min(limits(split).max, Math.max(limits(split).min, value));
    const actual = { assets: collapsed ? 48 : clamp("assets", panels.assets ?? defaults.assets), preview: clamp("preview", panels.preview ?? defaults.preview), timeline: clamp("timeline", panels.timeline ?? defaults.timeline) };
    const change = (split: Split, value: number) => setPanels((previous) => ({ ...previous, [split]: clamp(split, value) }));
    const end = (event: PointerEvent<HTMLDivElement>) => {
        if (drag.current?.id !== event.pointerId) return;
        drag.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    return (
        <div ref={root} className={`drama-console ${collapsed ? "is-assets-collapsed" : ""}`} style={{ "--console-assets": `${actual.assets}px`, "--console-preview": `${actual.preview}px`, "--console-timeline": `${actual.timeline}px` } as CSSProperties}>
            {children}
            {(["assets", "preview", "timeline"] as const)
                .filter((split) => split !== "assets" || !collapsed)
                .map((split) => {
                    const horizontal = split === "timeline";
                    return (
                        <div
                            key={split}
                            className={`drama-console-split is-${split}`}
                            role="separator"
                            tabIndex={0}
                            aria-label={split === "assets" ? "调整资产栏宽度" : split === "preview" ? "调整视频预览宽度" : "调整片段区高度"}
                            aria-orientation={horizontal ? "horizontal" : "vertical"}
                            aria-valuemin={limits(split).min}
                            aria-valuemax={Math.round(limits(split).max)}
                            aria-valuenow={Math.round(actual[split])}
                            onPointerDown={(event) => {
                                if (event.button !== 0) return;
                                event.preventDefault();
                                event.currentTarget.focus();
                                event.currentTarget.setPointerCapture(event.pointerId);
                                drag.current = { id: event.pointerId, split, start: horizontal ? event.clientY : event.clientX, value: actual[split] };
                            }}
                            onPointerMove={(event) => {
                                const origin = drag.current;
                                if (origin?.id !== event.pointerId || origin.split !== split) return;
                                change(split, origin.value + ((horizontal ? event.clientY : event.clientX) - origin.start) * (split === "assets" ? 1 : -1));
                            }}
                            onPointerUp={end}
                            onPointerCancel={end}
                            onLostPointerCapture={() => {
                                drag.current = null;
                            }}
                            onDoubleClick={() => change(split, defaults[split])}
                            onKeyDown={(event) => {
                                const before = horizontal ? "ArrowUp" : "ArrowLeft",
                                    after = horizontal ? "ArrowDown" : "ArrowRight";
                                if (![before, after, "Home", "End"].includes(event.key)) return;
                                event.preventDefault();
                                change(split, event.key === "Home" ? defaults[split] : event.key === "End" ? limits(split).max : actual[split] + (event.key === before ? -16 : 16) * (split === "assets" ? 1 : -1));
                            }}
                        >
                            <span />
                        </div>
                    );
                })}
        </div>
    );
}
