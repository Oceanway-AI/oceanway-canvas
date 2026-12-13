import { Clapperboard, LoaderCircle, Network } from "lucide-react";
import { loadCanvasProjectPage } from "@/lib/workspace-route-modules";

function prepareCanvas() {
    void loadCanvasProjectPage().catch(() => undefined);
}

/** Two editors of the same project; the active view never starts production. */
export function DramaViewSwitch({ view, busy = false, onSwitch }: { view: "production" | "canvas"; busy?: boolean; onSwitch: () => void }) {
    return (
        <div className="drama-view-switch inline-flex shrink-0 items-center gap-0.5 rounded-md border border-border bg-surface-sunken p-0.5" role="group" aria-label="作品编辑视图">
            {(
                [
                    ["production", "制作", Clapperboard],
                    ["canvas", "画布", Network],
                ] as const
            ).map(([key, label, Icon]) => (
                <button
                    key={key}
                    type="button"
                    aria-label={`${label}视图`}
                    title={`${label}视图`}
                    aria-pressed={view === key}
                    disabled={busy}
                    onPointerEnter={key === "canvas" && view !== key ? prepareCanvas : undefined}
                    onFocus={key === "canvas" && view !== key ? prepareCanvas : undefined}
                    onClick={() => {
                        if (view !== key) onSwitch();
                    }}
                    className={`inline-flex h-8 items-center justify-center gap-1.5 rounded px-2.5 text-xs transition-colors disabled:opacity-50 ${view === key ? "bg-surface-raised text-foreground shadow-sm" : "text-muted-foreground hover:bg-surface-hover hover:text-foreground"}`}
                >
                    {busy && view !== key ? <LoaderCircle className="size-3.5 animate-spin" /> : <Icon className="size-3.5" />}
                    <span>{label}</span>
                </button>
            ))}
        </div>
    );
}
