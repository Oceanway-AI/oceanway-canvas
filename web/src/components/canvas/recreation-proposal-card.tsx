import { useState } from "react";
import { Button } from "antd";
import { Link } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { getActiveUserScope } from "@/lib/user-scope";
import { proposalImages, viralRecreations, type RecreationProposal } from "@/services/api/viral-recreations";
import { RecreationVideo } from "@/components/recreation-video";
import { recreationCanvasPath } from "@/lib/canvas/canvas-asset-handoff";

export function RecreationProposalCard({ proposal }: { proposal: unknown }) {
    const p = proposal as RecreationProposal;
    const owner = getActiveUserScope();
    const [sending, setSending] = useState(false);
    const [failure, setFailure] = useState("");
    const result = useQuery({
        queryKey: ["recreation", owner, "proposal", p.commandId],
        queryFn: ({ signal }) => viralRecreations.run(p.commandId, signal),
        enabled: /^vr-[a-f0-9]{40}$/.test(p.commandId),
        retry: false,
        refetchInterval: (q) => (q.state.data?.state === "running" ? 5000 : false),
    });
    async function submit() {
        if (sending || result.data || owner !== getActiveUserScope()) return;
        setSending(true);
        setFailure("");
        try {
            await viralRecreations.fromAssistant(p);
            await result.refetch();
        } catch (e) {
            setFailure(e instanceof Error ? e.message : "复刻提交失败");
        } finally {
            setSending(false);
        }
    }
    if (!p?.prompt || typeof p.prompt !== "string" || !/^vr-[a-f0-9]{40}$/.test(p.commandId)) return null;
    const run = result.data;
    const refs = proposalImages(p);
    const video = p.video === "seedance-2.0-mini-ch04" ? "Seedance 2.0 Mini · CH04" : p.video;
    const image = p.image === "gpt-image-2.6-flare" ? "Image 2.6" : p.image;
    return (
        <section className="w-full rounded-xl border border-current/10 p-3 text-sm">
            <strong>爆款视频复刻</strong>
            {p.source && refs.length > 0 ? <p>已关联 1 条参考视频、{refs.length} 张参考图</p> : <p role="alert">请重新选择参考视频和图片</p>}
            <p className="my-2">{p.prompt}</p>
            {run?.finalOutput && <RecreationVideo media={run.finalOutput} controls playsInline className="my-2 max-h-72 w-full" />}
            {run ? (
                <div className="flex flex-wrap gap-3">
                    <Link to={`/viral-recreation?task=${encodeURIComponent(run.taskId)}`}>{run.stage} · 查看作品</Link>
                    {run.finalOutput && p.canvasId && run.inputSnapshot.destination?.canvasId === p.canvasId && <Link to={recreationCanvasPath(p.canvasId, run.taskId, run.finalOutput.resourceId)}>添加到原画布</Link>}
                </div>
            ) : (
                <>
                    <p>
                        {video} · {p.resolution} · {image}
                    </p>
                    <Button type="primary" disabled={!p.source || !refs.length} loading={sending || result.isLoading} onClick={() => void submit()}>
                        生成复刻视频
                    </Button>
                    <small className="ml-2">按实际用量计费</small>
                </>
            )}
            {failure && <p role="alert">{failure}</p>}
        </section>
    );
}
