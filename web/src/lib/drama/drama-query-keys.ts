import type { DramaTakeKind } from "@/services/api/drama";
import { useUserStore } from "@/stores/use-user-store";

export function useDramaQueryScope() {
    return useUserStore((state) => JSON.stringify([state.user?.id || "guest", state.workspaceContext?.workspaceId || ""]));
}

function resource(projectId: string, ...parts: unknown[]) {
    const { user, workspaceContext } = useUserStore.getState();
    return ["drama", user?.id || "guest", workspaceContext?.workspaceId || "", projectId, ...parts] as const;
}

/** 短剧查询键：制作台与精修画布共用，任一侧写入后失效同一份缓存。 */
export const dramaKeys = {
    resource,
    summary: (projectId: string) => resource(projectId, "summary"),
    episode: (projectId: string, episodeId: string) => resource(projectId, "episode", episodeId),
    /** 全部单集详情；插入或删除集会改动后续各集的集号。 */
    episodes: (projectId: string) => resource(projectId, "episode"),
    cast: (projectId: string) => resource(projectId, "cast"),
    castImpact: (projectId: string, castId: string) => resource(projectId, "cast-impact", castId),
    jobs: (projectId: string) => resource(projectId, "jobs"),
    takes: (projectId: string, kind: DramaTakeKind, ownerId: string) => resource(projectId, "takes", kind, ownerId),
    canvas: (projectId: string) => resource(projectId, "canvas"),
    chapters: (projectId: string) => resource(projectId, "chapters"),
};
