import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { nanoid } from "nanoid";
import { useQueryClient } from "@tanstack/react-query";
import { useBlocker } from "react-router";
import { DramaEditContext } from "@/pages/projects/studio/edit-guard";
import { dramaBindingDirty, dramaBindingValue } from "@/lib/canvas/drama-live-binding";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { saveDramaCanvasBinding, type DramaCanvasSaveCheckpoint } from "@/services/drama-canvas-edit";
import type { CanvasNodeData } from "@/types/canvas";

export function useDramaCanvasEdits(projectId: string, nodes: CanvasNodeData[], nodesRef: { current: CanvasNodeData[] }, setNodes: (update: (current: CanvasNodeData[]) => CanvasNodeData[]) => void) {
    const client = useQueryClient();
    const [error, setError] = useState("");
    const [saving, setSaving] = useState(false);
    const flight = useRef<Promise<void> | null>(null);
    const rejected = useRef(new Map<string, string>());
    const dirty = nodes.some((node) => node.metadata?.dramaBinding?.projectId === projectId && dramaBindingDirty(node));
    const barrier = useContext(DramaEditContext);
    const blocker = useBlocker(({ currentLocation, nextLocation }) => (dirty || Boolean(barrier?.changed())) && (currentLocation.pathname !== nextLocation.pathname || currentLocation.search !== nextLocation.search));
    const flush = useCallback(async () => {
        if (flight.current) return flight.current;
        if (!nodesRef.current.some((node) => node.metadata?.dramaBinding?.projectId === projectId && dramaBindingDirty(node))) return;
        const operation = (async () => {
            setSaving(true);
            try {
                for (const nodeId of nodesRef.current.map((node) => node.id)) {
                    const node = nodesRef.current.find((item) => item.id === nodeId)!;
                    if (node.metadata?.dramaBinding?.projectId !== projectId || !dramaBindingDirty(node)) continue;
                    const binding = node.metadata.dramaBinding;
                    const checkpoint = (saved: DramaCanvasSaveCheckpoint) => {
                        const update = (current: CanvasNodeData[]) =>
                            current.map((item) => {
                                const linked = item.metadata?.dramaBinding;
                                if (!linked || linked.projectId !== projectId) return item;
                                let revision = linked.revision;
                                if (linked.kind === binding.kind && linked.id === binding.id) revision = saved.revision;
                                if ((linked.kind === "shots" || linked.kind === "episode") && linked.episodeId === binding.episodeId && saved.episodeRevision != null) revision = saved.episodeRevision;
                                if (linked.kind === "segment" && linked.id === binding.id && saved.segmentRevision != null) revision = saved.segmentRevision;
                                return {
                                    ...item,
                                    metadata: {
                                        ...item.metadata,
                                        ...(item.id === node.id && saved.rowIdChange && item.metadata?.storyboard
                                            ? { storyboard: { ...item.metadata.storyboard, rows: item.metadata.storyboard.rows.map((row) => (row.id === saved.rowIdChange!.from ? { ...row, id: saved.rowIdChange!.to } : row)) } }
                                            : {}),
                                        dramaBinding: { ...linked, revision, baseline: item.id === node.id ? saved.value : linked.baseline },
                                    },
                                };
                            });
                        nodesRef.current = update(nodesRef.current);
                        setNodes(update);
                    };
                    try {
                        const saved = await saveDramaCanvasBinding(node, checkpoint);
                        checkpoint(saved);
                        rejected.current.delete(node.id);
                    } catch (reason) {
                        const current = nodesRef.current.find((item) => item.id === node.id) || node;
                        rejected.current.set(node.id, `${current.metadata?.dramaBinding?.revision}:${dramaBindingValue(current)}`);
                        throw reason;
                    }
                }
                setError("");
                // The write response is authoritative. Refresh readers without making
                // leaving the canvas wait for every polling query (including billing).
                void client.invalidateQueries({ queryKey: dramaKeys.resource(projectId) });
                if (nodesRef.current.some((node) => node.metadata?.dramaBinding?.projectId === projectId && dramaBindingDirty(node))) throw new Error("还有正在编辑的内容尚未保存，请稍候再切换视图。");
            } catch (reason) {
                setError(reason instanceof Error ? reason.message : "作品内容未保存");
                throw reason;
            } finally {
                setSaving(false);
            }
        })();
        flight.current = operation;
        try {
            await operation;
        } finally {
            flight.current = null;
        }
    }, [projectId, nodesRef, setNodes, client]);
    useEffect(() => {
        if (blocker.state !== "blocked") return;
        void Promise.resolve()
            .then(() => barrier?.flush())
            .then(flush)
            .then(
                () => blocker.proceed(),
                () => blocker.reset(),
            );
    }, [blocker, flush, barrier]);
    useEffect(() => {
        if (!dirty || saving) return;
        const first = nodes.find((node) => node.metadata?.dramaBinding?.projectId === projectId && dramaBindingDirty(node));
        const pending = first && rejected.current.get(first.id) !== `${first.metadata?.dramaBinding?.revision}:${dramaBindingValue(first)}`;
        if (!pending) return;
        const timer = setTimeout(() => void flush().catch(() => {}), 600);
        return () => clearTimeout(timer);
    }, [dirty, nodes, saving, flush, projectId]);
    useEffect(() => {
        if (!dirty) return;
        const warn = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", warn);
        return () => window.removeEventListener("beforeunload", warn);
    }, [dirty]);
    const keepDraftAndReload = useCallback(async () => {
        if (saving) return;
        const drafts: CanvasNodeData[] = [];
        const updated = nodesRef.current.map((node) => {
            if (node.metadata?.dramaBinding?.projectId !== projectId || !dramaBindingDirty(node)) return node;
            const { dramaBinding, dramaRef: _ref, ...metadata } = node.metadata;
            drafts.push({ ...node, id: nanoid(), parentId: undefined, title: `${node.title || "内容"} · 未保存草稿`, position: { x: node.position.x + node.width + 40, y: node.position.y }, metadata });
            return { ...node, metadata: { ...node.metadata, dramaBinding: { ...dramaBinding, revision: -1, baseline: dramaBindingValue(node) } } };
        });
        const next = [...updated, ...drafts];
        nodesRef.current = next;
        setNodes(() => next);
        rejected.current.clear();
        setError("");
        await client.invalidateQueries({ queryKey: dramaKeys.resource(projectId) });
    }, [saving, nodesRef, setNodes, client, projectId]);
    return { dirty, saving, error, flush, keepDraftAndReload };
}
