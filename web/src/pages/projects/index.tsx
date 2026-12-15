import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp, DramaFeedbackProvider } from "./studio/feedback-center";
import { useDeferredValue, useEffect, useRef, useState, type DragEvent } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Dropdown, Input } from "antd";
import { ArrowUpRight, ClipboardPaste, Clapperboard, ExternalLink, FileUp, MoreHorizontal, Trash2 } from "lucide-react";
import { ListSearchInput } from "@/components/ui/base/list-search-input";
import { agentCommandRef } from "@/lib/agent-page-controls";
import { Link, useNavigate, useSearchParams } from "react-router";
import { AppModal } from "@/components/ui/product/app-modal";

import { CollectionToolbar } from "@/components/layout/collection-toolbar";
import { PaginationBar, WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceNoResultsState } from "@/components/layout/workspace-state";
import { deleteDrama, getDrama, listDramas, type DramaListItem, type DramaStatus } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { WorkspaceCommandRecovery } from "./studio/workspace-command-recovery";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";

import { MediaThumb, STATUS_LABEL } from "./drama-shared";
import { dramaSummaryQuery } from "@/lib/drama/drama-summary-query";
import { useDramaQueryScope } from "@/lib/drama/drama-query-keys";
import { prefetchDramaCreation } from "@/lib/drama/price-queries";
import { preloadWorkspaceRoute } from "@/lib/workspace-route-modules";
import { RelativeTime } from "@/components/ui/product/relative-time";
import "./drama.css";

const PAGE_SIZES = [24, 48, 96];
const STATUS_FILTERS: Array<{ value: DramaStatus | "all"; label: string }> = [
    { value: "all", label: "全部" },
    { value: "running", label: "制作中" },
    { value: "waiting", label: "等待下一步" },
    { value: "completed", label: "已完成" },
    { value: "draft", label: "未开始" },
];
const ACCEPT = ".txt,.md,.markdown,text/plain,text/markdown";

export default function DramaListPage() {
    const scope = useDramaQueryScope();
    return (
        <DramaFeedbackProvider key={scope}>
            <DramaListWorkspace scope={scope} />
        </DramaFeedbackProvider>
    );
}

function DramaListWorkspace({ scope }: { scope: string }) {
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const userId = useUserStore((state) => state.user?.id);
    const workspace = useUserStore((state) => state.workspaceContext);
    const navigate = useNavigate();
    const [searchParams, setSearchParams] = useSearchParams();
    const [pasteOpen, setPasteOpen] = useState(searchParams.get("paste") === "1");
    const [pasteText, setPasteText] = useState("");
    const queryClient = useQueryClient();
    useEffect(() => {
        if (userId && (!platformIdentity || workspace)) prefetchDramaCreation(queryClient, userId, workspace);
    }, [platformIdentity, queryClient, userId, workspace]);
    const { message, modal } = useDramaApp();
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(PAGE_SIZES[0]);
    const [keyword, setKeyword] = useState("");
    const [status, setStatus] = useState<DramaStatus | "all">("all");
    const [dragging, setDragging] = useState(false);
    const fileRef = useRef<HTMLInputElement>(null);
    const search = useDeferredValue(keyword.trim());
    useEffect(() => setPage(1), [search, status, pageSize]);
    useEffect(() => {
        if (searchParams.get("paste") !== "1") return;
        setPasteOpen(true);
        setSearchParams(
            (current) => {
                current.delete("paste");
                return current;
            },
            { replace: true },
        );
    }, [searchParams, setSearchParams]);

    const query = useQuery({
        queryKey: ["dramas", scope, { page, pageSize, search, status }],
        queryFn: ({ signal }) => listDramas({ page, pageSize, q: search || undefined, status: status === "all" ? undefined : status }, signal),
        placeholderData: keepPreviousData,
        refetchInterval: (state) => (state.state.data?.items.some((item) => item.status === "running") ? 8_000 : false),
    });
    const remove = useMutation({
        mutationFn: async ({ projectId, revision }: { projectId: string; revision?: number }) => {
            if (!platformIdentity) return deleteDrama(projectId);
            if (revision === undefined) throw new Error("作品读取版本尚未就绪");
            return submitDramaWorkspaceCommand(projectId, { operation: "project.delete", id: projectId, input: { expectedProductionRevision: revision } });
        },
        onSuccess: () => {
            message.success("作品已删除");
            void queryClient.invalidateQueries({ queryKey: ["dramas"] });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除失败"),
    });
    const data = query.data;
    const counts = data?.statusCounts || {};
    const total = counts.all ?? 0;
    const filtered = Boolean(search || status !== "all");
    const openFile = (file: File) => navigate("/projects/new", { state: { file } });
    const confirmDelete = async (item: DramaListItem) => {
        const session = captureUserSession();
        const assertDeleteScope = () => {
            assertCurrentUserSession(session);
            const current = useUserStore.getState();
            if (JSON.stringify([current.user?.id || "guest", current.workspaceContext?.workspaceId || ""]) !== scope) throw new DOMException("付款空间已切换，请重新打开删除确认", "AbortError");
        };
        let revision: number | undefined;
        try {
            if (platformIdentity) revision = (await getDrama(item.project.id)).production.revision;
            assertDeleteScope();
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "作品读取失败");
            return;
        }
        modal.confirm({
            title: `删除《${item.project.name}》？`,
            content: "小说原文、剧本、分镜与成片记录都会删除。此操作无法撤销。",
            okText: "删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            centered: true,
            onOk: () => {
                assertDeleteScope();
                return remove.mutateAsync({ projectId: item.project.id, revision });
            },
        });
    };
    // 拖入文件与上传框使用同一创建入口，不创建临时作品。
    const dragProps = {
        onDragOver: (event: DragEvent) => {
            if (event.dataTransfer.types.includes("Files")) {
                event.preventDefault();
                setDragging(true);
            }
        },
        onDragLeave: (event: DragEvent) => {
            if (event.currentTarget === event.target) setDragging(false);
        },
        onDrop: (event: DragEvent) => {
            event.preventDefault();
            setDragging(false);
            const file = event.dataTransfer.files?.[0];
            if (file) openFile(file);
        },
    };

    return (
        <WorkspacePage className="studio-collection-page drama-library">
            <div className="drama-root" {...dragProps}>
                <header className="drama-library-heading">
                    <h1>影视项目</h1>
                </header>
                <ScriptUpload onPick={() => fileRef.current?.click()} onPaste={() => setPasteOpen(true)} dragging={dragging} />
                {platformIdentity ? <WorkspaceCommandRecovery projectId="" operations={["project.delete"]} onRecovered={() => void query.refetch()} /> : null}
                <section className="drama-library-projects" aria-labelledby="drama-projects-heading">
                    <header className="drama-library-projects-heading">
                        <h2 id="drama-projects-heading">我的项目</h2>
                        {data ? <span>{total} 个项目</span> : null}
                    </header>
                    {total ? (
                        <CollectionToolbar
                            label="影视项目浏览工具"
                            active={filtered}
                            onReset={() => {
                                setKeyword("");
                                setStatus("all");
                            }}
                        >
                            <ListSearchInput value={keyword} placeholder="搜索作品名" aria-label="搜索作品名" onValueChange={setKeyword} />
                            <div className="drama-library-status" role="radiogroup" aria-label="按状态筛选">
                                {STATUS_FILTERS.map((item) => {
                                    const count = item.value === "all" ? total : counts[item.value] || 0;
                                    if (item.value !== "all" && !count && status !== item.value) return null;
                                    return (
                                        <button key={item.value} type="button" role="radio" aria-checked={status === item.value} className={`drama-library-status-item is-${item.value}`} onClick={() => setStatus(item.value)}>
                                            {item.value !== "all" ? <span className="drama-dot" /> : null}
                                            {item.label}
                                            <b>{count}</b>
                                        </button>
                                    );
                                })}
                            </div>
                        </CollectionToolbar>
                    ) : null}
                    {query.isLoading ? (
                        <DramaContentSkeleton kind="projects" />
                    ) : query.isError && !data ? (
                        <WorkspaceErrorState description="项目列表暂时无法读取。" onRetry={() => void query.refetch()} />
                    ) : data?.items.length ? (
                        <>
                            <div className={`drama-library-grid ${query.isPlaceholderData ? "is-stale" : ""}`}>
                                {data.items.map((item) => (
                                    <DramaCard key={item.project.id} item={item} onDelete={() => confirmDelete(item)} />
                                ))}
                            </div>
                            <PaginationBar
                                current={page}
                                pageSize={pageSize}
                                total={data.total}
                                itemLabel="部"
                                pageSizeOptions={PAGE_SIZES}
                                onChange={(next, size) => {
                                    setPage(next);
                                    setPageSize(size);
                                }}
                            />
                        </>
                    ) : filtered ? (
                        <WorkspaceNoResultsState
                            icon="projects"
                            query={keyword}
                            description="换一个作品名，或清除状态筛选。"
                            onClear={() => {
                                setKeyword("");
                                setStatus("all");
                            }}
                        />
                    ) : (
                        <div className="drama-library-empty">
                            <Clapperboard className="size-6" aria-hidden />
                            <p>暂无项目</p>
                        </div>
                    )}
                </section>
                <input
                    ref={fileRef}
                    type="file"
                    accept={ACCEPT}
                    className="hidden"
                    onChange={(event) => {
                        const file = event.target.files?.[0];
                        if (file) openFile(file);
                        event.target.value = "";
                    }}
                />
                <AppModal
                    open={pasteOpen}
                    title="粘贴剧本"
                    onCancel={() => setPasteOpen(false)}
                    okText="下一步"
                    cancelText="取消"
                    okButtonProps={{ disabled: !pasteText.trim() }}
                    onOk={() => navigate("/projects/new", { state: { prefill: { text: pasteText.trim() } } })}
                    width={720}
                    centered
                >
                    <Input.TextArea aria-label="剧本文本" placeholder="粘贴小说、剧本或分镜正文" value={pasteText} onChange={(event) => setPasteText(event.target.value)} autoSize={{ minRows: 10, maxRows: 18 }} />
                </AppModal>
            </div>
        </WorkspacePage>
    );
}

function ScriptUpload({ onPick, onPaste, dragging }: { onPick: () => void; onPaste: () => void; dragging: boolean }) {
    const preload = () => preloadWorkspaceRoute("/projects/new");
    return (
        <section className={`drama-library-upload${dragging ? " is-over" : ""}`} aria-label="上传剧本" onPointerEnter={preload} onFocus={preload}>
            <button type="button" className="drama-library-upload-target" aria-label="选择剧本文件" onClick={onPick}>
                <FileUp className="drama-library-upload-icon" aria-hidden />
                <span className="drama-library-upload-title">{dragging ? "松开上传剧本" : "上传剧本"}</span>
                <span className="drama-library-upload-formats">TXT / Markdown · 最多 600 万字</span>
            </button>
            <div className="drama-library-upload-actions">
                <Button type="primary" icon={<FileUp className="size-4" />} onClick={onPick}>
                    选择文件
                </Button>
                <Button ref={agentCommandRef("pasteScript")} icon={<ClipboardPaste className="size-4" />} onClick={onPaste}>
                    粘贴文本
                </Button>
            </div>
        </section>
    );
}

function DramaCover({ item }: { item: DramaListItem }) {
    const covers = (item.coverResourceIds?.length ? item.coverResourceIds : item.coverResourceId ? [item.coverResourceId] : []).slice(0, 4);
    if (!covers.length) {
        return (
            <div className="drama-library-cover is-empty">
                <span className="drama-library-glyph">{item.project.name.slice(0, 1)}</span>
                <Clapperboard className="drama-library-empty-icon" />
            </div>
        );
    }
    return (
        <div className={`drama-library-cover is-${covers.length}`}>
            {covers.map((id) => (
                <span key={id}>
                    <MediaThumb resourceId={id} alt="" />
                </span>
            ))}
        </div>
    );
}

function DramaCard({ item, onDelete }: { item: DramaListItem; onDelete: () => void }) {
    const queryClient = useQueryClient();
    const slots = Math.min(20, item.episodeCount);
    const needsAction = Boolean(item.pauseReason && item.pauseReason !== "local_edit");
    // 有创建表单的草稿回到原表单，其余打开作品总览。
    const href = item.hasDraftForm ? `/projects/new?draft=${encodeURIComponent(item.project.id)}` : `/projects/${item.project.id}`;
    const preload = () => {
        preloadWorkspaceRoute(href);
        if (!item.hasDraftForm) void queryClient.prefetchQuery(dramaSummaryQuery(item.project.id));
    };
    const stage = item.episodeCount ? `${item.doneCount}/${item.episodeCount} 集成片` : item.status === "running" ? "正在改编小说" : item.status === "draft" ? "尚未开始" : "等待分集";
    return (
        <article className={`drama-library-card is-${item.status}`}>
            <Link to={href} viewTransition onPointerEnter={preload} onFocus={preload} onPointerDown={preload} className="drama-library-open" aria-label={`打开《${item.project.name}》，${stage}`}>
                <DramaCover item={item} />
                <span className={`drama-chip drama-library-badge is-${needsAction ? "waiting" : item.status}`}>
                    <span className="drama-dot" />
                    {needsAction ? "需要处理" : STATUS_LABEL[item.status]}
                </span>
                <div className="drama-library-body">
                    <h3 title={item.project.name}>{item.project.name}</h3>
                    <div className="drama-library-meta">
                        <span>影视</span>
                        {item.styleName ? <span>{item.styleName}</span> : null}
                        <span>{item.aspectRatio}</span>
                        <RelativeTime value={item.updatedAt || item.project.updatedAt} />
                    </div>
                    <div className="drama-library-progress">
                        <span className="drama-library-progress-text">
                            <b>{stage}</b>
                        </span>
                        {slots > 0 && (
                            <span className="drama-library-segments" aria-hidden>
                                {Array.from({ length: slots }, (_, index) => (
                                    <span key={index}>
                                        <i style={{ transform: `scaleX(${Math.min(1, Math.max(0, (item.doneCount * slots) / item.episodeCount - index))})` }} />
                                    </span>
                                ))}
                            </span>
                        )}
                    </div>
                    {needsAction ? (
                        <p className="drama-library-alert" title={item.pauseReason}>
                            {item.pauseReason}
                        </p>
                    ) : null}
                    <span className="drama-library-entry">
                        {item.hasDraftForm ? "继续编辑草稿" : "打开作品"}
                        <ArrowUpRight className="size-3.5" />
                    </span>
                </div>
            </Link>
            <div className="drama-library-menu">
                <Dropdown
                    trigger={["click"]}
                    placement="bottomRight"
                    menu={{
                        items: [
                            {
                                key: "open",
                                icon: <ExternalLink className="size-3.5" />,
                                label: (
                                    <Link to={href} viewTransition onPointerEnter={preload} onFocus={preload} onPointerDown={preload}>
                                        {item.hasDraftForm ? "继续编辑草稿" : "打开作品"}
                                    </Link>
                                ),
                            },
                            { type: "divider" },
                            { key: "delete", danger: true, icon: <Trash2 className="size-3.5" />, label: "删除作品", onClick: onDelete },
                        ],
                    }}
                >
                    <button type="button" className="product-icon-button" aria-label={`${item.project.name} 更多操作`}>
                        <MoreHorizontal />
                    </button>
                </Dropdown>
            </div>
        </article>
    );
}
