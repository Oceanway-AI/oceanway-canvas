import { useState } from "react";
import { Select } from "antd";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { getMaterialProjects, type MaterialProject } from "@/services/api/platform-materials";
import { useWorkspaceProjectScope } from "@/lib/workspace-project-scope";

function projectKey(p: MaterialProject) {
    return JSON.stringify([p.app, p.project_id]);
}

export function MaterialProjectSelect({ value, onChange }: { value?: MaterialProject; onChange: (next?: MaterialProject) => void }) {
    const scope = useWorkspaceProjectScope();
    const [open, setOpen] = useState(false);
    const [text, setText] = useState("");
    const query = useDebouncedValue(text.trim(), 250);
    const projects = useInfiniteQuery({
        queryKey: ["material-projects", scope, query],
        enabled: open,
        initialPageParam: 1,
        retry: false,
        queryFn: ({ pageParam, signal }) => getMaterialProjects(query, pageParam, signal),
        getNextPageParam: (p) => (p.items.length && p.page * p.limit < Number(p.total) ? p.page + 1 : undefined),
    });
    const rows = projects.isError ? [] : (projects.data?.pages.flatMap((p) => p.items) ?? []);
    return (
        <Select
            allowClear
            aria-label="按项目筛选"
            placeholder="全部项目"
            className="w-full sm:w-52"
            popupMatchSelectWidth={340}
            showSearch={{ filterOption: false, onSearch: setText }}
            onOpenChange={(visible) => {
                setOpen(visible);
                if (!visible) setText("");
            }}
            loading={projects.isFetching}
            notFoundContent={projects.isError ? "项目读取失败" : projects.isLoading ? "读取项目中" : "没有匹配项目"}
            value={value ? projectKey(value) : undefined}
            labelRender={() => value?.title || value?.project_id || "全部项目"}
            options={rows.map((p) => ({ value: projectKey(p), label: [p.title || "未命名", p.app, p.project_id.slice(0, 8), p.asset_count + " 个文件"].join(" · "), title: p.project_id }))}
            onPopupScroll={(e) => {
                const el = e.currentTarget;
                if (el.scrollTop + el.clientHeight >= el.scrollHeight - 60 && projects.hasNextPage && !projects.isFetching) void projects.fetchNextPage();
            }}
            onChange={(key) => onChange(rows.find((p) => projectKey(p) === key))}
        />
    );
}
