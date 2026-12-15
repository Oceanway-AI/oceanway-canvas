import { useEffect, useMemo, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { listDramaCast, type DramaCast, type DramaSummary } from "@/services/api/drama";
import { dramaKeys, useDramaQueryScope } from "./drama-query-keys";

const EMPTY_CAST: DramaCast[] = [];

export function dramaIsWorking(summary?: DramaSummary) {
    if (!summary) return false;
    const { running = 0, queued = 0, held = 0, dependency = 0 } = summary.jobCounts;
    return running > 0 || queued > held + dependency;
}

export function useDramaCast(projectId: string, summary?: DramaSummary) {
    useDramaQueryScope();
    const client = useQueryClient();
    const active = dramaIsWorking(summary);
    const query = useQuery({
        queryKey: dramaKeys.cast(projectId),
        queryFn: ({ signal }) => listDramaCast(projectId, signal),
        enabled: Boolean(projectId),
        refetchInterval: active ? 3_000 : false,
    });
    const previous = useRef<{ projectId: string; active: boolean; cast?: DramaCast[] } | null>(null);
    const data = query.data;
    const casts = data?.cast;
    useEffect(() => {
        const prior = previous.current;
        previous.current = { projectId, active, cast: casts };
        if (!projectId || prior?.projectId !== projectId) return;
        if (prior.active && !active) void client.invalidateQueries({ queryKey: dramaKeys.cast(projectId), exact: true }, { cancelRefetch: false });
        if (!prior.cast || prior.cast === casts) return;
        void client.invalidateQueries({ queryKey: dramaKeys.episodes(projectId) }, { cancelRefetch: false });
        void client.invalidateQueries({ queryKey: dramaKeys.resource(projectId, "cast-impact") });
        void client.invalidateQueries({ queryKey: dramaKeys.resource(projectId, "cast-impact-list") });
        void client.invalidateQueries({ queryKey: dramaKeys.resource(projectId, "takes", "cast") });
        void client.invalidateQueries({ queryKey: ["project-asset-picker", projectId] });
    }, [active, casts, client, projectId]);
    const cast = casts ?? EMPTY_CAST;
    const byId = useMemo(() => new Map(cast.map((item) => [item.id, item] as const)), [cast]);
    return {
        data,
        cast,
        byId,
        get isLoading() {
            return query.isLoading;
        },
        get isPending() {
            return query.isPending;
        },
        get isFetching() {
            return query.isFetching;
        },
        get isError() {
            return query.isError;
        },
        refetch: query.refetch,
    };
}
