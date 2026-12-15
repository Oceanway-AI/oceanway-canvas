import { Select } from "antd";
import { DRAMA_STYLE_THEMES, findDramaStyle, parseDramaStyleId, getDramaStyleComposition, updateDramaStyleComposition } from "@/lib/drama/drama-styles";
import { StyleFormOptions, type StyleCompositionPickerProps } from "./style-picker";

export function ConfigStyleSelector({ value, onChange, disabled, selectedName }: StyleCompositionPickerProps & { selectedName?: string }) {
    const composition = getDramaStyleComposition(value);
    const presetName = selectedName || (!parseDramaStyleId(value) ? findDramaStyle(value)?.name : undefined);
    return (
        <div className="drama-visual-selector">
            <StyleFormOptions value={value} onChange={onChange} disabled={disabled} />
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
