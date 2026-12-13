import { Check, type LucideIcon } from "lucide-react";

export function ConfigOptionGrid<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: readonly { value: T; label: string; detail: string; icon: LucideIcon }[]; onChange: (value: T) => void }) {
    return (
        <div className="drama-choice-grid" role="radiogroup" aria-label={label}>
            {options.map((option) => {
                const Icon = option.icon;
                return (
                    <button key={option.value} type="button" role="radio" aria-checked={value === option.value} className="drama-choice-option" onClick={() => onChange(option.value)}>
                        <Icon size={24} aria-hidden />
                        <span>
                            <strong>{option.label}</strong>
                            <small>{option.detail}</small>
                        </span>
                        {value === option.value && <Check size={15} aria-hidden />}
                    </button>
                );
            })}
        </div>
    );
}
