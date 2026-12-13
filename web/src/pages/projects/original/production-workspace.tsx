import type { ReactNode } from "react";
import { Dropdown, type MenuProps } from "antd";
import { ArrowLeft, BookOpen, Film, Folder, LayoutDashboard, Ellipsis, Settings } from "lucide-react";
import { Link } from "react-router";
import { StudioAccountBar } from "@/components/layout/studio-account-bar";
import "./workspace-header.css";

export type ProductionStage = "overview" | "script" | "assets" | "studio";

// Presentation migrated from oceanway-drama 4bb1645, post-workflow / project-workflow-v3.
// The host retains routing, edit guards, project identity and all commands.
export function PostWorkflowFrame({ step, editing, children }: { step: number; editing: boolean; children: ReactNode }) {
    return (
        <div className={`pw-production ${editing ? "pw-editing" : ""} ${step === 1 ? "pw-outline" : ""}`} data-production-step={step}>
            {children}
        </div>
    );
}

export function ProductionHeader({
    title,
    stage,
    onStage,
    onSettings,
    canvas,
    tools,
    context,
    children,
}: {
    title: string;
    stage?: ProductionStage;
    onStage: (stage: ProductionStage) => void;
    onSettings: () => void;
    canvas: ReactNode;
    tools: MenuProps["items"];
    context?: { title: string; backLabel: string; onBack: () => void; navigation?: ReactNode };
    children?: ReactNode;
}) {
    return (
        <header className="drama-workspace-header" data-level={context ? "detail" : "project"}>
            <div className="drama-workspace-project">
                {context ? (
                    <>
                        <button type="button" className="drama-workspace-back" aria-label={context.backLabel} title={context.backLabel} onClick={context.onBack}>
                            <ArrowLeft size={19} />
                        </button>
                        <div className="drama-workspace-identity">
                            <strong title={context.title}>{context.title}</strong>
                            <span title={title}>{title}</span>
                        </div>
                    </>
                ) : (
                    <>
                        <Link to="/projects" aria-label="返回作品列表" title="返回作品列表">
                            <ArrowLeft size={19} />
                        </Link>
                        <button type="button" title={title} onClick={onSettings}>
                            {title}
                        </button>
                    </>
                )}
            </div>
            <nav className="drama-workspace-nav" aria-label={context ? "当前内容导航" : "作品内容"} aria-hidden={context && !context.navigation ? true : undefined}>
                {context
                    ? context.navigation
                    : (
                          [
                              ["overview", "总览", LayoutDashboard],
                              ["script", "剧本大纲", BookOpen],
                              ["assets", "资产库", Folder],
                              ["studio", "分集制作", Film],
                          ] as const
                      ).map(([key, label, Icon]) => (
                          <div className="drama-workspace-nav-item" key={key}>
                              <button type="button" className={stage === key ? "active" : ""} aria-current={stage === key ? "step" : undefined} onClick={() => onStage(key)}>
                                  <Icon size={16} />
                                  <span>{label}</span>
                              </button>
                          </div>
                      ))}
            </nav>
            <div className="drama-workspace-tools">
                {canvas}
                {children}
                <button type="button" className="btn icon-btn" aria-label="制作设置" title="制作设置" onClick={onSettings}>
                    <Settings size={17} />
                </button>
                <Dropdown trigger={["click"]} placement="bottomRight" getPopupContainer={(trigger) => trigger.parentElement!} menu={{ items: tools }}>
                    <button type="button" className="btn icon-btn" aria-label="制作工具" title="制作工具">
                        <Ellipsis size={19} />
                    </button>
                </Dropdown>
                <StudioAccountBar compact />
            </div>
        </header>
    );
}
