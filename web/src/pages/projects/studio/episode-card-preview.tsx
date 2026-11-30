import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { ArrowUpRight, ChevronsDown, ImageIcon, Play, Trash2 } from "lucide-react";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { getDramaEpisode, listDramaCast, type DramaCast, type DramaEpisodeRow } from "@/services/api/drama";
import { CAST_KIND_LABEL, MediaThumb, parseList } from "../drama-shared";

// Keep the source card's top/bottom anchor and expand to three card rows.
function previewPlacement(rect: DOMRect) {
    const margin = 12;
    const preferred = 559;
    const below = window.innerHeight - margin - rect.top;
    const above = rect.bottom - margin;
    const opensUp = below < preferred && above > below;
    const height = Math.min(preferred, Math.max(below, above), window.innerHeight - margin * 2);
    const width = Math.min(rect.width, window.innerWidth - margin * 2);
    return {
        left: Math.max(margin, Math.min(rect.left, window.innerWidth - margin - width)),
        top: Math.max(margin, Math.min(opensUp ? rect.bottom - height : rect.top, window.innerHeight - margin - height)),
        width,
        height,
        transformOrigin: opensUp ? "bottom center" : "top center",
    };
}

export function EpisodeCardPreview({ projectId, episode, onSelect, onPreview, onDelete, children }: { projectId: string; episode: DramaEpisodeRow; onSelect: () => void; onPreview: () => void; onDelete: () => void; children: ReactNode }) {
    const anchor = useRef<HTMLElement>(null);
    const panel = useRef<HTMLDivElement>(null);
    const trigger = useRef<HTMLButtonElement>(null);
    const closeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
    const focusOnOpen = useRef(false);
    const [expanded, setExpanded] = useState(false);
    const [placement, setPlacement] = useState<ReturnType<typeof previewPlacement>>();
    const panelId = useId();
    const root = anchor.current?.closest(".drama-root");
    const detailQuery = useQuery({ queryKey: dramaKeys.episode(projectId, episode.id), queryFn: ({ signal }) => getDramaEpisode(projectId, episode.id, signal), enabled: expanded });
    const castQuery = useQuery({ queryKey: dramaKeys.cast(projectId), queryFn: ({ signal }) => listDramaCast(projectId, signal), enabled: expanded });
    const detail = detailQuery.data;
    const referenced = new Set<string>();
    for (const shot of detail?.shots || []) {
        for (const id of [...parseList(shot.castIdsJson), ...parseList(shot.lookCastIdsJson), ...parseList(shot.propIdsJson), shot.sceneCastId || ""]) {
            if (id) referenced.add(id);
        }
    }
    for (const segment of detail?.segments || []) {
        for (const reference of [...segment.request.references, ...(segment.request.audioReferences || [])]) {
            if (reference.castId) referenced.add(reference.castId);
        }
    }
    const assets = (castQuery.data?.cast || []).filter((cast) => referenced.has(cast.id));
    const keepOpen = useCallback(() => {
        clearTimeout(closeTimer.current);
        closeTimer.current = undefined;
    }, []);
    const close = useCallback(() => {
        keepOpen();
        setExpanded(false);
    }, [keepOpen]);
    const scheduleClose = () => {
        keepOpen();
        closeTimer.current = setTimeout(() => {
            if (!panel.current?.contains(document.activeElement)) close();
        }, 80);
    };
    const place = useCallback(() => {
        if (anchor.current) setPlacement(previewPlacement(anchor.current.getBoundingClientRect()));
    }, []);
    const expand = (focus: boolean) => {
        keepOpen();
        focusOnOpen.current = focus;
        place();
        setExpanded(true);
    };
    useLayoutEffect(() => {
        if (expanded && focusOnOpen.current) panel.current?.focus({ preventScroll: true });
    }, [expanded]);
    useEffect(() => keepOpen, [keepOpen]);
    useEffect(() => {
        if (!expanded) return;
        const outside = (event: PointerEvent) => {
            if (!anchor.current?.contains(event.target as Node) && !panel.current?.contains(event.target as Node)) close();
        };
        const escape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            close();
            trigger.current?.focus({ preventScroll: true });
        };
        const resize = new ResizeObserver(place);
        if (anchor.current) resize.observe(anchor.current);
        window.addEventListener("scroll", place, true);
        window.addEventListener("resize", place);
        document.addEventListener("pointerdown", outside);
        document.addEventListener("keydown", escape);
        return () => {
            resize.disconnect();
            window.removeEventListener("scroll", place, true);
            window.removeEventListener("resize", place);
            document.removeEventListener("pointerdown", outside);
            document.removeEventListener("keydown", escape);
        };
    }, [expanded, place, close]);
    return (
        <>
            <article
                ref={anchor}
                className="drama-episode-card"
                onMouseEnter={keepOpen}
                onMouseLeave={scheduleClose}
                onFocus={keepOpen}
                onBlur={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget) && !panel.current?.contains(event.relatedTarget)) scheduleClose();
                }}
            >
                {children}
                <button
                    ref={trigger}
                    type="button"
                    className="drama-episode-expand"
                    aria-label={`展开第 ${episode.number} 集剧本与资产`}
                    aria-expanded={expanded}
                    aria-controls={expanded ? panelId : undefined}
                    onMouseEnter={() => expand(false)}
                    onClick={() => expand(true)}
                >
                    <ChevronsDown aria-hidden />
                </button>
            </article>
            {expanded &&
                placement &&
                root &&
                createPortal(
                    <div
                        ref={panel}
                        id={panelId}
                        role="dialog"
                        aria-modal="false"
                        aria-label={`第 ${episode.number} 集剧本与资产`}
                        tabIndex={-1}
                        className="drama-episode-preview"
                        style={placement}
                        onMouseEnter={keepOpen}
                        onMouseLeave={scheduleClose}
                        onFocus={keepOpen}
                        onBlur={(event) => {
                            if (!event.currentTarget.contains(event.relatedTarget) && !anchor.current?.contains(event.relatedTarget)) scheduleClose();
                        }}
                    >
                        <header className="drama-episode-preview-header">
                            <strong>第 {episode.number} 集</strong>
                            <button
                                type="button"
                                aria-label={`删除第 ${episode.number} 集`}
                                onClick={() => {
                                    close();
                                    onDelete();
                                }}
                            >
                                <Trash2 className="size-4" />
                            </button>
                        </header>
                        <div className="drama-episode-preview-body">
                            <section className="drama-episode-preview-script">
                                <h4>剧本</h4>
                                <div className="drama-episode-preview-scroll thin-scrollbar" tabIndex={0} aria-label={`第 ${episode.number} 集剧本正文`}>
                                    {detail ? (
                                        <>
                                            <p>{detail.episode.title}</p>
                                            {detail.shots.length ? (
                                                detail.shots.map((shot, index) => (
                                                    <div className="drama-episode-preview-shot" key={shot.id}>
                                                        {shot.scene && (index === 0 || detail.shots[index - 1].scene !== shot.scene) ? <h5>{shot.scene}</h5> : null}
                                                        {shot.action ? <p>{shot.action}</p> : null}
                                                        {shot.dialogue ? (
                                                            <p>
                                                                {shot.speaker ? `${shot.speaker}：` : ""}
                                                                {shot.dialogue}
                                                            </p>
                                                        ) : null}
                                                    </div>
                                                ))
                                            ) : (
                                                <p>{detail.episode.synopsis || "暂无剧本"}</p>
                                            )}
                                        </>
                                    ) : detailQuery.isError ? (
                                        <div className="drama-episode-preview-feedback" role="alert">
                                            剧本加载失败
                                            <Button type="link" onClick={() => void detailQuery.refetch()}>
                                                重试
                                            </Button>
                                        </div>
                                    ) : (
                                        <p className="drama-episode-preview-feedback" role="status">
                                            正在加载剧本…
                                        </p>
                                    )}
                                </div>
                            </section>
                            <section className="drama-episode-preview-assets">
                                <h4>资产</h4>
                                <div className="drama-episode-preview-scroll thin-scrollbar">
                                    {detailQuery.isError && !detail ? (
                                        <p className="drama-episode-preview-feedback">加载剧本后可查看本集资产</p>
                                    ) : castQuery.isError && !castQuery.data ? (
                                        <div className="drama-episode-preview-feedback" role="alert">
                                            资产加载失败
                                            <Button type="link" onClick={() => void castQuery.refetch()}>
                                                重试
                                            </Button>
                                        </div>
                                    ) : !detail || !castQuery.data ? (
                                        <p className="drama-episode-preview-feedback" role="status">
                                            正在加载资产…
                                        </p>
                                    ) : assets.length ? (
                                        (["character", "scene", "prop"] as const).map((kind) => {
                                            const group = assets.filter((cast) => cast.kind === kind);
                                            return group.length ? (
                                                <div className="drama-episode-preview-group" key={kind}>
                                                    <h5>
                                                        {CAST_KIND_LABEL[kind]}（{group.length}）
                                                    </h5>
                                                    {group.map((cast) => (
                                                        <PreviewAsset key={cast.id} cast={cast} root={root} />
                                                    ))}
                                                </div>
                                            ) : null;
                                        })
                                    ) : (
                                        <p className="drama-episode-preview-feedback">暂无本集资产</p>
                                    )}
                                </div>
                            </section>
                        </div>
                        <footer className="drama-episode-preview-footer">
                            {episode.finalResourceId ? (
                                <Button icon={<Play className="size-3.5" />} onClick={onPreview}>
                                    预览成片
                                </Button>
                            ) : null}
                            <Button onClick={onSelect}>
                                进入创作 <ArrowUpRight className="size-3.5" />
                            </Button>
                        </footer>
                    </div>,
                    root,
                )}
        </>
    );
}

function PreviewAsset({ cast, root }: { cast: DramaCast; root: Element }) {
    const [position, setPosition] = useState<{ left: number; top: number }>();
    const name = cast.parentId && cast.lookName ? `${cast.name} · ${cast.lookName}` : cast.name;
    return (
        <div className="drama-episode-preview-asset">
            <span
                className="drama-episode-preview-thumb"
                tabIndex={cast.imageResourceId ? 0 : undefined}
                aria-label={`预览${name}`}
                onMouseEnter={(event) => {
                    if (!cast.imageResourceId) return;
                    const rect = event.currentTarget.getBoundingClientRect();
                    setPosition({ left: Math.max(12, Math.min(rect.right + 10, window.innerWidth - 212)), top: Math.max(12, Math.min(rect.top, window.innerHeight - 212)) });
                }}
                onMouseLeave={() => setPosition(undefined)}
                onFocus={(event) => {
                    const rect = event.currentTarget.getBoundingClientRect();
                    setPosition({ left: Math.max(12, Math.min(rect.right + 10, window.innerWidth - 212)), top: Math.max(12, Math.min(rect.top, window.innerHeight - 212)) });
                }}
                onBlur={() => setPosition(undefined)}
            >
                <MediaThumb resourceId={cast.imageResourceId} alt={name} fallback={<ImageIcon className="size-3.5" />} />
            </span>
            <span title={name}>{name}</span>
            {position &&
                createPortal(
                    <div className="drama-episode-preview-zoom" style={position}>
                        <MediaThumb resourceId={cast.imageResourceId} alt={name} />
                    </div>,
                    root,
                )}
        </div>
    );
}
