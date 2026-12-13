import { Check } from "lucide-react";
import { Select } from "antd";
import { appURL } from "@/lib/app-path";
import { DRAMA_STYLE_FORMS, DRAMA_STYLE_THEMES, findDramaStyle, parseDramaStyleId, getDramaStyleComposition, updateDramaStyleComposition } from "@/lib/drama/drama-styles";
import type { StyleCompositionPickerProps } from "./style-picker";

const FORM_COVERS = {
    "2d": "chinese-2d",
    "3d": "three-d-cartoon",
    realistic: "urban-live-action",
    "semi-realistic": "painterly-epic",
};

export function ConfigStyleSelector({ value, onChange, disabled, selectedName }: StyleCompositionPickerProps & { selectedName?: string }) {
    const composition = getDramaStyleComposition(value);
    const presetName = selectedName || (!parseDramaStyleId(value) ? findDramaStyle(value)?.name : undefined);
    return (
        <div className="drama-visual-selector">
            <div className="drama-visual-options" role="group" aria-label="表现形式">
                {DRAMA_STYLE_FORMS.map((form) => (
                    <button key={form.id} type="button" disabled={disabled} aria-pressed={composition?.formId === form.id} onClick={() => onChange(updateDramaStyleComposition(value, { formId: form.id }))} className="drama-visual-option">
                        <img src={appURL(`/short-drama-styles/${FORM_COVERS[form.id]}.jpg`)} alt="" />
                        <span>
                            {form.name}
                            {composition?.formId === form.id && <Check size={14} aria-hidden />}
                        </span>
                        <small>{form.description}</small>
                    </button>
                ))}
            </div>
            <label className="drama-visual-theme">
                <span>题材</span>
                <Select
                    aria-label="题材"
                    value={composition?.themeId}
                    disabled={disabled}
                    showSearch
                    optionFilterProp="label"
                    placeholder="选择题材"
                    onChange={(themeId) => onChange(updateDramaStyleComposition(value, { themeId }))}
                    options={DRAMA_STYLE_THEMES.map((theme) => ({ value: theme.id, label: theme.name }))}
                />
            </label>
            {presetName ? <p className="drama-config-summary">当前风格：{presetName}</p> : null}
        </div>
    );
}
