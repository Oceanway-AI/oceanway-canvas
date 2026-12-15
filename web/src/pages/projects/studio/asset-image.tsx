import { AlertCircle, Box, Check, Clock3, ImageOff, Lock, MapPinned, RotateCw, UserRound } from "lucide-react";
import type { DramaCast, DramaJob } from "@/services/api/drama";
import { jobStatus, waitingJobLabel } from "@/lib/drama/job-status";
import { MediaThumb } from "../drama-shared";
import "@/components/drama/oceanway-loader.css";

const kindIcon = { character: UserRound, scene: MapPinned, prop: Box };

export type ImageJobs = ReadonlyMap<string, DramaJob>;

// 造型各自对应作业。已写回的终态优先于上一次轮询中尚在进行的作业。
export function imagePhase(cast: DramaCast, job?: DramaJob) {
    if (cast.imageStatus === "failed" || cast.imageStatus === "ready") return cast.imageStatus;
    if (job) {
        const phase = jobStatus(job);
        if (phase === "failed" || phase === "running") return phase;
        if (phase === "submitted" || phase === "queued" || phase === "held" || phase === "dependency") return "queued";
    }
    return cast.imageStatus;
}

function imageState(cast: DramaCast, job?: DramaJob) {
    const phase = imagePhase(cast, job);
    if (phase === "failed") return { phase, Icon: AlertCircle, label: "生成失败", hint: job?.error };
    if (phase === "running") return { phase, Icon: null, label: job?.autoRetry ? "重试中" : "生成中", hint: job?.providerStage };
    if (phase === "queued") {
        return { phase, Icon: job?.autoRetry ? RotateCw : Clock3, label: waitingJobLabel(job), hint: job?.wait || job?.error };
    }
    if (cast.locked) return { phase: "locked", Icon: Lock, label: "已锁定" };
    if (phase === "stale") return { phase, Icon: RotateCw, label: "待更新" };
    if (phase === "skipped") return { phase, Icon: kindIcon[cast.kind], label: "已跳过" };
    return cast.imageResourceId ? { phase: "ready", Icon: Check, label: "已生成" } : { phase: "draft", Icon: kindIcon[cast.kind], label: "待生成" };
}

export function AssetImage({ cast, job, resourceId = cast.imageResourceId, alt = cast.lookName || cast.name, badge = false, emptyClass = "" }: { cast: DramaCast; job?: DramaJob; resourceId?: string; alt?: string; badge?: boolean; emptyClass?: string }) {
    const { phase, Icon, label, hint } = imageState(cast, job);
    const empty = "drama-asset-image-empty " + emptyClass;
    return (
        <>
            {resourceId && (
                <MediaThumb
                    resourceId={resourceId}
                    alt={alt}
                    loading={
                        <span className={empty + " is-reading"} role="status">
                            <span className="oceanway-loader" aria-hidden="true" />
                            <span>正在读取图片</span>
                        </span>
                    }
                    failed={
                        <span className={empty + " is-failed"}>
                            <ImageOff aria-hidden />
                            <span>图片读取失败</span>
                        </span>
                    }
                />
            )}
            {(!resourceId || badge) && (
                <span className={`${resourceId ? "drama-asset-state" : empty} is-${phase}`} title={hint || label}>
                    {Icon ? <Icon aria-hidden size={resourceId ? 14 : 28} /> : <span className="oceanway-loader" aria-hidden="true" />}
                    <span>{label}</span>
                </span>
            )}
        </>
    );
}
