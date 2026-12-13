import { getDramaEpisode, type DramaEpisodeDetail, type DramaJob, type DramaSegment } from "@/services/api/drama";
import { submitDramaWorkspaceCommand } from "./drama-workspace-command";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";

export type DramaVideoReprocessBasis = { productionRevision: number; detail: DramaEpisodeDetail; segment: DramaSegment };
function originalJob(detail: DramaEpisodeDetail, segment: DramaSegment): DramaJob | undefined {
    const jobs = [...(segment.videoJob ? [segment.videoJob] : []), ...(detail.jobs || [])];
    return jobs.filter((job) => job.kind === "segment_video" && job.shotId === segment.id && (!job.episodeId || job.episodeId === detail.episode.id)).sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
}
export async function reprocessStudioDramaVideo(projectId: string, basis: DramaVideoReprocessBasis) {
    const session = captureUserSession(),
        workspaceId = useUserStore.getState().workspaceContext?.workspaceId || "";
    const assertScope = () => {
        assertCurrentUserSession(session);
        if (workspaceId !== (useUserStore.getState().workspaceContext?.workspaceId || "")) throw new DOMException("付款空间已切换", "AbortError");
    };
    assertScope();
    const { segment, detail } = basis;
    const current = detail.segments.find((item) => item.id === segment.id);
    if (!current || current.index !== segment.index || current.revision !== segment.revision || !segment.videoReprocessable || !segment.videoResourceId) throw new Error("原视频片段已变化，请重新打开后处理入口");
    const frozen = { expectedProductionRevision: basis.productionRevision, expectedEpisodeRevision: detail.episode.revision, expectedSegmentId: segment.id, expectedRevision: segment.revision };
    let job = originalJob(detail, segment);
    if (!job?.taskId) {
        const fresh = await getDramaEpisode(projectId, detail.episode.id, session.signal);
        assertScope();
        const same = fresh.segments.find((item) => item.id === segment.id);
        if (fresh.episode.id !== detail.episode.id || fresh.episode.revision !== frozen.expectedEpisodeRevision || !same || same.index !== segment.index || same.revision !== frozen.expectedRevision || same.videoResourceId !== segment.videoResourceId)
            throw new Error("原视频或分集已变化，请核对后重新操作");
        job = originalJob(fresh, same);
    }
    if (!job?.taskId) throw new Error("原视频作业与任务编号尚未读到，请在任务记录中核对");
    assertScope();
    return submitDramaWorkspaceCommand(projectId, { operation: "segment.video.reprocess", id: segment.id, episodeId: detail.episode.id, index: segment.index, input: { ...frozen, expectedJobId: job.id, expectedTaskId: job.taskId } });
}
