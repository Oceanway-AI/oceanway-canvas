import { expect, test } from "bun:test";
import { DEFAULT_DRAMA_CONSOLE_COLUMNS, readDramaConsoleColumns, resizeDramaConsoleColumns } from "../src/lib/drama/console-columns";

test("malformed layout preferences cannot collapse the editing pane", () => {
    for (const invalid of [null, {}, { assets: -1, preview: 1 }, { assets: 0.48, preview: 0.48 }, { assets: NaN, preview: 0.2 }]) expect(readDramaConsoleColumns(invalid)).toEqual(DEFAULT_DRAMA_CONSOLE_COLUMNS);
    expect(readDramaConsoleColumns({ assets: 0.25, preview: 0.25 })).toEqual({ assets: 0.25, preview: 0.25 });
});
test("dragging either separator keeps minimum editor and neighboring pane widths", () => {
    const left = resizeDramaConsoleColumns(DEFAULT_DRAMA_CONSOLE_COLUMNS, "assets", 5000, 1280);
    expect(1280 * (1 - left.assets - left.preview) - 16).toBeGreaterThanOrEqual(320);
    const right = resizeDramaConsoleColumns(DEFAULT_DRAMA_CONSOLE_COLUMNS, "preview", -5000, 1280);
    expect(1280 * (1 - right.assets - right.preview) - 16).toBeGreaterThanOrEqual(320);
    expect(resizeDramaConsoleColumns(DEFAULT_DRAMA_CONSOLE_COLUMNS, "assets", -5000, 1280).assets * 1280).toBe(180);
    expect(resizeDramaConsoleColumns(DEFAULT_DRAMA_CONSOLE_COLUMNS, "preview", 5000, 1280).preview * 1280).toBe(220);
});
test("phone layout ignores desktop drag dimensions", () => {
    expect(resizeDramaConsoleColumns(DEFAULT_DRAMA_CONSOLE_COLUMNS, "assets", 20, 390)).toBe(DEFAULT_DRAMA_CONSOLE_COLUMNS);
});
