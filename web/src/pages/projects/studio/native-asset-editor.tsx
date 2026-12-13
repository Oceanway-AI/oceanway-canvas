import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "antd";
import { History, Plus } from "lucide-react";
import { CharacterStudio, type NativeAssetEditorAPI } from "@/components/canvas/canvas-character-reference-modal";
import { AppModal } from "@/components/ui/product/app-modal";
import { listDramaCast, listDramaTakes, type DramaCast } from "@/services/api/drama";
import { dramaNativeAssetDetail, saveDramaNativeAsset, setDramaNativeAssetImage, setDramaNativeAssetVoice, clearDramaNativeAssetVoice, type FilmAssetDetail } from "@/services/drama-native-asset";
import { dramaKeys } from "@/lib/drama/drama-query-keys";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { CanvasNodeType } from "@/types/canvas";
import { resourceFileUrl } from "@/services/api/resources";
import { CastLookCreateDialog } from "./cast-looks";
import { useDramaEditParticipant, useDramaLocalTransition } from "./edit-guard";

/** The native asset editor is shared by production and canvas; this adapter only
 * supplies the film identity, revision and existing edit commands. */
export function DramaNativeAssetEditor({ cast, allCast, onClose, onChanged }: { cast: DramaCast; allCast: DramaCast[]; onClose: () => void; onChanged: () => void }) {
    const [selectedId, setSelectedId] = useState(cast.id);
    const [history, setHistory] = useState(false);
    const [adding, setAdding] = useState(false);
    const [created, setCreated] = useState<DramaCast>();
    const queryClient = useQueryClient();
    const transition = useDramaLocalTransition();
    const current = allCast.find((item) => item.id === selectedId) || (created?.id === selectedId ? created : cast);
    const parent = allCast.find((item) => item.id === (current.parentId || current.id)) || current;
    const members = allCast.filter((item) => item.id === parent.id || item.parentId === parent.id);
    if (created?.parentId === parent.id && !members.some((item) => item.id === created.id)) members.push(created);
    const draft = useRef<{ dirty: boolean; save: () => Promise<void>; discard: () => void } | undefined>(undefined);
    useDramaEditParticipant(`native-asset:${cast.projectId}:${selectedId}`, {
        changed: () => Boolean(draft.current?.dirty),
        save: async () => {
            await draft.current?.save();
        },
        discard: () => draft.current?.discard(),
    });
    const api = useMemo<NativeAssetEditorAPI>(
        () => ({
            key: dramaKeys.resource(cast.projectId, "native-asset", selectedId),
            load: async () => {
                const next = (await listDramaCast(cast.projectId)).cast.find((item) => item.id === selectedId);
                if (!next) throw new Error("资产不存在或已移除");
                return dramaNativeAssetDetail(next);
            },
            save: saveDramaNativeAsset,
            image: setDramaNativeAssetImage,
            voice: setDramaNativeAssetVoice,
            unbindVoice: clearDramaNativeAssetVoice,
        }),
        [cast.projectId, selectedId],
    );
    const takes = useQuery({ queryKey: dramaKeys.takes(cast.projectId, "cast", selectedId), queryFn: ({ signal }) => listDramaTakes(cast.projectId, selectedId, "cast", signal), enabled: history });
    useEffect(() => {
        if (current.id !== selectedId || !current.assetId) return;
        queryClient.setQueryData<FilmAssetDetail>(api.key, (saved) => (!saved || current.revision >= saved.filmCast.revision ? dramaNativeAssetDetail(current) : saved));
    }, [current, selectedId, api.key, queryClient]);
    const node = useMemo(() => ({ ...createCanvasNode(CanvasNodeType.Text, { x: 0, y: 0 }), title: current.lookName || current.name }), [current.id]);
    const changed = () => {
        void queryClient.invalidateQueries({ queryKey: dramaKeys.resource(cast.projectId) });
        void queryClient.invalidateQueries({ queryKey: ["characters"] });
        onChanged();
    };
    return (
        <>
            <AppModal open title={null} footer={null} flush width="min(1120px, calc(100vw - 32px))" onCancel={() => void transition(onClose)}>
                <div className="flex items-center gap-3 border-b border-border bg-background px-5 py-3 pr-14">
                    <label className="flex min-w-0 flex-1 items-center gap-3">
                        {current.kind === "character" ? "角色与造型" : current.kind === "scene" ? "场景" : "道具"}
                        <select
                            aria-label="当前资产形象"
                            value={selectedId}
                            className="min-w-0 rounded-md border border-border bg-background px-3 py-2"
                            onChange={(event) =>
                                void transition(() => {
                                    draft.current = undefined;
                                    setSelectedId(event.target.value);
                                })
                            }
                        >
                            {members.map((item) => (
                                <option key={item.id} value={item.id}>
                                    {item.lookName || item.name}
                                </option>
                            ))}
                        </select>
                    </label>
                    {current.kind === "character" ? (
                        <Button icon={<Plus size={16} />} onClick={() => void transition(() => setAdding(true))}>
                            新增造型
                        </Button>
                    ) : null}
                    <Button icon={<History size={16} />} onClick={() => setHistory(true)}>
                        历史版本
                    </Button>
                </div>
                <CharacterStudio
                    key={selectedId}
                    node={node}
                    assetId={current.assetId}
                    canvasTitles={new Map()}
                    api={api}
                    category={current.kind === "scene" ? "environment" : current.kind}
                    isLook={Boolean(current.parentId)}
                    onUpdated={changed}
                    onDraft={(value) => {
                        draft.current = value;
                    }}
                />
            </AppModal>
            {adding ? (
                <CastLookCreateDialog
                    projectId={cast.projectId}
                    character={parent}
                    onClose={() => setAdding(false)}
                    onCreated={(look) => {
                        setAdding(false);
                        setCreated(look);
                        changed();
                        setSelectedId(look.id);
                    }}
                />
            ) : null}
            <AppModal open={history} title="形象历史版本" footer={null} onCancel={() => setHistory(false)}>
                {takes.isError ? (
                    <p role="alert">历史版本读取失败</p>
                ) : (
                    <div className="grid grid-cols-2 gap-4">
                        {takes.data?.takes.map((take) => (
                            <figure key={take.id} className="space-y-2">
                                <img className="aspect-square w-full rounded-md object-contain" src={resourceFileUrl(take.resourceId)} alt={`历史版本 ${take.version}`} />
                                <figcaption>版本 {take.version}</figcaption>
                            </figure>
                        ))}
                    </div>
                )}
            </AppModal>
        </>
    );
}
