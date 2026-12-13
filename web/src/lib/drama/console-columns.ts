export type DramaConsoleColumns = { assets: number; preview: number };
export const DEFAULT_DRAMA_CONSOLE_COLUMNS: DramaConsoleColumns = { assets: 0.24, preview: 0.3 };
export function readDramaConsoleColumns(value: unknown): DramaConsoleColumns {
    if (!value || typeof value !== "object") return DEFAULT_DRAMA_CONSOLE_COLUMNS;
    const { assets, preview } = value as Partial<DramaConsoleColumns>;
    return typeof assets === "number" && typeof preview === "number" && Number.isFinite(assets) && Number.isFinite(preview) && assets >= 0.12 && preview >= 0.12 && assets <= 0.48 && preview <= 0.48 && assets + preview <= 0.72
        ? { assets, preview }
        : DEFAULT_DRAMA_CONSOLE_COLUMNS;
}
export function resizeDramaConsoleColumns(value: DramaConsoleColumns, side: "assets" | "preview", delta: number, width: number): DramaConsoleColumns {
    if (!Number.isFinite(width) || width < 760 || !Number.isFinite(delta)) return value;
    const min = side === "assets" ? 180 : 220;
    const other = side === "assets" ? Math.max(220, value.preview * width) : Math.max(180, value.assets * width);
    const max = Math.min(width * 0.48, width - other - 320 - 16);
    const next = Math.min(max, Math.max(min, value[side] * width + (side === "preview" ? -delta : delta)));
    return { ...value, [side]: next / width };
}
