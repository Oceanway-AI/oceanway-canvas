import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useDramaApp } from "./feedback-center";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "antd";

import { AppModal } from "@/components/ui/product/app-modal";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { dramaChoiceKey } from "@/lib/drama/model-choice";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { getDramaEpisode, rewriteDramaEpisode, type DramaEpisodeRow, type DramaRewriteStep, type DramaSettings, type RewriteDramaEpisodeInput } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { DramaModelPicker } from "../drama-model-picker";
import { PromptSkillField } from "../prompt-skill";
import { useDramaTextCommand } from "./text-command";
import { useUserStore } from "@/stores/use-user-store";

export type EpisodeRewriteTarget = { episode: DramaEpisodeRow; scope: RewriteDramaEpisodeInput["scope"] };

function defaultStep(settings: DramaSettings, step: "script" | "prompt"): DramaRewriteStep {
    const override = settings.models[step === "script" ? "scriptText" : "promptText"];
    return { model: override && dramaChoiceKey(override) ? override : settings.models.text, skill: settings[step === "script" ? "scriptSkill" : "promptSkill"] };
}

function RewriteStepFields({ step, value, onChange, disabled }: { step: "script" | "prompt"; value: DramaRewriteStep; onChange: (value: DramaRewriteStep) => void; disabled: boolean }) {
    const canUseSkills = useSkillLibraryAccess();
    return (
        <fieldset className="min-w-0 rounded-[var(--radius-md)] border border-border px-3 pb-3" disabled={disabled}>
            <legend className="px-1 text-sm font-medium">{step === "script" ? "分镜拆分" : "视频提示词"}</legend>
            <div className="grid gap-3 sm:grid-cols-2">
                <div className="drama-step-field">
                    <span className="drama-step-caption">文本模型</span>
                    <DramaModelPicker capability="text" size="sm" value={value.model} onChange={(model) => onChange({ ...value, model })} />
                </div>
                <div className="drama-step-field">
                    <span className="drama-step-caption">写作技能</span>
                    {canUseSkills ? <PromptSkillField compact step={step} value={value.skill || undefined} onChange={(skill) => onChange({ ...value, skill })} /> : <span className="drama-step-note">内置规则</span>}
                </div>
            </div>
        </fieldset>
    );
}

export function EpisodeRewriteModal({
    projectId,
    target,
    settings,
    productionRevision,
    onClose,
    onQueued,
}: {
    projectId: string;
    target: EpisodeRewriteTarget;
    settings: DramaSettings;
    productionRevision?: number;
    onClose: () => void;
    onQueued: () => void;
}) {
    const { episode, scope } = target;
    const full = scope === "storyboard_and_prompts";
    const { message } = useDramaApp();
    const queryClient = useQueryClient();
    const canUseSkills = useSkillLibraryAccess();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const [readVersion] = useState({ production: productionRevision, episode: episode.revision });
    const [script, setScript] = useState(() => defaultStep(settings, "script"));
    const [prompt, setPrompt] = useState(() => defaultStep(settings, "prompt"));
    const baseInput = { revision: readVersion.episode, prompt: { model: prompt.model, skill: canUseSkills && prompt.skill ? prompt.skill : null } };
    const rewriteInput: RewriteDramaEpisodeInput = scope === "prompts" ? { ...baseInput, scope } : { ...baseInput, scope, script: { model: script.model, skill: canUseSkills && script.skill ? script.skill : null } };
    const detail = useQuery({ queryKey: dramaKeys.episode(projectId, episode.id), queryFn: ({ signal }) => getDramaEpisode(projectId, episode.id, signal) });
    const assetsReady = episode.assetReadiness?.ready !== false && detail.data?.assetReadiness?.ready === true;
    const textCommand = useDramaTextCommand(
        projectId,
        `rewrite:${episode.id}`,
        () => {
            void queryClient.invalidateQueries({ queryKey: dramaKeys.episode(projectId, episode.id) });
            onQueued();
        },
        platformIdentity && assetsReady && readVersion.production !== undefined ? { operation: "episode.rewrite", episodeId: episode.id, input: { ...rewriteInput, expectedProductionRevision: readVersion.production } } : null,
    );
    const rewrite = useMutation({
        mutationFn: async (input: RewriteDramaEpisodeInput) => {
            if (platformIdentity) {
                if (readVersion.production === undefined) throw new Error("作品版本尚未就绪");
                return textCommand.submit({ operation: "episode.rewrite", episodeId: episode.id, input: { ...input, expectedProductionRevision: readVersion.production } });
            }
            return rewriteDramaEpisode(projectId, episode.id, input);
        },
        onSuccess: (next) => {
            if ("episode" in next) queryClient.setQueryData(dramaKeys.episode(projectId, episode.id), next);
            message.success(`已提交第 ${episode.number} 集${full ? "分镜与视频提示词" : "视频提示词"}重写`);
            onQueued();
        },
        onError: (error) => {
            if (error instanceof ApiError && error.status === 409) void detail.refetch();
        },
    });
    const source = detail.data;
    const count = source?.segments.length ?? 0;
    const canSubmit = Boolean(
        assetsReady &&
        source &&
        !detail.isError &&
        !detail.isFetching &&
        !rewrite.isPending &&
        !textCommand.pending &&
        (!platformIdentity || (textCommand.ready && textCommand.previewReady && textCommand.supports("episode.rewrite"))) &&
        dramaChoiceKey(prompt.model) &&
        (full ? dramaChoiceKey(script.model) : count > 0),
    );
    const error = rewrite.error || detail.error;
    return (
        <AppModal
            open
            centered
            width={640}
            rootClassName="drama-root"
            title={full ? "重做分镜及视频提示词" : "仅重写本集视频提示词"}
            okText="确认重写"
            cancelText="取消"
            confirmLoading={rewrite.isPending}
            okButtonProps={{ disabled: !canSubmit }}
            cancelButtonProps={{ disabled: rewrite.isPending }}
            closable={!rewrite.isPending}
            onCancel={() => {
                if (!rewrite.isPending) onClose();
            }}
            onOk={() => {
                if (!canSubmit || !source) return;
                rewrite.mutate(rewriteInput);
            }}
        >
            <div className="flex flex-col gap-3 text-sm">
                {textCommand.notice}
                {platformIdentity && !textCommand.supports("episode.rewrite") ? <p role="status">暂时无法重写本集，请稍后重试</p> : null}
                <strong>
                    第 {episode.number} 集 · {episode.title}
                </strong>
                {source && !assetsReady ? <p role="status">重写前请先在本集必备清单中补齐素材。已有镜头与手写稿仍可编辑。</p> : null}
                {source ? (
                    <p className="text-muted-foreground">
                        {full ? `当前 ${source.shots.length} 镜、${count} 段。新分镜成功后会替换本集镜头、剧情段及段内编辑，再按新分段撰写提示词。` : `保留分镜与手写稿，为 ${count} 段分别重写 AI 版提示词。已有段视频保留供对照。`}
                    </p>
                ) : detail.isPending ? (
                    <DramaContentSkeleton kind="storyboard" />
                ) : null}
                {source?.segments.some((segment) => segment.videoStatus === "queued") ? <p className="text-muted-foreground">提交重写会撤出本集尚未派发的旧视频任务。已派发的任务请等其结束后再提交。</p> : null}
                <p className="text-muted-foreground">模型和技能仅用于本集这次重写。新稿会同步到制作台与画布；分步制作时可继续生成视频，自动制作按原范围接续。</p>
                {full ? <RewriteStepFields step="script" value={script} onChange={setScript} disabled={rewrite.isPending} /> : null}
                <RewriteStepFields step="prompt" value={prompt} onChange={setPrompt} disabled={rewrite.isPending} />
                {source && !full && !count ? <p role="status">本集还没有分段，请先生成分镜。</p> : null}
                {error ? (
                    <p className="text-destructive" role="alert">
                        {error.message}
                    </p>
                ) : null}
                {detail.isError ? (
                    <Button size="small" className="self-start" loading={detail.isFetching} onClick={() => void detail.refetch()}>
                        重新读取本集
                    </Button>
                ) : null}
            </div>
        </AppModal>
    );
}
