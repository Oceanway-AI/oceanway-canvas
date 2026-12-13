import { useContext, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { Button, Dropdown } from "antd";
import { Brain, BookOpen, Settings, MoreHorizontal, RotateCcw, ArrowUpRight, GitCompareArrows } from "lucide-react";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { useQueryClient } from "@tanstack/react-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { useSuiteCanvasPanel } from "@/components/suite/canvas-context";
import { DramaLiveContent } from "@/components/drama/live-content";
import { DramaEditContext } from "@/pages/projects/studio/edit-guard";
import { DramaFeedbackProvider, useDramaApp } from "@/pages/projects/studio/feedback-center";
import { SettingsPanel } from "@/pages/projects/studio/panels";
import { QueueBar } from "@/pages/projects/studio/queue-bar";
import { InboxPanel } from "@/pages/projects/studio/inbox-panel";
import { DramaAttention } from "@/pages/projects/studio/attention-panel";
import { ProductionActionPreview, type DramaProductionPreview } from "@/pages/projects/studio/production-action-preview";
import { getDrama, type DramaInboxItem, type DramaJob, type DramaRetryScope } from "@/services/api/drama";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { appProduct } from "@/lib/app-product";
import { siteURL } from "@/lib/site-url";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import type { CanvasDramaController } from "./use-canvas-drama";
import { DramaWorkspaceTools } from "./drama-workspace-tools";
import "@/pages/projects/drama.css";
import "@/pages/projects/workspace.css";
import "./drama-workspace.css";

type WorkspaceProps = { controller: CanvasDramaController; canvasId: string; beforeLeave: () => Promise<void>; onNavigate: (path: string) => Promise<void>; leaving: boolean; children: ReactNode };
const canvasToolClass = "canvas-topbar-action grid size-10 shrink-0 place-items-center rounded-xl disabled:opacity-50";

export function DramaCanvasWorkspace({ controller, ...props }: WorkspaceProps) {
    if (!controller.summary || appProduct !== "drama") return props.children;
    return (
        <DramaFeedbackProvider scope={controller.dramaId}>
            <Workspace controller={controller} {...props} />
        </DramaFeedbackProvider>
    );
}

function Workspace({ controller: drama, canvasId, beforeLeave, onNavigate, leaving, children }: WorkspaceProps) {
    const summary = drama.summary!;
    const barrier = useContext(DramaEditContext);
    const openCandidates = useSuiteCanvasPanel();
    const { message } = useDramaApp();
    const client = useQueryClient();
    const [settings, setSettings] = useState(false);
    const [section, setSection] = useState<"models" | "storyboard" | "consistency" | "execution" | "tools">("models");
    const [params, setParams] = useSearchParams();
    const panel = params.get("panel");
    const setPanel = (value: "jobs" | "inbox" | null) =>
        setParams(
            (current) => {
                const next = new URLSearchParams(current);
                if (value) next.set("panel", value);
                else next.delete("panel");
                return next;
            },
            { replace: true },
        );
    const [leaveChoice, setLeaveChoice] = useState(false);
    const [saving, setSaving] = useState(false);
    const [input, setInput] = useState<DramaProductionPreview>();
    const [preparing, setPreparing] = useState(false);
    const refresh = () => client.invalidateQueries({ queryKey: dramaKeys.resource(summary.project.id) });
    const flush = async () => {
        await barrier?.flush();
        await beforeLeave();
    };
    const go = onNavigate;
    const locate = async (item: Pick<DramaInboxItem, "castId" | "episodeId" | "segmentIndex"> | DramaJob) => {
        try {
            await flush();
            if ("castId" in item && item.castId) await drama.projectCast(item.castId);
            else if (item.episodeId && "segmentIndex" in item && item.segmentIndex >= 0) await drama.projectSegment(item.episodeId, item.segmentIndex);
            else if (item.episodeId) await drama.projectEpisode(item.episodeId);
            else {
                setSettings(true);
                return;
            }
            setPanel(null);
            setSettings(false);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "无法定位内容，请重新读取");
        }
    };
    const retry = async (scope: DramaRetryScope) => {
        if (preparing || input) return;
        setPreparing(true);
        try {
            await flush();
            const current = await getDrama(summary.project.id);
            setInput({ operation: "retry_failed", target: {}, input: { onlySelected: false, retry: { scope } }, expectedProductionRevision: current.production.revision, dispatchPolicy: "selected_only" });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "无法读取重试条件");
        } finally {
            setPreparing(false);
        }
    };
    const closeSettings = () => {
        if (barrier?.changed()) setLeaveChoice(true);
        else setSettings(false);
    };
    const saveAndClose = async () => {
        setSaving(true);
        try {
            await barrier?.flush();
            setLeaveChoice(false);
            setSettings(false);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败，修改仍保留");
        } finally {
            setSaving(false);
        }
    };
    const tools = (
        <div className="drama-canvas-tools flex items-center gap-1" role="group" aria-label="作品工具">
            <Tooltip title="返回剧本大纲">
                <button type="button" className={canvasToolClass} aria-label="返回剧本大纲" disabled={leaving} aria-busy={leaving} onClick={() => void go(`/projects/${summary.project.id}?view=script`)}>
                    <BookOpen size={17} />
                </button>
            </Tooltip>
            <DramaAttention summary={summary} open={panel === "inbox"} onOpenChange={(open) => setPanel(open ? "inbox" : null)} className={canvasToolClass}>
                <InboxPanel
                    items={summary.inbox}
                    total={summary.inboxCount}
                    failureCount={summary.inboxFailureCount}
                    retryCounts={summary.inboxRetryCounts}
                    releasing={preparing || Boolean(input)}
                    onRetry={(scope) => void retry(scope)}
                    onOpen={(item) => void locate(item)}
                />
            </DramaAttention>
            <Tooltip title="打开 Agent 助手">
                <button type="button" className={canvasToolClass} aria-label="打开 Agent 助手" onClick={() => useGlobalAgentStore.getState().openAgent()}>
                    <Brain size={17} />
                </button>
            </Tooltip>
            <Tooltip title="制作设置">
                <button type="button" className={canvasToolClass} aria-label="制作设置" onClick={() => setSettings(true)}>
                    <Settings size={17} />
                </button>
            </Tooltip>
            <Dropdown
                trigger={["click"]}
                menu={{
                    items: [
                        ...(openCandidates ? [{ key: "candidates", label: "候选与采用", icon: <GitCompareArrows size={16} />, onClick: openCandidates }] : []),
                        {
                            key: "retry",
                            label: "失败重试设置",
                            icon: <RotateCcw size={16} />,
                            onClick: () => {
                                setSection("execution");
                                setSettings(true);
                            },
                        },
                        {
                            key: "studio",
                            label: "在 Studio 打开同一画布",
                            icon: <ArrowUpRight size={16} />,
                            onClick: () =>
                                void flush()
                                    .then(async () => window.location.assign(await siteURL("studio", `/canvas/${canvasId}`)))
                                    .catch((error) => message.error(error.message)),
                        },
                    ],
                }}
            >
                <button type="button" className={canvasToolClass} aria-label="作品工具菜单" title="作品工具">
                    <MoreHorizontal size={17} />
                </button>
            </Dropdown>
        </div>
    );
    return (
        <div className="drama-root drama-studio drama-canvas-workspace">
            <DramaLiveContent summary={summary} view="canvas" />
            <div className="drama-canvas-editor">
                <DramaWorkspaceTools value={tools}>{children}</DramaWorkspaceTools>
            </div>
            <QueueBar projectId={summary.project.id} summary={summary} open={panel === "jobs"} onOpenChange={(open) => setPanel(open ? "jobs" : null)} onJump={(job) => void locate(job)} />
            {input && <ProductionActionPreview projectId={summary.project.id} input={input} onClose={() => setInput(undefined)} onSubmitted={() => void refresh()} />}
            <AppModal
                open={settings}
                onCancel={closeSettings}
                footer={null}
                width="min(1280px, calc(100vw - 48px))"
                flush
                destroyOnHidden
                title="作品制作设置"
                className="drama-canvas-settings"
                styles={{ header: { padding: "var(--space-4) var(--space-5)", margin: 0 } }}
            >
                <div className="drama-root drama-studio">
                    <SettingsPanel
                        projectId={summary.project.id}
                        production={summary.production}
                        novel={(summary.project.sourceType || "novel") === "novel"}
                        episodeCount={summary.episodes.length}
                        awaitingMediaCount={summary.episodes.filter((item) => item.awaitingMedia).length}
                        cast={drama.cast || []}
                        episodes={summary.episodes}
                        onLocate={(target) => {
                            if (target.castId) void locate({ castId: target.castId, segmentIndex: -1 });
                            else if (target.episodeId)
                                void go(`/projects/${summary.project.id}/e/${target.episodeId}?tab=${target.shotId ? "script" : "board"}${target.segmentId ? `&segmentId=${target.segmentId}` : target.shotId ? `&shot=${target.shotId}` : ""}`);
                        }}
                        onChanged={() => void refresh()}
                        onOpenAssets={() => void go(`/projects/${summary.project.id}?view=cast`)}
                        section={section}
                        onSectionChange={setSection}
                    />
                </div>
            </AppModal>
            <AppModal
                open={leaveChoice}
                title="当前设置尚未保存"
                onCancel={() => !saving && setLeaveChoice(false)}
                closable={!saving}
                footer={[
                    <Button
                        key="discard"
                        danger
                        disabled={saving}
                        onClick={() => {
                            if (barrier?.discard()) {
                                setLeaveChoice(false);
                                setSettings(false);
                            }
                        }}
                    >
                        放弃修改并离开
                    </Button>,
                    <Button key="save" type="primary" loading={saving} onClick={() => void saveAndClose()}>
                        保存后离开
                    </Button>,
                ]}
            >
                关闭此窗口可继续编辑。
            </AppModal>
        </div>
    );
}
