import { useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronDown, SlidersHorizontal } from "lucide-react";

/** Fold presentation only: inputs stay mounted and retain their native values. */
export function AdvancedSection({ title, summary, children, issue = false, className = "" }: { title: string; summary?: ReactNode; children: ReactNode; issue?: boolean; className?: string }) {
    const [open, setOpen] = useState(issue);
    const content = useRef<HTMLDivElement>(null);
    const [validationIssue, setValidationIssue] = useState(false);
    useEffect(() => {
        const element = content.current;
        if (!element) return;
        // Native controls own validation; folding must not hide their errors.
        const inspect = () => setValidationIssue([...element.querySelectorAll('[role="alert"], .drama-field-error, .drama-assets-warning, .ant-form-item-explain-error')].some((node) => Boolean(node.textContent?.trim())));
        inspect();
        const observer = new MutationObserver(inspect);
        observer.observe(element, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["class", "role"] });
        return () => observer.disconnect();
    }, []);
    useEffect(() => {
        if (issue || validationIssue) setOpen(true);
    }, [issue, validationIssue]);
    return (
        <details className={`drama-advanced ${className}`} open={open} onToggle={(event) => setOpen(event.currentTarget.open)} onInvalidCapture={() => setOpen(true)}>
            <summary>
                <SlidersHorizontal className="size-4" aria-hidden />
                <span>
                    <strong>{title}</strong>
                    {summary ? <small>{summary}</small> : null}
                    {validationIssue ? <small className="drama-advanced-warning">有设置需要处理，请展开查看</small> : null}
                </span>
                <ChevronDown className="size-4 drama-advanced-chevron" aria-hidden />
            </summary>
            <div className="drama-advanced-content" ref={content}>
                {children}
            </div>
        </details>
    );
}
