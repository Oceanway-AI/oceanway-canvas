import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { ChevronsLeftRight, ChevronsUpDown, GripHorizontal, Map as MapIcon, Maximize, Minus, Network, Plus, RotateCcw } from "lucide-react";
import { clampTreeZoom, fitAppearanceTree, layoutAppearanceTree, positionAppearanceTree, type TreePositions, type TreeRow } from "@/lib/drama/appearance-tree";
import styles from "./appearance-tree.module.css";

export type AppearanceTreeView = {
    zoom: number;
    selected: string;
    scrollLeft: number;
    scrollTop: number;
    horizontal: boolean;
    minimapVisible: boolean;
    positions: Partial<Record<"horizontal" | "vertical", TreePositions>>;
};

type Props = {
    rows: (TreeRow & { styleName: string })[];
    renderNode: (id: string) => ReactNode;
    initialView?: AppearanceTreeView;
    onViewChange: (view: AppearanceTreeView) => void;
    selectedAppearanceId: string;
    onSelectAppearance: (id: string) => void;
    busy?: boolean;
};

/** The Drama graph keeps layout changes in this workspace; cast relationships remain authoritative. */
export function AppearanceTree({ rows, renderNode, initialView, onViewChange, selectedAppearanceId, onSelectAppearance, busy = false }: Props) {
    const [horizontal, setHorizontal] = useState(initialView?.horizontal ?? true);
    const [minimapVisible, setMinimapVisible] = useState(initialView?.minimapVisible ?? false);
    const [zoom, setZoom] = useState(() => clampTreeZoom(initialView?.zoom ?? 1));
    const [positionsByOrientation, setPositionsByOrientation] = useState<AppearanceTreeView["positions"]>(initialView?.positions ?? {});
    const [dragPositions, setDragPositions] = useState<TreePositions | null>(null);
    const [panning, setPanning] = useState(false);
    const [view, setView] = useState({ x: 0, y: 0, width: 0, height: 0 });
    const viewport = useRef<HTMLDivElement>(null);
    const initial = useRef(initialView);
    const restored = useRef("");
    const viewChanged = useRef(onViewChange);
    viewChanged.current = onViewChange;
    const pan = useRef<{ pointerId: number; x: number; y: number; left: number; top: number } | null>(null);
    const drag = useRef<{ id: string; pointerId: number; x: number; y: number; origin: { x: number; y: number }; positions: TreePositions } | null>(null);
    const orientation = horizontal ? "horizontal" : "vertical";
    const positions = dragPositions || positionsByOrientation[orientation] || {};
    const baseTree = useMemo(() => {
        const layout = layoutAppearanceTree(rows);
        return {
            ...layout,
            nodes: layout.nodes.map((node) => ({
                ...node,
                width: 226,
                height: 60,
                x: horizontal ? 24 + node.depth * 322 : 24 + ((node.x - 24) * 258) / 292,
                y: horizontal ? 24 + ((node.x - 24) * 100) / 292 : 24 + node.depth * 124,
            })),
        };
    }, [rows, horizontal]);
    const tree = useMemo(() => {
        const layout = positionAppearanceTree(baseTree, positions);
        return {
            ...layout,
            width: Math.max(274, ...layout.nodes.map((node) => node.x + node.width + 24)),
            height: Math.max(108, ...layout.nodes.map((node) => node.y + node.height + 24)),
        };
    }, [baseTree, positions]);
    const byId = useMemo(() => new Map(tree.nodes.map((node) => [node.id, node])), [tree]);
    const nameById = useMemo(() => new Map(rows.map((row) => [row.id, row.styleName])), [rows]);
    const syncView = useCallback(() => {
        const el = viewport.current;
        if (!el) return;
        setView({
            x: Math.max(0, el.scrollLeft / zoom - Math.max(0, (el.clientWidth / zoom - tree.width) / 2)),
            y: Math.max(0, el.scrollTop / zoom - Math.max(0, (el.clientHeight / zoom - tree.height) / 2)),
            width: el.clientWidth / zoom,
            height: el.clientHeight / zoom,
        });
    }, [zoom, tree.width, tree.height]);
    const fit = useCallback(() => {
        const el = viewport.current;
        if (!el?.clientWidth || !el.clientHeight) return false;
        setZoom(Math.min(1, fitAppearanceTree(el.clientWidth, el.clientHeight, tree.width, tree.height)));
        el.scrollTo(0, 0);
        return true;
    }, [tree.width, tree.height]);
    const rowKey = rows.map((row) => `${row.id}:${row.pid || ""}`).join(",");
    useEffect(() => {
        const key = `${orientation}:${rowKey}`;
        if (restored.current === key) return;
        restored.current = key;
        const previous = initial.current;
        initial.current = undefined;
        let frame = 0;
        if (previous) {
            setZoom(previous.zoom);
            frame = window.requestAnimationFrame(() => viewport.current?.scrollTo(previous.scrollLeft, previous.scrollTop));
        } else {
            let tries = 0;
            const retry = () => {
                if (!fit() && ++tries < 5) frame = window.requestAnimationFrame(retry);
            };
            retry();
        }
        return () => window.cancelAnimationFrame(frame);
    }, [orientation, rowKey, fit]);
    useEffect(() => {
        const el = viewport.current;
        if (!el) return;
        syncView();
        const observer = new ResizeObserver(syncView);
        observer.observe(el);
        return () => observer.disconnect();
    }, [syncView]);
    useEffect(() => {
        const el = viewport.current;
        if (el) viewChanged.current({ zoom, selected: selectedAppearanceId, scrollLeft: el.scrollLeft, scrollTop: el.scrollTop, horizontal, minimapVisible, positions: positionsByOrientation });
    }, [zoom, selectedAppearanceId, view, horizontal, minimapVisible, positionsByOrientation]);

    const setPositions = (next: TreePositions) => setPositionsByOrientation((current) => ({ ...current, [orientation]: next }));
    const center = (id: string) => {
        const node = byId.get(id);
        if (!node || busy) return;
        onSelectAppearance(id);
        const el = viewport.current;
        if (el)
            el.scrollTo({
                left: Math.max(0, (el.clientWidth - tree.width * zoom) / 2) + (node.x + node.width / 2) * zoom - el.clientWidth / 2,
                top: Math.max(0, (el.clientHeight - tree.height * zoom) / 2) + (node.y + node.height / 2) * zoom - el.clientHeight / 2,
            });
    };
    const changeZoom = (next: number) => {
        const el = viewport.current;
        if (!el) return;
        const value = clampTreeZoom(next);
        const cx = (el.scrollLeft + el.clientWidth / 2 - Math.max(0, (el.clientWidth - tree.width * zoom) / 2)) / zoom;
        const cy = (el.scrollTop + el.clientHeight / 2 - Math.max(0, (el.clientHeight - tree.height * zoom) / 2)) / zoom;
        setZoom(value);
        window.requestAnimationFrame(() => el.scrollTo(cx * value + Math.max(0, (el.clientWidth - tree.width * value) / 2) - el.clientWidth / 2, cy * value + Math.max(0, (el.clientHeight - tree.height * value) / 2) - el.clientHeight / 2));
    };
    const startPan = (event: PointerEvent<HTMLDivElement>) => {
        if (event.button !== 0 || (event.target as HTMLElement).closest("button,a,input,select,textarea,summary")) return;
        const el = event.currentTarget;
        event.preventDefault();
        el.focus();
        el.setPointerCapture(event.pointerId);
        pan.current = { pointerId: event.pointerId, x: event.clientX, y: event.clientY, left: el.scrollLeft, top: el.scrollTop };
        setPanning(true);
    };
    const endPan = (event: PointerEvent<HTMLDivElement>) => {
        if (pan.current?.pointerId !== event.pointerId) return;
        pan.current = null;
        setPanning(false);
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };
    const startNode = (event: PointerEvent<HTMLButtonElement>, id: string) => {
        if (busy || event.button !== 0) return;
        const node = byId.get(id);
        if (!node) return;
        event.stopPropagation();
        event.preventDefault();
        event.currentTarget.focus();
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = { id, pointerId: event.pointerId, x: event.clientX, y: event.clientY, origin: { x: node.x, y: node.y }, positions: { ...positions } };
    };
    const moveNode = (event: PointerEvent<HTMLButtonElement>) => {
        const current = drag.current;
        if (!current || current.pointerId !== event.pointerId) return;
        event.stopPropagation();
        current.positions = { ...current.positions, [current.id]: { x: Math.max(0, Math.min(1_000_000, current.origin.x + (event.clientX - current.x) / zoom)), y: Math.max(0, Math.min(1_000_000, current.origin.y + (event.clientY - current.y) / zoom)) } };
        setDragPositions(current.positions);
    };
    const endNode = (event: PointerEvent<HTMLButtonElement>, cancel = false) => {
        const current = drag.current;
        if (!current || current.pointerId !== event.pointerId) return;
        event.stopPropagation();
        drag.current = null;
        if (!cancel && current.positions[current.id]) setPositions(current.positions);
        setDragPositions(null);
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };

    return (
        <section className={`${styles.root} ${styles.fillHeight} ${styles.compact}`} aria-label="形象关系树">
            <div className={`${styles.toolbar} ${styles.compactToolbar}`}>
                <details className={styles.layoutMenu}>
                    <summary aria-label="关系树布局选项" title="布局选项">
                        <Network size={15} />
                    </summary>
                    <div>
                        <label>
                            节点列表{" "}
                            <select aria-label="定位形象节点" value={selectedAppearanceId} disabled={busy} onChange={(event) => center(event.target.value)}>
                                {tree.nodes.map((node) => (
                                    <option key={node.id} value={node.id}>
                                        {nameById.get(node.id)}
                                    </option>
                                ))}
                            </select>
                        </label>
                        <div className={styles.menuActions}>
                            <button type="button" aria-label="纵向布局" aria-pressed={!horizontal} onClick={() => setHorizontal(false)}>
                                <ChevronsUpDown size={15} />
                                纵向
                            </button>
                            <button type="button" aria-label="横向布局" aria-pressed={horizontal} onClick={() => setHorizontal(true)}>
                                <ChevronsLeftRight size={15} />
                                横向
                            </button>
                            <button type="button" aria-label={minimapVisible ? "隐藏小地图" : "显示小地图"} aria-pressed={minimapVisible} onClick={() => setMinimapVisible((value) => !value)}>
                                <MapIcon size={15} />
                                {minimapVisible ? "隐藏" : "显示"}小地图
                            </button>
                        </div>
                    </div>
                </details>
                <i aria-hidden />
                <button type="button" aria-label="缩小关系树" title="缩小" disabled={zoom <= 0.55} onClick={() => changeZoom(zoom - 0.1)}>
                    <Minus size={14} />
                </button>
                <output aria-label="关系树缩放">{Math.round(zoom * 100)}%</output>
                <button type="button" aria-label="放大关系树" title="放大" disabled={zoom >= 2.5} onClick={() => changeZoom(zoom + 0.1)}>
                    <Plus size={14} />
                </button>
                <i aria-hidden />
                <button type="button" aria-label="适应视图" title="适应视图" onClick={fit}>
                    <Maximize size={15} />
                </button>
                <button
                    type="button"
                    aria-label="整理布局"
                    title="整理布局"
                    onClick={() => {
                        setPositions({});
                    }}
                >
                    <RotateCcw size={15} />
                </button>
            </div>
            <div className={styles.frame}>
                <div
                    className={`${styles.viewport} ${panning ? styles.panning : ""}`}
                    ref={viewport}
                    onScroll={syncView}
                    tabIndex={0}
                    aria-label="形象关系树画布"
                    onPointerDown={startPan}
                    onPointerMove={(event) => {
                        const start = pan.current;
                        if (start?.pointerId === event.pointerId) event.currentTarget.scrollTo(start.left + start.x - event.clientX, start.top + start.y - event.clientY);
                    }}
                    onPointerUp={endPan}
                    onPointerCancel={endPan}
                    onLostPointerCapture={() => {
                        pan.current = null;
                        setPanning(false);
                    }}
                    onKeyDown={(event) => {
                        if (event.target !== event.currentTarget) return;
                        if (event.key === "+" || event.key === "=") {
                            event.preventDefault();
                            changeZoom(zoom + 0.1);
                        } else if (event.key === "-") {
                            event.preventDefault();
                            changeZoom(zoom - 0.1);
                        } else if (event.key === "0") {
                            event.preventDefault();
                            fit();
                        } else if (["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) {
                            event.preventDefault();
                            event.currentTarget.scrollBy(event.key === "ArrowLeft" ? -60 : event.key === "ArrowRight" ? 60 : 0, event.key === "ArrowUp" ? -60 : event.key === "ArrowDown" ? 60 : 0);
                        }
                    }}
                >
                    <div className={styles.canvasCenter}>
                        <div style={{ width: tree.width * zoom, height: tree.height * zoom, margin: "auto", position: "relative", flexShrink: 0 }}>
                            <div className={styles.world} style={{ width: tree.width, height: tree.height, transform: `scale(${zoom})` }}>
                                <svg className={styles.edges} width={tree.width} height={tree.height} aria-hidden="true">
                                    {tree.edges.map((edge) => {
                                        const a = byId.get(edge.from)!;
                                        const b = byId.get(edge.to)!;
                                        return (
                                            <path
                                                key={edge.to}
                                                data-parent={edge.from}
                                                data-child={edge.to}
                                                d={
                                                    horizontal
                                                        ? `M ${a.x + a.width} ${a.y + a.height / 2} H ${a.x + a.width + 28} V ${b.y + b.height / 2} H ${b.x}`
                                                        : `M ${a.x + a.width / 2} ${a.y + a.height} V ${a.y + a.height + 26} H ${b.x + b.width / 2} V ${b.y}`
                                                }
                                            />
                                        );
                                    })}
                                </svg>
                                {tree.nodes.map((node) => (
                                    <div key={node.id} data-appearance-node={node.id} className={`${styles.node} ${selectedAppearanceId === node.id ? styles.selected : ""}`} style={{ left: node.x, top: node.y, width: node.width, height: node.height }}>
                                        {renderNode(node.id)}
                                        <button
                                            type="button"
                                            className={styles.dragHandle}
                                            disabled={busy}
                                            aria-label={`移动${nameById.get(node.id)}节点`}
                                            title="移动节点"
                                            onPointerDown={(event) => startNode(event, node.id)}
                                            onPointerMove={moveNode}
                                            onPointerUp={(event) => endNode(event)}
                                            onPointerCancel={(event) => endNode(event, true)}
                                            onLostPointerCapture={(event) => endNode(event, true)}
                                            onKeyDown={(event) => {
                                                if (busy || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) return;
                                                event.preventDefault();
                                                event.stopPropagation();
                                                setPositions({
                                                    ...positions,
                                                    [node.id]: {
                                                        x: Math.max(0, Math.min(1_000_000, node.x + (event.key === "ArrowLeft" ? -20 : event.key === "ArrowRight" ? 20 : 0))),
                                                        y: Math.max(0, Math.min(1_000_000, node.y + (event.key === "ArrowUp" ? -20 : event.key === "ArrowDown" ? 20 : 0))),
                                                    },
                                                });
                                            }}
                                        >
                                            <GripHorizontal size={16} />
                                        </button>
                                    </div>
                                ))}
                            </div>
                        </div>
                    </div>
                </div>
                {minimapVisible ? (
                    <svg className={styles.minimap} viewBox={`0 0 ${tree.width} ${tree.height}`} role="group" aria-label="形象关系小地图">
                        {tree.nodes.map((node) => (
                            <rect
                                key={node.id}
                                x={node.x}
                                y={node.y}
                                width={node.width}
                                height={node.height}
                                className={selectedAppearanceId === node.id ? styles.mapSelected : ""}
                                tabIndex={0}
                                role="button"
                                aria-label={`定位${nameById.get(node.id)}`}
                                aria-pressed={selectedAppearanceId === node.id}
                                onClick={() => center(node.id)}
                                onKeyDown={(event) => {
                                    if (event.key === "Enter" || event.key === " ") {
                                        event.preventDefault();
                                        center(node.id);
                                    }
                                }}
                            >
                                <title>{nameById.get(node.id)}</title>
                            </rect>
                        ))}
                        <rect className={styles.mapViewport} x={view.x} y={view.y} width={Math.min(view.width, tree.width)} height={Math.min(view.height, tree.height)} />
                    </svg>
                ) : null}
            </div>
        </section>
    );
}
