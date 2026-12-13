import { useDramaApp } from "./feedback-center";
import { useEffect, useRef, useState, type DragEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Input } from "antd";
import { AlertTriangle, FileUp, X } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { decodeNovelText } from "@/lib/canvas/canvas-document";
import { EPISODE_SOURCE_CHARS, sourceChars } from "@/lib/drama/novel-parse";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { addDramaEpisode, getDramaChapter, updateDramaChapter, updateDramaEpisode, type DramaChapterRef, type DramaSourceFormat } from "@/services/api/drama";

import { formatCount, SOURCE_FORMAT_LABEL, SourceFormatPicker } from "../drama-shared";
import { useDramaEditParticipant } from "./edit-guard";
import { useUserStore } from "@/stores/use-user-store";
import { submitDramaEdit, requireCurrentEditResult } from "@/services/drama-edit-command";
import { submitDramaWorkspaceCommand } from "@/services/drama-workspace-command";
import { WorkspaceCommandRecovery } from "./workspace-command-recovery";
import { useDramaLocalEdit } from "./local-edit-draft";

// 逐集制作：在作品末尾追加一集、插到某一集前后，或修改某一集的原文与素材类型。原文修改后需要重新改编才会重写剧本。

const MAX_FILE_BYTES = 2 * 1024 * 1024;
const TEXT_FILE = /\.(txt|md|markdown|csv|tsv)$/i;

function useTextFile(onText: (text: string, fileName: string) => void) {
    const { message } = useDramaApp();
    const inputRef = useRef<HTMLInputElement>(null);
    const read = async (file: File) => {
        if (!TEXT_FILE.test(file.name)) {
            message.warning("支持 TXT、Markdown、CSV、TSV 文本文件");
            return;
        }
        if (file.size > MAX_FILE_BYTES) {
            message.warning("单集文件不超过 2MB");
            return;
        }
        onText(decodeNovelText(await file.arrayBuffer()), file.name);
    };
    const input = (
        <input
            ref={inputRef}
            type="file"
            accept=".txt,.md,.markdown,.csv,.tsv,text/plain,text/markdown"
            className="hidden"
            onChange={(event) => {
                const file = event.target.files?.[0];
                event.target.value = "";
                if (file) void read(file);
            }}
        />
    );
    return { input, open: () => inputRef.current?.click(), read };
}

function CharCounter({ chars, limit }: { chars: number; limit: number }) {
    const over = chars > limit;
    return (
        <span className={`drama-composer-count ${over ? "is-over" : ""}`}>
            {formatCount(chars)} / {formatCount(limit)} 字{over ? " · 超出部分会丢台词，请拆成多集" : ""}
        </span>
    );
}

/** 原文编辑弹窗外壳：左栏放标题、素材类型和格式说明，右侧整块是原文编辑区，可直接拖入文件。 */
function SourceComposer({
    open,
    title,
    subtitle,
    format,
    onFormat,
    formatEditable = true,
    side,
    text,
    onText,
    loading,
    notice,
    footer,
    onClose,
}: {
    open: boolean;
    title: string;
    subtitle: string;
    format: DramaSourceFormat;
    onFormat: (format: DramaSourceFormat) => void;
    formatEditable?: boolean;
    side?: ReactNode;
    text: string;
    onText: (text: string, fileName?: string) => void;
    loading?: boolean;
    notice?: ReactNode;
    footer: ReactNode;
    onClose: () => void;
}) {
    const [dragOver, setDragOver] = useState(false);
    const file = useTextFile(onText);
    const onDrop = (event: DragEvent<HTMLElement>) => {
        event.preventDefault();
        setDragOver(false);
        const dropped = event.dataTransfer.files?.[0];
        if (dropped) void file.read(dropped);
    };
    return (
        <AppModal open={open} onCancel={onClose} footer={null} title={null} closable={false} flush centered width="min(1120px, calc(100vw - 48px))" rootClassName="drama-root" aria-label={title}>
            <div className="drama-composer">
                <header className="drama-composer-head">
                    <div className="min-w-0">
                        <strong>{title}</strong>
                        <span>{subtitle}</span>
                    </div>
                    <Button type="text" icon={<X className="size-4" />} aria-label="关闭" onClick={onClose} />
                </header>
                <div className="drama-composer-body">
                    <aside className="drama-composer-side thin-scrollbar">
                        {side}
                        <div className="drama-composer-field">
                            <span className="drama-composer-label">素材类型</span>
                            {formatEditable ? <SourceFormatPicker value={format} onChange={onFormat} /> : <span>{SOURCE_FORMAT_LABEL[format].title}</span>}
                        </div>
                        <div className="drama-composer-guide">
                            <span className="drama-composer-label">{SOURCE_FORMAT_LABEL[format].title}怎么写</span>
                            <ul>
                                {SOURCE_FORMAT_LABEL[format].guide.map((line) => (
                                    <li key={line}>{line}</li>
                                ))}
                            </ul>
                        </div>
                        <Button block icon={<FileUp className="size-4" />} onClick={file.open}>
                            从文件导入
                        </Button>
                        {file.input}
                    </aside>
                    <section
                        className={`drama-composer-editor ${dragOver ? "is-over" : ""}`}
                        onDragOver={(event) => {
                            event.preventDefault();
                            setDragOver(true);
                        }}
                        onDragLeave={() => setDragOver(false)}
                        onDrop={onDrop}
                    >
                        {notice}
                        <Input.TextArea
                            className="drama-composer-text thin-scrollbar"
                            value={loading ? "" : text}
                            disabled={loading}
                            placeholder={loading ? "正在读取原文…" : `${SOURCE_FORMAT_LABEL[format].placeholder}\n\n也可以把 TXT / Markdown 文件拖到这里。`}
                            aria-label="本集原文"
                            onChange={(event) => onText(event.target.value)}
                        />
                    </section>
                </div>
                <footer className="drama-composer-foot">{footer}</footer>
            </div>
        </AppModal>
    );
}

/** 插入位置：放到锚点集之前或之后，新集取得的集号就是 nextNumber，后续各集顺延。 */
export type EpisodePlacement = { anchorId: string; anchorNumber: number; anchorRevision?: number; position: "before" | "after" };

export function AddEpisodeModal({
    open,
    projectId,
    productionRevision,
    nextNumber,
    placement,
    defaultFormat,
    blockedReason,
    onClose,
    onAdded,
}: {
    open: boolean;
    projectId: string;
    productionRevision?: number;
    nextNumber: number;
    /** 不传时追加到末尾。 */
    placement?: EpisodePlacement;
    defaultFormat: DramaSourceFormat;
    blockedReason?: string;
    onClose: () => void;
    onAdded: (episodeId: string) => void;
}) {
    const { message } = useDramaApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const [readRevision, setReadRevision] = useState(productionRevision);
    const [anchorRevision, setAnchorRevision] = useState(placement?.anchorRevision);
    const [title, setTitle] = useState("");
    const [format, setFormat] = useState<DramaSourceFormat>(defaultFormat);
    const [text, setText] = useState("");
    useEffect(() => {
        if (!open) return;
        setTitle("");
        setText("");
        setFormat(defaultFormat);
        setReadRevision(productionRevision);
        setAnchorRevision(placement?.anchorRevision);
    }, [defaultFormat, open]);
    const chars = sourceChars(text);
    const localValue = { title, text, format, readRevision, anchorRevision };
    const localDraft = useDramaLocalEdit(
        open ? projectId : "",
        `new-episode:${placement?.anchorId || "end"}:${placement?.position || "after"}`,
        { title: "", text: "", format: defaultFormat, readRevision, anchorRevision },
        localValue,
        Boolean(title || text),
        (saved) => {
            if (typeof saved.value.title !== "string" || typeof saved.value.text !== "string" || !["script", "novel", "storyboard"].includes(saved.value.format)) throw new Error("invalid source draft");
            setTitle(saved.value.title);
            setText(saved.value.text);
            setFormat(saved.value.format);
            setReadRevision(saved.value.readRevision);
            setAnchorRevision(saved.value.anchorRevision);
        },
    );
    const closeLocal = () => {
        void (title || text ? localDraft.preserve() : Promise.resolve()).then(onClose).catch((reason) => message.error(reason instanceof Error ? reason.message : "本机保存失败"));
    };
    const add = useMutation({
        mutationFn: async () => {
            const input = {
                title: title.trim(),
                text,
                sourceFormat: format,
                ...(placement ? { anchorEpisodeId: placement.anchorId, position: placement.position, anchorEpisodeRevision: anchorRevision } : {}),
                expectedProductionRevision: readRevision,
            };
            if (!platformIdentity) return (await addDramaEpisode(projectId, input)).episode.id;
            if (readRevision === undefined || (placement && anchorRevision === undefined)) throw new Error("分集内容尚未加载完成，请重新打开新增分集");
            const result = await submitDramaWorkspaceCommand(projectId, { operation: "episode.create", id: projectId, input });
            if (!result.objectId) throw new Error("分集已添加，暂时无法读取列表，请刷新查看");
            return result.objectId;
        },
        onSuccess: (id) => {
            void localDraft.clear().catch(() => {});
            message.success(`已${placement ? "插入" : "添加"}分集，开始${format === "novel" ? "改编" : "拆镜"}`);
            onAdded(id);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : placement ? "插入失败" : "添加失败"),
    });
    return (
        <SourceComposer
            open={open}
            title={placement ? `在第 ${placement.anchorNumber} 集${placement.position === "before" ? "前" : "后"}插入一集` : `添加第 ${nextNumber} 集`}
            subtitle={placement ? `新的一集成为第 ${nextNumber} 集，后面各集集号顺延；已做好的集内容不受影响` : "一次只放这一集的内容，前面已做好的集不会受影响"}
            format={format}
            onFormat={setFormat}
            text={text}
            onText={(value, fileName) => {
                setText(value);
                if (fileName && !title) setTitle(fileName.replace(/\.[^.]+$/, "").slice(0, 60));
            }}
            onClose={closeLocal}
            side={
                <label className="drama-composer-field">
                    <span className="drama-composer-label">集标题</span>
                    <Input value={title} maxLength={60} placeholder={`留空为“第 ${nextNumber} 集”`} aria-label="集标题" onChange={(event) => setTitle(event.target.value)} />
                </label>
            }
            notice={
                <>
                    {localDraft.notice}
                    {platformIdentity ? (
                        <WorkspaceCommandRecovery
                            projectId={projectId}
                            operations={["episode.create"]}
                            onRecovered={(result) => {
                                if ("objectId" in result) onAdded(result.objectId);
                            }}
                        />
                    ) : null}
                    {blockedReason ? (
                        <div className="drama-composer-notice">
                            <AlertTriangle className="size-4 shrink-0" />
                            {blockedReason}
                        </div>
                    ) : null}
                </>
            }
            footer={
                <>
                    <CharCounter chars={chars} limit={EPISODE_SOURCE_CHARS} />
                    <span className="flex-1" />
                    <Button onClick={closeLocal}>取消</Button>
                    <Button type="primary" loading={add.isPending} disabled={Boolean(blockedReason) || !chars || chars > EPISODE_SOURCE_CHARS} onClick={() => add.mutate()}>
                        {format === "storyboard" ? "导入这一集" : placement ? "插入并开始拆镜" : "添加并开始拆镜"}
                    </Button>
                </>
            }
        />
    );
}

export function SourceEditModal({
    open,
    projectId,
    episodeId,
    episodeFormat,
    episodeRevision,
    chapter,
    onClose,
    onSaved,
}: {
    open: boolean;
    projectId: string;
    episodeId: string;
    episodeFormat: DramaSourceFormat;
    episodeRevision?: number;
    chapter?: DramaChapterRef;
    onClose: () => void;
    onSaved: (rescript: boolean) => void;
}) {
    const { message } = useDramaApp();
    const queryClient = useQueryClient();
    const queryKey = dramaKeys.resource(projectId, "chapter", chapter?.id || "");
    const query = useQuery({ queryKey, queryFn: ({ signal }) => getDramaChapter(projectId, chapter!.id, signal), enabled: open && Boolean(chapter), staleTime: 300_000 });
    const original = query.data?.chapter.sourceText || "";
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const initialized = useRef("");
    const baselineRevision = useRef<number | undefined>(undefined);
    const baselineEpisodeRevision = useRef(episodeRevision);
    const [text, setText] = useState("");
    const [format, setFormat] = useState<DramaSourceFormat>(episodeFormat);
    const savedText = useRef<string | null>(null);
    const [partialSave, setPartialSave] = useState("");
    useEffect(() => {
        if (!open) {
            initialized.current = "";
            return;
        }
        if (!query.data || initialized.current === chapter?.id) return;
        initialized.current = chapter?.id || "";
        baselineRevision.current = query.data.chapter.revision;
        baselineEpisodeRevision.current = episodeRevision;
        setText(original);
        setFormat(episodeFormat);
        savedText.current = null;
        setPartialSave("");
    }, [chapter?.id, episodeFormat, episodeRevision, open, original, query.data]);
    const limit = Math.max(EPISODE_SOURCE_CHARS, sourceChars(original));
    const chars = sourceChars(text);
    const changed = text !== original || format !== episodeFormat;
    const sourceValue = { text, format, chapterRevision: baselineRevision.current, episodeRevision: baselineEpisodeRevision.current, savedText: savedText.current };
    const localDraft = useDramaLocalEdit(open && initialized.current ? projectId : "", `source:${chapter?.id || ""}:${episodeId}`, { ...sourceValue, text: original, format: episodeFormat }, sourceValue, changed, (saved) => {
        if (typeof saved.value.text !== "string" || !["script", "novel", "storyboard"].includes(saved.value.format)) throw new Error("invalid source draft");
        baselineRevision.current = saved.value.chapterRevision;
        baselineEpisodeRevision.current = saved.value.episodeRevision;
        savedText.current = saved.value.savedText;
        setText(saved.value.text);
        setFormat(saved.value.format);
        setPartialSave(saved.value.savedText ? "上次原文已保存，请核对素材类型" : "");
    });
    const closeLocal = () => {
        if (save.isPending) return;
        void (changed ? localDraft.preserve() : Promise.resolve()).then(onClose).catch((reason) => message.error(reason instanceof Error ? reason.message : "本机保存失败"));
    };
    const save = useMutation({
        mutationFn: async () => {
            if (chapter && text !== original && text !== savedText.current) {
                const input = { text, expectedRevision: baselineRevision.current };
                const result = platformIdentity ? requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "chapter.edit", id: chapter.id, input })) : await updateDramaChapter(projectId, chapter.id, input);
                if (!result.chapter) throw new Error("原文保存已受理，回读尚未完成");
                baselineRevision.current = result.chapter.revision;
                savedText.current = text;
                setPartialSave("原文已保存；正在保存素材类型");
            }
            if (episodeId && format !== episodeFormat) {
                const input = { sourceFormat: format, expectedRevision: baselineEpisodeRevision.current };
                if (platformIdentity) requireCurrentEditResult(await submitDramaEdit(projectId, { operation: "episode.edit", id: episodeId, input }));
                else await updateDramaEpisode(projectId, episodeId, input);
            }
        },
        onSuccess: () => {
            void localDraft.clear().catch(() => {});
            void queryClient.invalidateQueries({ queryKey });
            message.success("原文已保存，已有分镜保持不变");
            onSaved(false);
        },
        onError: (error) => {
            const detail = error instanceof Error ? error.message : "保存失败";
            if (savedText.current !== null) setPartialSave(`原文已保存，素材类型尚未保存：${detail}`);
            message.error(detail);
        },
    });
    useDramaEditParticipant(`source:${projectId}:${chapter?.id || ""}`, {
        changed: () => open && (changed || save.isPending),
        save: async () => {
            if (save.isPending) throw new Error("原文正在保存，请稍后再离开");
            if (!chars || chars > limit) throw new Error("请先修正原文字数");
            if (changed) await save.mutateAsync();
        },
        discard: () => {
            setText(original);
            setFormat(episodeFormat);
            void localDraft.clear().catch(() => {});
        },
        preserve: localDraft.preserve,
    });
    return (
        <SourceComposer
            open={open}
            title={chapter ? `编辑原文 · ${chapter.title}` : "编辑原文"}
            subtitle="改的是这一章的原文；已写好的剧本保持不变，重新改编后才按新原文重写"
            format={format}
            formatEditable={Boolean(episodeId)}
            onFormat={setFormat}
            text={text}
            onText={(value) => setText(value)}
            loading={query.isLoading}
            onClose={closeLocal}
            notice={
                <>
                    {localDraft.notice}
                    {partialSave ? <p role="status">{partialSave}</p> : null}
                </>
            }
            footer={
                <>
                    <CharCounter chars={chars} limit={limit} />
                    <span className="flex-1" />
                    <Button disabled={save.isPending} onClick={closeLocal}>
                        取消
                    </Button>
                    <Button type="primary" loading={save.isPending} disabled={!changed || !chars || chars > limit || query.isLoading} onClick={() => save.mutate()}>
                        保存原文
                    </Button>
                </>
            }
        />
    );
}
