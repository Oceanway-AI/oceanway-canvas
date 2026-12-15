import { useRef, useState, useContext, type ReactNode } from "react";
import { Button, Dropdown, type MenuProps } from "antd";
import { Layers, ChevronDown } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router";
import { getDrama, getDramaEpisode, type DramaSummary } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { appProduct } from "@/lib/app-product";
import { promptReady } from "@/pages/projects/studio/segment-parts";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { dramaProductionStep, productionSelection, dramaReleaseInput, requiredAssetAction } from "@/lib/drama/production-step";
import { DramaEditContext } from "@/pages/projects/studio/edit-guard";
import { useDramaApp } from "@/pages/projects/studio/feedback-center";
import { ProductionActionPreview, type DramaProductionPreview } from "@/pages/projects/studio/production-action-preview";
import "./production-controls.css";

export function useDramaReleaseAvailable() {
    return useUserStore((state) => !state.platformIdentity || Boolean(state.features.dramaEditor?.previewOperations?.includes("media.release")));
}

/** 当前集由路由/画布定位传入。选择视图不写配置，所有制作都由显式命令启动。 */
export function DramaProductionControls({
    summary,
    episodeId,
    onOpenFinal,
    onNavigate,
    beforeAction,
    hideStatus = false,
    secondaryActions,
    extraActions = [],
}: {
    summary: DramaSummary;
    episodeId?: string;
    onOpenFinal: (episodeId: string) => void;
    onNavigate?: (path: string) => Promise<void>;
    beforeAction?: () => Promise<void>;
    hideStatus?: boolean;
    secondaryActions?: ReactNode;
    extraActions?: MenuProps["items"];
}) {
    const { message } = useDramaApp();
    const client = useQueryClient();
    const navigate = useNavigate();
    const [, setSearch] = useSearchParams();
    const generationAvailable = useDramaReleaseAvailable();
    const barrier = useContext(DramaEditContext);
    const [busy, setBusy] = useState(false);
    const [input, setInput] = useState<DramaProductionPreview>();
    const episode = summary.episodes.find((item) => item.id === episodeId);
    const assetAction = episode ? undefined : requiredAssetAction(summary.episodes);
    const step = dramaProductionStep(episode, generationAvailable);
    const disabled = busy || Boolean(input) || summary.production.status === "draft";
    const automatic = summary.production.settings.mediaMode === "auto";
    const refresh = () => client.invalidateQueries({ queryKey: dramaKeys.resource(summary.project.id) });
    const performing = useRef(false);
    const perform = async (operation: () => Promise<void>) => {
        if (performing.current || busy || input) return;
        performing.current = true;
        setBusy(true);
        try {
            await barrier?.flush();
            await beforeAction?.();
            await operation();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            performing.current = false;
            setBusy(false);
        }
    };
    const submit = (target: "assets" | "storyboards" | "episodes", all = false) =>
        void perform(async () => {
            const current = await getDrama(summary.project.id);
            setInput(dramaReleaseInput(current, all ? summary.episodes.map((row) => row.id) : episodeId ? [episodeId] : [], target));
        });
    const run = (mode: "auto" | "manual", all = false) =>
        void perform(async () => {
            const current = await getDrama(summary.project.id);
            const ids = all ? summary.episodes.map((row) => row.id) : episodeId ? [episodeId] : [];
            await submitDramaWorkspaceCommand(summary.project.id, {
                operation: "production.mode",
                id: summary.project.id,
                input: {
                    expectedProductionRevision: current.production.revision,
                    mode,
                    ...productionSelection(current, ids),
                },
            });
            await refresh();
            message.success(mode === "auto" ? "已开启所选分集的自动接续" : "已切回分步，当前已受理步骤继续完成");
        });
    const scopeIds = new Set(summary.production.settings.autoEpisodeIds);
    const activeScope = automatic && scopeIds.size ? summary.episodes.filter((item) => scopeIds.has(item.id)) : summary.episodes;
    const scopeLabel = !scopeIds.size ? "全剧" : !activeScope.length ? "所选分集已变更" : activeScope.length > 3 ? `已选 ${activeScope.length} 集` : activeScope.map((item) => `第 ${item.number} 集`).join("、");
    const readyForEditing = activeScope.length > 0 && activeScope.every((item) => item.nextAction?.action === "edit_final" || item.nextAction?.action === "complete");
    const openStep = async () => {
        if (!episode) return;
        const base = `/projects/${summary.project.id}/e/${episode.id}`;
        if (step.panel) {
            if (onNavigate && appProduct !== "drama") return onNavigate(`${base}?panel=${step.panel}`);
            const panel = step.panel;
            setSearch((current) => {
                const next = new URLSearchParams(current);
                next.set("panel", panel);
                if (panel === "jobs") next.set("jobEpisode", episode.id);
                else next.delete("jobEpisode");
                return next;
            });
            return;
        }
        if (!step.edit) return onOpenFinal(episode.id);
        let query = step.edit === "assets" ? "view=cast&assets=required" : step.edit === "table" ? "tab=board&layout=table" : "tab=board&layout=console";
        if (step.edit === "console" && episode.nextAction?.nextSegmentId) query += `&segmentId=${encodeURIComponent(episode.nextAction.nextSegmentId)}`;
        if (step.edit === "prompt") {
            const detail = await getDramaEpisode(summary.project.id, episode.id);
            const segment = detail.segments.find((item) => !promptReady(item) && item.promptStatus !== "queued" && item.promptStatus !== "running");
            if (segment && detail.assetReadiness?.ready) query += `&edit=prompt&segmentId=${encodeURIComponent(segment.id)}&segment=${segment.index}`;
        }
        const path = `${base}?${query}`;
        if (onNavigate) await onNavigate(path);
        else await navigate(path);
    };
    return (
        <div className="drama-stage-actions" data-canvas-no-zoom data-canvas-wheel-scroll aria-label={episode ? `第 ${episode.number} 集制作操作` : "全剧制作操作"}>
            {episode && (
                <Button className="btn" loading={busy || Boolean(input)} disabled={disabled || step.pending} title={episode.nextAction?.reason} onClick={() => (step.target ? submit(step.target) : void perform(openStep))}>
                    {step.label}
                </Button>
            )}
            {!episode && !hideStatus && (
                <span className="drama-stage-mode">
                    {automatic ? `自动制作 · ${scopeLabel}` : "分步制作"}
                    {readyForEditing && " · 片段就绪"}
                </span>
            )}
            {secondaryActions}
            <Dropdown
                trigger={["click"]}
                menu={{
                    items: [
                        ...(episode
                            ? [{ key: "auto-episode", label: "自动制作本集（至视频片段）", disabled: !generationAvailable, onClick: () => run("auto") }]
                            : [
                                  { key: "assets-all", label: assetAction?.label, disabled: !generationAvailable || !assetAction?.enabled, onClick: () => submit("assets", true) },
                                  { key: "auto-all", label: "自动制作全剧（至视频片段）", disabled: !generationAvailable, onClick: () => run("auto", true) },
                              ]),
                        ...(automatic ? [{ key: "manual", label: `将自动范围（${scopeLabel}）切回分步，已受理的步骤继续`, onClick: () => run("manual", true) }] : []),
                        ...extraActions,
                    ],
                }}
            >
                <Button className="btn drama-stage-more" icon={!episode ? <Layers size={15} /> : undefined} disabled={disabled} aria-label={episode ? `第 ${episode.number} 集更多制作操作` : "全剧制作操作菜单"}>
                    {episode ? "更多" : "全剧操作"}
                    <ChevronDown size={13} />
                </Button>
            </Dropdown>
            {input && (
                <ProductionActionPreview
                    projectId={summary.project.id}
                    input={input}
                    onClose={() => {
                        setInput(undefined);
                        void refresh();
                    }}
                />
            )}
            {episode && !hideStatus && (!generationAvailable || step.pending || step.panel) && (
                <span className="drama-stage-reason" role="status">
                    {!generationAvailable && !step.panel && step.edit ? "当前环境未开启模型生成，可手工编辑本集内容" : episode.nextAction?.reason || "正在核对本集制作状态"}
                </span>
            )}
        </div>
    );
}
