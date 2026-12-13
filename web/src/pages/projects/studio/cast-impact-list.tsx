import { DramaContentSkeleton } from "@/components/drama/drama-loading";
import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { Button } from "antd";
import { getDramaCastImpact, type DramaCastImpact } from "@/services/api/drama";

export function CastImpactList({ projectId, castId, onOpen }: { projectId: string; castId: string; onOpen?: (item: DramaCastImpact["items"][number]) => void }) {
    const [expanded, setExpanded] = useState(false);
    const [round, setRound] = useState(0);
    const query = useInfiniteQuery({
        queryKey: dramaKeys.resource(projectId, "cast-impact-list", castId, round),
        queryFn: ({ signal, pageParam }) => getDramaCastImpact(projectId, castId, signal, { limit: 50, cursor: pageParam }),
        initialPageParam: "",
        getNextPageParam: (last) => (last.hasMore ? last.cursor : undefined),
        enabled: expanded,
        retry: false,
    });
    const items = query.data?.pages.flatMap((page) => page.items || []) || [];
    const last = query.data?.pages.at(-1);
    return (
        <details onToggle={(event) => setExpanded(event.currentTarget.open)}>
            <summary>查看受影响分集与片段</summary>
            {query.isPending ? <DramaContentSkeleton kind="chapters" /> : null}
            {query.error ? (
                <p role="alert">
                    {query.error.message}
                    <Button size="small" onClick={() => setRound((value) => value + 1)}>
                        重新读取当前清单
                    </Button>
                </p>
            ) : null}
            {items.map((item) => (
                <Button key={item.segmentId} type="text" size="small" disabled={!onOpen} onClick={() => onOpen?.(item)}>
                    第 {item.episodeNumber} 集 · {item.episodeTitle} · 片段 {item.index + 1}
                </Button>
            ))}
            {last && !items.length ? <p>没有已定位的引用片段</p> : null}
            {last?.unresolved ? <p role="status">另有 {last.unresolved} 项引用尚待定位</p> : null}
            {query.hasNextPage ? (
                <Button size="small" loading={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                    加载更多
                </Button>
            ) : null}
        </details>
    );
}
