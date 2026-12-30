import type { RecreationBuildStep, RecreationRun } from "@/services/api/viral-recreations";

const completeStates = new Set(["complete", "completed", "succeeded"]);
const activeStates = new Set(["running", "processing", "executing", "submitted"]);

function stepKind(step: RecreationBuildStep) {
    const operation = step.producer.split("#").at(-1) ?? "";
    if (step.model || (/^request-/.test(operation) && /generation|studio|gpt-image|seedance|fishaudio/i.test(step.producer))) {
        return /video|seedance/i.test(step.producer) ? "生成视频片段" : /audio|speech/i.test(step.producer) ? "生成音频" : "生成参考图";
    }
    if (operation === "request-frame-extraction") return "提取关键帧";
    if (operation === "request-media-transform") return "处理参考片段";
    if (operation === "request-media-normalization") return "整理视频规格";
    if (operation === "request-visual") return "合成画面";
    if (operation === "request-audio-render") return "合成声音";
    if (operation === "request-media-mux") return "保存合成视频";
    return step.error ? "处理制作素材" : undefined;
}

export function productionSteps(run: Pick<RecreationRun, "builds">) {
    const counts = new Map<string, number>();
    return (run.builds ?? []).flatMap((build) => {
        const byId = new Map(build.steps.map((step) => [step.id, step]));
        const visited = new Set<string>();
        const ordered: RecreationBuildStep[] = [];
        const visit = (step: RecreationBuildStep) => {
            if (visited.has(step.id)) return;
            visited.add(step.id);
            for (const dependency of step.dependsOn) {
                const previous = byId.get(dependency);
                if (previous) visit(previous);
            }
            ordered.push(step);
        };
        build.steps.forEach(visit);
        return ordered.flatMap((step) => {
            const kind = stepKind(step);
            if (!kind) return [];
            const number = (counts.get(kind) ?? 0) + 1;
            counts.set(kind, number);
            const label = /[\u3400-\u9fff]/.test(step.label) ? step.label : `${kind} ${number}`;
            return [{ ...step, label, kind, complete: completeStates.has(step.state) }];
        });
    });
}

function stepState(step: RecreationBuildStep) {
    if (completeStates.has(step.state)) return "已完成";
    if (step.state === "failed" || step.error) return "未完成";
    if (activeStates.has(step.state)) return "进行中";
    if (["cancelled", "canceled"].includes(step.state)) return "已停止";
    return "等待前序素材";
}

export function ProductionProgress({ run }: { run: RecreationRun }) {
    const steps = productionSteps(run);
    const completed = steps.filter((step) => step.complete).length;
    const failed = steps.find((step) => step.state === "failed" || step.error);
    if (!steps.length) return null;
    return (
        <div className="vr-film-plan vr-build-progress">
            <div className="vr-inline" role="status" aria-live="polite">
                <span>制作进度</span>
                <span>
                    {completed} / {steps.length} 项完成
                </span>
            </div>
            {failed && (
                <p role="alert">
                    {failed.label}：{failed.error || "此步骤尚未完成，可继续制作。"}
                </p>
            )}
            <details>
                <summary>查看制作步骤</summary>
                <ol className="vr-build-steps">
                    {steps.map((step) => (
                        <li key={step.id} data-state={step.complete ? "complete" : step.state}>
                            <div>
                                <span>{step.label}</span>
                                {!step.label.startsWith(step.kind) && <small>{step.kind}</small>}
                            </div>
                            <span>{stepState(step)}</span>
                        </li>
                    ))}
                </ol>
            </details>
        </div>
    );
}
