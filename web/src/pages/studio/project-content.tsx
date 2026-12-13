import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Button, Input, Tag } from "antd";
import { FileText, PencilLine, Plus } from "lucide-react";
import { Link } from "react-router";

import { WorkspaceState } from "@/components/layout/workspace-state";
import { AppModal } from "@/components/ui/product/app-modal";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { createProjectUnit, getProjectUnit, updateProjectUnit } from "@/services/api/projects";
import type { WorkspaceProjectDetail } from "@/services/api/workspace-projects";
import { projectCanvasPath, workspaceProjectScope } from "./project-presentation";

type ContentDraft = { id?: string; title: string; sourceText: string };

export function ProjectContent({ detail, editable, onChanged, scope }: { detail: WorkspaceProjectDetail; editable: boolean; onChanged: () => Promise<void>; scope: string }) {
    const [draft, setDraft] = useState<ContentDraft | null>(null);
    const [loadingId, setLoadingId] = useState("");
    const [readError, setReadError] = useState("");
    const save = useMutation({
        mutationFn: async (value: ContentDraft) => {
            const session = captureUserSession();
            assertCurrentUserSession(session);
            if (scope !== workspaceProjectScope()) throw new DOMException("项目空间已切换", "AbortError");
            const result = value.id
                ? await updateProjectUnit(detail.project.id, value.id, { title: value.title.trim(), sourceText: value.sourceText })
                : await createProjectUnit(detail.project.id, { kind: "chapter", title: value.title.trim(), sourceText: value.sourceText });
            assertCurrentUserSession(session);
            return result;
        },
        onSuccess: async () => {
            if (scope !== workspaceProjectScope()) return;
            setDraft(null);
            await onChanged();
        },
    });
    const openContent = async (unitId: string) => {
        const session = captureUserSession();
        setLoadingId(unitId);
        setReadError("");
        save.reset();
        try {
            const { unit } = await getProjectUnit(detail.project.id, unitId);
            assertCurrentUserSession(session);
            if (scope === workspaceProjectScope()) setDraft({ id: unit.id, title: unit.title, sourceText: unit.sourceText });
        } catch (error) {
            if (scope === workspaceProjectScope()) setReadError(error instanceof Error ? error.message : "无法读取内容");
        } finally {
            setLoadingId("");
        }
    };
    const beginCreate = () => {
        save.reset();
        setDraft({ title: "", sourceText: "" });
    };
    const saveDraft = () => {
        if (draft?.title.trim() && !save.isPending) save.mutate(draft);
    };
    const titles = new Map(detail.content.map((unit) => [unit.id, unit.title]));

    return (
        <section aria-label="项目内容">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                <p className="text-sm text-muted-foreground">保存项目的文本内容，已有章节与分集保持原有组织。</p>
                {editable ? (
                    <Button icon={<Plus className="size-4" />} onClick={beginCreate}>
                        添加内容
                    </Button>
                ) : null}
            </div>
            {readError ? (
                <p role="alert" className="mb-3 text-sm text-destructive">
                    {readError}
                </p>
            ) : null}
            {detail.content.length ? (
                <ul className="divide-y divide-border rounded-[var(--r-lg)] border border-border bg-surface">
                    {detail.content.map((unit) => {
                        const linkedCanvasIds = [...new Set(detail.canvasUnitLinks.filter((link) => link.unitId === unit.id).map((link) => link.canvasId))];
                        return (
                            <li key={unit.id} className="flex flex-wrap items-center gap-3 p-4" data-content-id={unit.id}>
                                <FileText className="size-5 shrink-0 text-muted-foreground" aria-hidden />
                                <div className="min-w-0 flex-1">
                                    {unit.parentId && titles.has(unit.parentId) ? <p className="mb-1 truncate text-xs text-muted-foreground">{titles.get(unit.parentId)}</p> : null}
                                    <h2 className="truncate font-medium" title={unit.title}>
                                        {unit.title}
                                    </h2>
                                    <p className="mt-1 text-xs text-muted-foreground">{unit.wordCount.toLocaleString()} 字</p>
                                </div>
                                <Tag>{unit.kind === "episode" ? "分集" : unit.kind === "chapter" ? "文本" : unit.kind}</Tag>
                                {linkedCanvasIds.map((canvasId) => (
                                    <Link key={canvasId} className="text-sm text-muted-foreground hover:text-foreground hover:underline" to={projectCanvasPath(detail.project, canvasId)}>
                                        查看关联画布
                                    </Link>
                                ))}
                                {editable ? (
                                    <Button
                                        type="text"
                                        icon={<PencilLine className="size-4" />}
                                        loading={loadingId === unit.id}
                                        disabled={Boolean(loadingId) && loadingId !== unit.id}
                                        onClick={() => void openContent(unit.id)}
                                        aria-label={`编辑${unit.title}`}
                                    >
                                        编辑
                                    </Button>
                                ) : null}
                            </li>
                        );
                    })}
                </ul>
            ) : (
                <WorkspaceState compact title="还没有项目内容" description={editable ? "添加创作说明、文本草稿或参考文案，在项目中持续整理。" : "项目已有的章节和分集会显示在这里。"} />
            )}
            <AppModal
                open={Boolean(draft)}
                title={draft?.id ? "编辑内容" : "添加内容"}
                okText="保存内容"
                cancelText="取消"
                width={720}
                confirmLoading={save.isPending}
                okButtonProps={{ disabled: !draft?.title.trim() }}
                onOk={saveDraft}
                onCancel={() => {
                    if (!save.isPending) setDraft(null);
                }}
            >
                <div className="flex flex-col gap-4 py-3">
                    <label className="flex flex-col gap-2">
                        <span>标题</span>
                        <Input autoFocus aria-label="内容标题" value={draft?.title || ""} maxLength={120} onChange={(event) => setDraft((current) => current && { ...current, title: event.target.value })} />
                    </label>
                    <label className="flex flex-col gap-2">
                        <span>正文</span>
                        <Input.TextArea aria-label="内容正文" value={draft?.sourceText || ""} autoSize={{ minRows: 8, maxRows: 18 }} onChange={(event) => setDraft((current) => current && { ...current, sourceText: event.target.value })} />
                    </label>
                </div>
                {save.error ? (
                    <p role="alert" className="text-sm text-destructive">
                        {save.error.message}
                    </p>
                ) : null}
            </AppModal>
        </section>
    );
}
