import { useState, useContext, type ReactNode } from "react";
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
import { dramaProductionStep } from "@/lib/drama/production-step";
import { DramaEditContext } from "@/pages/projects/studio/edit-guard";
import { useDramaApp } from "@/pages/projects/studio/feedback-center";
import { ProductionActionPreview, type DramaProductionPreview } from "@/pages/projects/studio/production-action-preview";
import "./production-controls.css";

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
    const generationAvailable = useUserStore((state) => !state.platformIdentity || Boolean(state.features.dramaEditor?.previewOperations?.includes("media.release")));
    const barrier = useContext(DramaEditContext);
    const [busy, setBusy] = useState(false);
    const [input, setInput] = useState<DramaProductionPreview>();
    const episode = summary.episodes.find((item) => item.id === episodeId);
    const step = dramaProductionStep(episode, generationAvailable);
    const disabled = busy || Boolean(input) || summary.production.status === "draft";
    const automatic = summary.production.settings.mediaMode === "auto";
    const running = summary.production.status === "running";
    const refresh = () => client.invalidateQueries({ queryKey: dramaKeys.resource(summary.project.id) });
    const perform = async (operation: () => Promise<void>) => {
        if (busy || input) return;
        setBusy(true);
        try {
            await barrier?.flush();
            await beforeAction?.();
            await operation();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setBusy(false);
        }
    };
    const submit = (target: "assets" | "storyboards" | "episodes", all = false) =>
        void perform(async () => {
            const current = await getDrama(summary.project.id);
            const chosen = all ? current.episodes : current.episodes.filter((item) => item.id === episodeId);
            if (!chosen.length) throw new Error("请先完成分集准备");
            setInput({
                operation: "media.release",
                target: {},
                expectedProductionRevision: current.production.revision,
                dispatchPolicy: "selected_only",
                input: { onlySelected: false, release: { target, episodeIds: chosen.map((item) => item.id), expectedEpisodes: chosen.map((item) => ({ id: item.id, revision: item.revision })) } },
            });
        });
    const run = (mode: "auto" | "manual", all = false) =>
        void perform(async () => {
            const current = await getDrama(summary.project.id);
            const chosen = all ? current.episodes : current.episodes.filter((item) => item.id === episodeId);
            if (mode === "auto" && !chosen.length) throw new Error("请先打开要制作的分集");
            await submitDramaWorkspaceCommand(summary.project.id, {
                operation: "production.mode",
                id: summary.project.id,
                input: {
                    expectedProductionRevision: current.production.revision,
                    mode,
                    episodeIds: chosen.map((item) => item.id),
                    expectedEpisodes: chosen.map((item) => ({ id: item.id, revision: item.revision })),
                },
            });
            await refresh();
            message.success(mode === "auto" ? "已开启所选分集的自动接续" : "已切回分步，当前已受理步骤继续完成");
        });
    const scopeLabel = summary.production.settings.autoEpisodeIds?.length
        ? summary.episodes
              .filter((item) => summary.production.settings.autoEpisodeIds!.includes(item.id))
              .map((item) => `第 ${item.number} 集`)
              .join("、")
        : "全剧";
    const activeScope = automatic ? summary.episodes.filter((item) => summary.production.settings.autoEpisodeIds?.includes(item.id)) : summary.episodes;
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
                return next;
            });
            return;
        }
        if (!step.edit) return onOpenFinal(episode.id);
        let query = step.edit === "assets" ? "view=cast&assets=episodes" : step.edit === "table" ? "tab=board&layout=table" : "tab=board&layout=console";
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
            {!episode && !hideStatus && <span className="drama-stage-mode">{readyForEditing ? "视频片段就绪 · 可整理成片" : automatic && running ? `自动接续已开启 · ${scopeLabel}` : "分步制作 · 按集接续"}</span>}
            {secondaryActions}
            <Dropdown
                trigger={["click"]}
                menu={{
                    items: [
                        ...(episode
                            ? [{ key: "auto-episode", label: "自动制作本集（至视频片段）", disabled: !generationAvailable, onClick: () => run("auto") }]
                            : [
                                  { key: "assets-all", label: "补齐全剧资产", disabled: !generationAvailable || !summary.episodes.length, onClick: () => submit("assets", true) },
                                  { key: "auto-all", label: "自动制作全剧（至视频片段）", disabled: !generationAvailable, onClick: () => run("auto", true) },
                              ]),
                        ...(automatic ? [{ key: "manual", label: "切回分步（当前步骤继续完成）", onClick: () => run("manual", true) }] : []),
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
                    onSubmitted={() => void refresh()}
                />
            )}
            {episode && (!generationAvailable || step.pending || step.panel) && (
                <span className="drama-stage-reason" role="status">
                    {!generationAvailable ? "当前环境未开启模型生成，可手工编辑本集内容" : episode.nextAction?.reason || "正在核对本集制作状态"}
                </span>
            )}
        </div>
    );
}
