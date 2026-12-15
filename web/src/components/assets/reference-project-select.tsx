import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Select } from "@/components/ui/base/select";
import { listWorkspaceProjects } from "@/services/api/workspace-projects";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";
import { CachedResourceImage } from "@/components/cached-resource-image";

export function ReferenceProjectSelect({ value, onChange, exclude, disabled }: { value: string; onChange: (id: string) => void; exclude?: string; disabled?: boolean }) {
    const scope = useWorkspaceProjectScope();
    const [query, setQuery] = useState("");
    const [selected, setSelected] = useState<{ scope: string; id: string; label: string }>();
    const projects = useInfiniteQuery({
        queryKey: ["workspace-projects", scope, "short-drama", query.trim()],
        initialPageParam: "",
        queryFn: ({ pageParam, signal }) => listWorkspaceProjects({ type: "short-drama", query: query.trim(), cursor: pageParam, limit: 30 }, signal),
        getNextPageParam: (page) => page.nextCursor || undefined,
        retry: false,
    });
    const rows = projects.data?.pages.flatMap((page) => page.items).filter((item) => item.id !== exclude) ?? [];
    const options = Array.from(new Map(rows.map((item) => [item.id, item])).values()).map((item) => ({
        value: item.id,
        label: item.name + " · " + item.id.slice(-8),
        project: item,
        disabled: !exclude && item.status === "archived",
    }));
    return (
        <>
            <Select<string, (typeof options)[number]>
                ariaLabel={exclude ? "素材来源作品" : "选择影视项目"}
                appearance="field"
                className="w-full"
                placeholder="搜索影视项目"
                value={value || undefined}
                labelRender={({ value: id, label }) => (selected?.scope === scope && selected.id === id ? selected.label : label)}
                showSearch
                filterOption={false}
                onSearch={(q) => {
                    setQuery(q);
                    if (q && value) onChange("");
                }}
                onChange={(id) => {
                    const item = options.find((item) => item.value === id);
                    if (!item || item.disabled) return;
                    setSelected({ scope, id, label: item.label });
                    setQuery("");
                    onChange(id);
                }}
                onPopupScroll={({ currentTarget: menu }) => {
                    if (menu.scrollHeight - menu.scrollTop - menu.clientHeight < 80 && projects.hasNextPage && !projects.isFetching) void projects.fetchNextPage();
                }}
                loading={projects.isFetching}
                disabled={disabled}
                options={options}
                optionRender={({ data: { project: p } }) => (
                    <div className="flex items-center gap-2">
                        {p.coverResourceId ? <CachedResourceImage storageKey={"resource:" + p.coverResourceId} variant="thumbnail" className="size-9 shrink-0 rounded object-cover" alt="" /> : null}
                        <div className="min-w-0">
                            <div className="truncate" title={p.name}>
                                {p.name}
                            </div>
                            <div className="text-xs text-muted-foreground" title={p.id}>
                                {p.homeSite || "Drama"} · {new Date(p.updatedAt).toLocaleString()} · {p.id.slice(-8)}
                                {p.status === "archived" ? " · 已归档" : ""}
                            </div>
                        </div>
                    </div>
                )}
                notFoundContent={projects.isFetching ? "正在查找作品…" : projects.isError ? "作品列表暂不可用" : "没有匹配的影视项目"}
            />
            {projects.error ? (
                <p role="alert" className="text-sm text-destructive">
                    {projects.error.message}{" "}
                    <button type="button" onClick={() => void (projects.isFetchNextPageError ? projects.fetchNextPage() : projects.refetch())}>
                        重新读取
                    </button>
                </p>
            ) : null}
        </>
    );
}
