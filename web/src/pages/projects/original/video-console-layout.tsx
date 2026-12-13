import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type PointerEvent } from "react";

type Split = "assets" | "preview" | "timeline";
const defaults = { assets: 300, preview: 277, timeline: 229 };
/** Layout state is independent of the selected shot and its unsaved business draft. */
export function VideoConsoleLayout({
    children,
    previewRatio,
    assetsCollapsed = false,
    previewExpanded = false,
    active = true,
    pane,
    promptExpanded = false,
}: {
    children: ReactNode;
    previewRatio: number;
    assetsCollapsed?: boolean;
    previewExpanded?: boolean;
    active?: boolean;
    pane?: string;
    promptExpanded?: boolean;
}) {
    const root = useRef<HTMLDivElement>(null);
    const [size, setSize] = useState({ width: 1280, height: 680 });
    const [panels, setPanels] = useState(defaults);
    const drag = useRef<{ pointerId: number; split: Split; start: number; value: number } | null>(null);
    useLayoutEffect(() => {
        const node = root.current;
        if (!node) return;
        const update = () => setSize({ width: node.clientWidth, height: node.clientHeight });
        update();
        const observer = new ResizeObserver(update);
        observer.observe(node);
        return () => observer.disconnect();
    }, []);
    const limits = (split: Split) =>
        split === "timeline" ? { min: 190, max: Math.max(190, size.height - 280) } : { min: split === "assets" ? 220 : 240, max: Math.max(split === "assets" ? 220 : 240, size.width - 400 - (split === "assets" ? panels.preview : panels.assets) - 32) };
    const clamp = (split: Split, value: number) => {
        const { min, max } = limits(split);
        return Math.min(max, Math.max(min, value));
    };
    const actual = { assets: clamp("assets", panels.assets), preview: clamp("preview", panels.preview), timeline: clamp("timeline", panels.timeline) };
    const change = (split: Split, value: number) => setPanels((previous) => ({ ...previous, [split]: clamp(split, value) }));
    const end = (event: PointerEvent<HTMLDivElement>) => {
        if (drag.current?.pointerId !== event.pointerId) return;
        drag.current = null;
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    const style = { "--video-preview-ratio": previewRatio, "--video-assets-width": `${assetsCollapsed ? 48 : actual.assets}px`, "--video-preview-width": `${actual.preview}px`, "--video-timeline-height": `${actual.timeline}px` } as CSSProperties;
    return (
        <div
            ref={root}
            className={active ? "video-console-grid drama-sdx-body" : "drama-sdx-body"}
            data-source-layout={active || undefined}
            data-pane={pane}
            data-prompt-expanded={promptExpanded}
            data-assets-collapsed={assetsCollapsed}
            data-preview-expanded={previewExpanded}
            style={active ? style : undefined}
        >
            {children}
            {(active ? (["assets", "preview", "timeline"] as const) : [])
                .filter((split) => !(assetsCollapsed && split === "assets") && !previewExpanded)
                .map((split) => {
                    const horizontal = split === "timeline",
                        label = split === "assets" ? "调整素材栏宽度" : split === "preview" ? "调整视频预览宽度" : "调整时间线高度",
                        { min, max } = limits(split);
                    return (
                        <div
                            key={split}
                            className={`video-console-split video-console-split-${split}`}
                            role="separator"
                            tabIndex={0}
                            aria-label={label}
                            aria-orientation={horizontal ? "horizontal" : "vertical"}
                            aria-valuenow={Math.round(actual[split])}
                            aria-valuemin={min}
                            aria-valuemax={Math.round(max)}
                            onPointerDown={(event) => {
                                if (event.button !== 0) return;
                                event.preventDefault();
                                event.currentTarget.focus();
                                event.currentTarget.setPointerCapture(event.pointerId);
                                drag.current = { pointerId: event.pointerId, split, start: horizontal ? event.clientY : event.clientX, value: actual[split] };
                            }}
                            onPointerMove={(event) => {
                                const origin = drag.current;
                                if (origin?.pointerId !== event.pointerId || origin.split !== split) return;
                                const delta = (horizontal ? event.clientY : event.clientX) - origin.start;
                                change(split, origin.value + (split === "assets" ? delta : -delta));
                            }}
                            onPointerUp={end}
                            onPointerCancel={end}
                            onLostPointerCapture={() => {
                                drag.current = null;
                            }}
                            onKeyDown={(event) => {
                                const before = horizontal ? "ArrowUp" : "ArrowLeft",
                                    after = horizontal ? "ArrowDown" : "ArrowRight";
                                if (![before, after, "Home", "End"].includes(event.key)) return;
                                event.preventDefault();
                                const delta = (event.key === before ? -16 : 16) * (split === "assets" ? 1 : -1);
                                change(split, event.key === "Home" ? min : event.key === "End" ? max : actual[split] + delta);
                            }}
                        >
                            <span />
                        </div>
                    );
                })}
        </div>
    );
}
