import { useState } from "react";
import localforage from "localforage";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "antd";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { dramaSettingsEpisodeImpact, dramaSettingsImpactScope } from "@/lib/drama/settings-impact";
import { STUDIO_STORAGE_NAME } from "@/lib/studio-identity";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
import { getDramaEpisode, type DramaCast, type DramaEpisodeRow, type DramaSettings } from "@/services/api/drama";

type SavedImpact = { before: DramaSettings; after: DramaSettings; savedAt: string };
const store = localforage.createInstance({ name: STUDIO_STORAGE_NAME, storeName: "drama_settings_impact" });

export function useSavedSettingsImpact(projectId: string, current: DramaSettings) {
    const identity = useUserStore((state) => JSON.stringify([state.user?.id || "guest", state.workspaceContext?.workspaceId || "", projectId]));
    const client = useQueryClient();
    const key = ["drama-settings-impact", identity];
    const query = useQuery({ queryKey: key, queryFn: () => store.getItem<SavedImpact>(identity), staleTime: Infinity });
    const record = query.data && JSON.stringify(query.data.after) === JSON.stringify(current) ? query.data : null;
    return {
        before: record?.before,
        remember: async (before: DramaSettings, after: DramaSettings) => {
            const session = captureUserSession();
            const saved = { before: record?.before || before, after, savedAt: new Date().toISOString() };
            await store.setItem(identity, saved);
            assertCurrentUserSession(session);
            client.setQueryData(key, saved);
        },
    };
}

export type SettingsImpactLocation = { castId?: string; episodeId?: string; segmentId?: string; shotId?: string };

export function SettingsImpactObjects({
    projectId,
    before,
    after,
    cast,
    episodes,
    onLocate,
}: {
    projectId: string;
    before: DramaSettings;
    after: DramaSettings;
    cast: DramaCast[];
    episodes: DramaEpisodeRow[];
    onLocate?: (target: SettingsImpactLocation) => void;
}) {
    const scope = dramaSettingsImpactScope(before, after, cast);
    const assets = cast.filter((item) => scope.assetIds.includes(item.id));
    const [expanded, setExpanded] = useState("");
    const possible = episodes.filter((item) => (scope.shots && item.shotCount > 0) || ((scope.prompts || scope.shots || scope.videos || assets.length > 0) && item.stats.segments > 0));
    return (
        <div className="drama-settings-objects">
            {scope.descriptions && cast.length > 0 && <p>资产描述：{cast.map((item) => item.name).join("、")}。仅需应用新的提取规则时重新整理。</p>}
            {assets.length > 0 && (
                <div>
                    <strong>已有参考图 · {assets.length}</strong>
                    <div className="drama-settings-object-links">
                        {assets.map((item) => (
                            <Button size="small" type="text" key={item.id} onClick={() => onLocate?.({ castId: item.id })}>
                                {item.name}
                                {item.locked ? "（已锁定，保留）" : ""}
                            </Button>
                        ))}
                    </div>
                    <small>仅列已有图片；是否采用新方案由你在资产中决定。</small>
                </div>
            )}
            {possible.length > 0 && (
                <div>
                    <strong>检查具体分镜与视频</strong>
                    <p>展开分集按当前镜头和实际参考图引用核对；单段指定模型仍以该段为准。</p>
                    {possible.map((episode) => (
                        <div key={episode.id} className="drama-settings-impact-episode">
                            <button type="button" aria-expanded={expanded === episode.id} onClick={() => setExpanded(expanded === episode.id ? "" : episode.id)}>
                                第 {episode.number} 集 · {episode.title}
                            </button>
                            {expanded === episode.id && <EpisodeImpact projectId={projectId} episode={episode} scope={scope} onLocate={onLocate} />}
                        </div>
                    ))}
                </div>
            )}
            {!scope.descriptions && !assets.length && !possible.length && <p>当前没有需要重做的已有结果；后续任务会使用新配置。</p>}
        </div>
    );
}

function EpisodeImpact({ projectId, episode, scope, onLocate }: { projectId: string; episode: DramaEpisodeRow; scope: ReturnType<typeof dramaSettingsImpactScope>; onLocate?: (target: SettingsImpactLocation) => void }) {
    const detail = useQuery({ queryKey: dramaKeys.episode(projectId, episode.id), queryFn: ({ signal }) => getDramaEpisode(projectId, episode.id, signal), staleTime: 3000 });
    if (detail.isError)
        return (
            <p role="alert">
                影响范围读取失败，不能按空结果处理。
                <Button size="small" onClick={() => void detail.refetch()}>
                    重新读取
                </Button>
            </p>
        );
    if (!detail.data) return <p role="status">正在核对本集对象…</p>;
    const affected = dramaSettingsEpisodeImpact(detail.data, scope);
    return (
        <div>
            {affected.shots.length > 0 && (
                <div className="drama-settings-object-links">
                    {affected.shots.map((shot) => (
                        <Button key={shot.id} type="text" size="small" onClick={() => onLocate?.({ episodeId: episode.id, shotId: shot.id })}>
                            镜头 {shot.position + 1}
                        </Button>
                    ))}
                </div>
            )}
            {affected.segments.map(({ segment, prompt, video, referenceChanged }) => (
                <p key={segment.id}>
                    <Button size="small" type="text" onClick={() => onLocate?.({ episodeId: episode.id, segmentId: segment.id })}>
                        第 {segment.index + 1} 段 · {segment.title || "剧情段"}
                    </Button>
                    ：{[prompt ? "重写提示词" : "", video ? "重新生成已有视频" : "", referenceChanged ? "仅在采用新参考图后" : ""].filter(Boolean).join("；")}
                </p>
            ))}
            {!affected.shots.length && !affected.segments.length && <p>本集没有与本次改动关联的已有分镜、提示词或视频。</p>}
        </div>
    );
}
