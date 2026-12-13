import { useEffect, useRef, useState, type CSSProperties } from "react";
import { GripHorizontal, GripVertical } from "lucide-react";
import { useUserStore } from "@/stores/use-user-store";
import { DEFAULT_DRAMA_CONSOLE_COLUMNS, readDramaConsoleColumns, resizeDramaConsoleColumns, type DramaConsoleColumns } from "@/lib/drama/console-columns";

export function useDramaConsoleLayout(projectId: string) {
    const userId = useUserStore((state) => state.user?.id || "guest"),
        workspaceId = useUserStore((state) => state.workspaceContext?.workspaceId || "");
    const key = JSON.stringify(["drama-console-columns-v2", userId, workspaceId, projectId]);
    const [state, setState] = useState({ key: "", value: DEFAULT_DRAMA_CONSOLE_COLUMNS, custom: false });
    const [assetsCollapsed, setAssetsCollapsed] = useState(false);
    const [filmstripHeight, setFilmstripHeight] = useState(164);
    const filmstripDrag = useRef<{ y: number; height: number; max: number } | null>(null);
    const value = state.key === key ? state.value : DEFAULT_DRAMA_CONSOLE_COLUMNS;
    const current = useRef({ key, value });
    current.current = { key, value };
    const drag = useRef<{ key: string; x: number; width: number; value: DramaConsoleColumns } | null>(null);
    useEffect(() => {
        let next = DEFAULT_DRAMA_CONSOLE_COLUMNS;
        let custom = false;
        try {
            const saved = localStorage.getItem(key);
            next = readDramaConsoleColumns(JSON.parse(saved || "null"));
            custom = Boolean(saved);
        } catch {
            /* Layout preferences may be unavailable in private mode. */
        }
        setState({ key, value: next, custom });
        drag.current = null;
    }, [key]);
    const persist = (next: DramaConsoleColumns) => {
        setState({ key, value: next, custom: true });
        try {
            localStorage.setItem(key, JSON.stringify(next));
        } catch {
            /* A layout preference never blocks editing. */
        }
    };
    const resetColumns = () => {
        setState({ key, value: DEFAULT_DRAMA_CONSOLE_COLUMNS, custom: false });
        try {
            localStorage.removeItem(key);
        } catch {
            /* Optional display preference. */
        }
    };
    const separator = (side: "assets" | "preview") => (
        <div
            className="drama-console-separator"
            role="separator"
            aria-orientation="vertical"
            aria-label={side === "assets" ? "调整资产栏宽度" : "调整预览栏宽度"}
            aria-valuemin={12}
            aria-valuemax={48}
            aria-valuenow={Math.round(value[side] * 100)}
            tabIndex={0}
            title="拖动调整宽度，双击恢复"
            onDoubleClick={resetColumns}
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                const width = event.currentTarget.parentElement?.getBoundingClientRect().width || 0;
                if (width < 760) return;
                event.preventDefault();
                event.currentTarget.setPointerCapture(event.pointerId);
                const parent = event.currentTarget.parentElement;
                const assets = parent?.querySelector(".drama-console-assets")?.getBoundingClientRect().width || value.assets * width;
                const preview = parent?.querySelector(".drama-sdx-side")?.getBoundingClientRect().width || value.preview * width;
                drag.current = { key, x: event.clientX, width, value: { assets: assets / width, preview: preview / width } };
            }}
            onPointerMove={(event) => {
                const start = drag.current;
                if (!start || start.key !== key || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
                setState({ key, value: resizeDramaConsoleColumns(start.value, side, event.clientX - start.x, start.width), custom: true });
            }}
            onPointerUp={(event) => {
                if (drag.current?.key === key) persist(current.current.value);
                drag.current = null;
                if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
            }}
            onPointerCancel={() => {
                drag.current = null;
            }}
            onKeyDown={(event) => {
                if (!["ArrowLeft", "ArrowRight", "Home"].includes(event.key)) return;
                event.preventDefault();
                const width = event.currentTarget.parentElement?.getBoundingClientRect().width || 0;
                if (event.key === "Home") resetColumns();
                else persist(resizeDramaConsoleColumns(value, side, (event.key === "ArrowLeft" ? -1 : 1) * 16, width));
            }}
        >
            <GripVertical aria-hidden className="size-3" />
        </div>
    );
    const filmstripSeparator = (
        <div
            className="drama-filmstrip-separator"
            role="separator"
            aria-label="调整分镜条高度"
            aria-orientation="horizontal"
            aria-valuemin={140}
            aria-valuemax={280}
            aria-valuenow={filmstripHeight}
            tabIndex={0}
            title="拖动调整分镜条高度"
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                const height = event.currentTarget.parentElement?.getBoundingClientRect().height || 0;
                if (height < 420) return;
                event.preventDefault();
                event.currentTarget.setPointerCapture(event.pointerId);
                filmstripDrag.current = { y: event.clientY, height: filmstripHeight, max: Math.min(280, height - 240) };
            }}
            onPointerMove={(event) => {
                const start = filmstripDrag.current;
                if (start && event.currentTarget.hasPointerCapture(event.pointerId)) setFilmstripHeight(Math.max(140, Math.min(start.max, start.height + start.y - event.clientY)));
            }}
            onPointerUp={(event) => {
                filmstripDrag.current = null;
                if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
            }}
            onPointerCancel={() => {
                filmstripDrag.current = null;
            }}
            onDoubleClick={() => setFilmstripHeight(164)}
            onKeyDown={(event) => {
                if (!["ArrowUp", "ArrowDown", "Home"].includes(event.key)) return;
                event.preventDefault();
                setFilmstripHeight((height) => (event.key === "Home" ? 164 : Math.max(140, Math.min(280, height + (event.key === "ArrowUp" ? 16 : -16)))));
            }}
        >
            <GripHorizontal aria-hidden className="size-3" />
        </div>
    );
    return {
        style: {
            "--drama-console-assets-width": assetsCollapsed ? "48px" : state.key === key && state.custom ? `${value.assets * 100}%` : "300px",
            "--drama-console-preview-width": state.key === key && state.custom ? `${value.preview * 100}%` : "calc((100% - 316px) / 3)",
            "--drama-console-filmstrip-height": `${filmstripHeight}px`,
        } as CSSProperties,
        separator,
        filmstripSeparator,
        assetsCollapsed,
        toggleAssets: () => setAssetsCollapsed((value) => !value),
    };
}
