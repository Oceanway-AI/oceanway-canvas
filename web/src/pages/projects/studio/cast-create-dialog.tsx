import { useDramaApp } from "./feedback-center";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Input, Select } from "antd";

import { AppModal } from "@/components/ui/product/app-modal";
import { createDramaCast, type DramaCast, type DramaCastKind } from "@/services/api/drama";
import { CAST_KIND_LABEL } from "../drama-shared";
import { CastImageFields, type CastImageFieldsValue } from "./cast-image-fields";
import { castCategories, CastCategoryInput } from "./cast-category";
import { useCastCreateCommand } from "./cast-create-command";
import { useUserStore } from "@/stores/use-user-store";
import { useDramaLocalEdit } from "./local-edit-draft";
import { useDramaEditParticipant } from "./edit-guard";

export function CastCreateDialog({
    projectId,
    initialKind,
    initialCategory,
    cast,
    onClose,
    onCreated,
}: {
    projectId: string;
    initialKind: DramaCastKind;
    initialCategory?: string;
    cast: DramaCast[];
    onClose: () => void;
    onCreated: (cast: DramaCast) => void;
}) {
    const { message } = useDramaApp();
    const platformIdentity = useUserStore((state) => state.platformIdentity);
    const command = useCastCreateCommand(projectId, (cast) => {
        void localDraft.clear().catch(() => {});
        onCreated(cast);
        onClose();
    });
    const [kind, setKind] = useState(initialKind);
    const [category, setCategory] = useState(initialCategory || "");
    const [name, setName] = useState("");
    const [appearance, setAppearance] = useState("");
    const [imageFields, setImageFields] = useState<CastImageFieldsValue>({});
    const dirty = Boolean(name || appearance || category !== (initialCategory || "") || kind !== initialKind || Object.values(imageFields).some(Boolean));
    const value = { kind, category, name, appearance, imageFields };
    const localDraft = useDramaLocalEdit(projectId, "new-cast", { kind: initialKind, category: initialCategory || "", name: "", appearance: "", imageFields: {} as CastImageFieldsValue }, value, dirty, (saved) => {
        if (!["character", "scene", "prop"].includes(saved.value.kind) || typeof saved.value.name !== "string" || typeof saved.value.appearance !== "string" || !saved.value.imageFields) throw new Error("invalid cast draft");
        setKind(saved.value.kind);
        setCategory(saved.value.category);
        setName(saved.value.name);
        setAppearance(saved.value.appearance);
        setImageFields(saved.value.imageFields);
    });
    const create = useMutation({
        mutationFn: () => {
            const input = { kind, category: category.trim(), name: name.trim(), appearance: appearance.trim(), ...imageFields };
            return platformIdentity ? command.submit(input) : createDramaCast(projectId, input);
        },
        onSuccess: ({ cast }) => {
            void localDraft.clear().catch(() => {});
            message.success("设定已保存，可上传参考图或单独生成");
            if (!platformIdentity) {
                onCreated(cast);
                onClose();
            }
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "新增设定失败"),
    });
    const close = () => {
        if (!create.isPending) void (dirty ? localDraft.preserve() : Promise.resolve()).then(onClose).catch((reason) => message.error(reason instanceof Error ? reason.message : "本机保存失败"));
    };
    useDramaEditParticipant(`new-cast:${projectId}`, {
        changed: () => dirty || create.isPending,
        save: async () => {
            if (!name.trim() || !appearance.trim()) throw new Error("请填写设定名称与外观");
            await create.mutateAsync();
        },
        discard: () => {
            void localDraft.clear().catch(() => {});
            onClose();
        },
        preserve: localDraft.preserve,
    });
    return (
        <AppModal
            open
            title="新增设定"
            rootClassName="drama-root"
            width={600}
            onCancel={close}
            onOk={() => create.mutate()}
            okText="保存设定"
            cancelText="取消"
            confirmLoading={create.isPending}
            okButtonProps={{ disabled: !name.trim() || !appearance.trim() || (platformIdentity && !command.canSubmit) }}
            cancelButtonProps={{ disabled: create.isPending }}
            maskClosable={!create.isPending}
            closable={!create.isPending}
        >
            <div className="drama-cast-form">
                {platformIdentity ? command.notice : null}
                {localDraft.notice}
                <label className="drama-field">
                    <span className="drama-field-label">设定类型</span>
                    <Select
                        aria-label="设定类型"
                        value={kind}
                        disabled={create.isPending}
                        onChange={(next) => {
                            setKind(next);
                            setCategory("");
                        }}
                        options={(["character", "scene", "prop"] as const).map((value) => ({ value, label: CAST_KIND_LABEL[value] }))}
                    />
                </label>
                <label className="drama-field">
                    <span className="drama-field-label">创作分类</span>
                    <CastCategoryInput values={castCategories(kind, cast)} value={category} disabled={create.isPending} onChange={setCategory} />
                </label>
                <label className="drama-field">
                    <span className="drama-field-label">名称</span>
                    <Input aria-label="新设定名称" value={name} maxLength={60} disabled={create.isPending} onChange={(event) => setName(event.target.value)} />
                </label>
                <label className="drama-field">
                    <span className="drama-field-label">外观与设定描述</span>
                    <Input.TextArea
                        aria-label="新设定外观"
                        value={appearance}
                        maxLength={1000}
                        autoSize={{ minRows: 3, maxRows: 7 }}
                        disabled={create.isPending}
                        onChange={(event) => setAppearance(event.target.value)}
                        placeholder="描述角色的外貌、场景环境或道具外形"
                    />
                </label>
                <CastImageFields projectId={projectId} appearance={appearance} value={imageFields} disabled={create.isPending} onChange={(patch) => setImageFields((current) => ({ ...current, ...patch }))} />
            </div>
        </AppModal>
    );
}
