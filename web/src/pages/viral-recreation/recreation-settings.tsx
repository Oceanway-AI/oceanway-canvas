import { Dropdown, Popover } from "antd";
import { ChevronRight } from "lucide-react";
import { NativeParameterInput } from "@/components/platform-native-media-settings";
import { businessControlFields, finiteBusinessChoices, selectBusinessParameter } from "@/lib/platform-media-business";
import { creativeParameterLabel, nativeMediaProfile, nativeMediaVariant, nativeParameterObject } from "@/lib/platform-native-media";
import { supplySelection, type MaterialCounts } from "@/lib/platform-media-supply";
import type { AiConfig } from "@/stores/use-config-store";
import { displayParameter, isModelAudioParameter } from "./options";

type Control = ReturnType<typeof businessControlFields>[number];
const nameOf = (pointer: string) => pointer.split("/").at(-1)?.replaceAll("_", "").toLowerCase();
const followsReference = (pointer: string) => ["duration", "seconds", "ratio", "aspectratio"].includes(nameOf(pointer) ?? "");
const isQuality = (pointer: string) => ["resolution", "quality", "imagesize"].includes(nameOf(pointer) ?? "");

export function RecreationSettings({ config, references, explicit, onChange }: { config: AiConfig; references: MaterialCounts; explicit: Record<string, unknown>; onChange: (next: Record<string, unknown>) => void }) {
    const variant = nativeMediaVariant(config);
    const profile = nativeMediaProfile(config);
    if (!variant) return null;
    const displayed = nativeParameterObject(config.nativeParameters);
    const selection = supplySelection(variant, displayed, references);
    const fields = businessControlFields(profile?.variants ?? [variant], variant, displayed, selection.values, references).sort((a, b) => Number(a.field["x-order"] || 0) - Number(b.field["x-order"] || 0));
    // The model profile remains authoritative. The recreation page changes the
    // presentation, while sharing parameter resolution with Studio and Canvas.
    const row = (control: Control) => (
        <SettingRow
            key={control.pointer}
            control={control}
            value={selection.values[control.pointer]}
            required={variant.specifications_schema.required?.includes(control.pointer)}
            automatic={followsReference(control.pointer) && !Object.hasOwn(explicit, control.pointer)}
            onChange={(value) => onChange(selectBusinessParameter(explicit, control.pointer, value))}
        />
    );
    const main = fields.filter((control) => isQuality(control.pointer));
    const more = fields.filter(({ pointer }) => !isQuality(pointer) && !isModelAudioParameter(pointer) && !["duration", "seconds"].includes(nameOf(pointer) ?? ""));
    return (
        <section className="vr-settings" aria-label="生成设置">
            <div className="vr-setting-row">
                <span>成片时长</span>
                <span className="vr-setting-value">跟随完整参考视频</span>
            </div>
            {main.map(row)}
            {more.length > 0 && (
                <details className="vr-settings-more">
                    <summary>
                        更多设置
                        <ChevronRight size={14} />
                    </summary>
                    <div>{more.map(row)}</div>
                    <button className="vr-settings-reset" onClick={() => onChange({})}>
                        恢复默认设置
                    </button>
                </details>
            )}
            {selection.issue && (
                <p className="vr-error" role="alert">
                    {selection.issue}
                </p>
            )}
        </section>
    );
}

function SettingRow({ control, value, required, automatic, onChange }: { control: Control; value: unknown; required?: boolean; automatic: boolean; onChange: (value: unknown) => void }) {
    const { pointer, field, allowed } = control;
    const label = isQuality(pointer) ? "画质" : creativeParameterLabel(pointer, field.title);
    const formatted = value === undefined ? "模型默认" : displayParameter(pointer, value).value;
    const trigger = (
        <button className="vr-setting-row" aria-label={`${label}：${formatted}${automatic ? "，跟随参考" : ""}`}>
            <span>{label}</span>
            <span className="vr-setting-value">
                {automatic && <small>自动</small>}
                {formatted}
                <ChevronRight size={15} />
            </span>
        </button>
    );
    const choices = finiteBusinessChoices(field);
    const canReset = followsReference(pointer) || !required;
    if (choices?.length)
        return (
            <Dropdown
                trigger={["click"]}
                placement="bottomRight"
                menu={{
                    selectable: true,
                    selectedKeys: automatic ? ["default"] : [JSON.stringify(value) ?? "default"],
                    items: [
                        ...(canReset ? [{ key: "default", label: followsReference(pointer) ? "自动跟随参考" : "模型默认" }] : []),
                        ...choices.map((option) => ({ key: JSON.stringify(option), label: displayParameter(pointer, option).value, disabled: allowed?.(option) === false })),
                    ],
                    onClick: ({ key }) => onChange(key === "default" ? undefined : JSON.parse(key)),
                }}
            >
                {trigger}
            </Dropdown>
        );
    return (
        <Popover
            trigger="click"
            placement="topRight"
            title={label}
            content={
                <div className="vr-setting-editor">
                    <NativeParameterInput pointer={pointer} field={field} value={value} required={required} choiceAllowed={allowed} onChange={onChange} />
                    {canReset && <button onClick={() => onChange(undefined)}>{followsReference(pointer) ? "自动跟随参考" : "模型默认"}</button>}
                </div>
            }
        >
            {trigger}
        </Popover>
    );
}
