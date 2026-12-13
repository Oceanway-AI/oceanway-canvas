import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ChevronRight, CircleUserRound, Clapperboard, FileText, FolderOpen, Grid2X2, Images, Layers, ListVideo, Menu, Palette, Settings, Users, X } from "lucide-react";
import { Link, useLocation } from "react-router";

import { dramaProductModule, dramaProductModules, dramaProductTitle } from "@/lib/drama/product-navigation";
import { appURL } from "@/lib/app-path";
import { useDocumentTitleStore } from "@/stores/use-document-title-store";
import { useUserStore } from "@/stores/use-user-store";
import { SuiteStudioLink } from "@/components/suite/studio-link";
import "./drama/post-tokens.css";
import "./drama/post-shell.css";
import "./drama/host.css";

const icons = { film: Clapperboard, scripts: FileText, restyle: Palette, assets: Images, space: FolderOpen, team: Users, account: Settings };

// Ported from Drama's PostRail/PostShellFrame. Only host routes and account access change.
function DramaRail() {
    const { pathname } = useLocation();
    const active = dramaProductModule(pathname)?.id;
    const [open, setOpen] = useState(false);
    const dialog = useRef<HTMLDialogElement>(null);
    const trigger = useRef<HTMLButtonElement>(null);
    useEffect(() => setOpen(false), [pathname]);
    useEffect(() => {
        if (open && !dialog.current?.open) dialog.current?.showModal();
        else if (!open && dialog.current?.open) dialog.current.close();
    }, [open]);
    const navigation = (
        <nav aria-label="工作台模块">
            <Link to="/drama" className={`pw-nav ${pathname.replace(/\/+$/, "") === "/drama" ? "is-active" : ""}`} aria-current={pathname.replace(/\/+$/, "") === "/drama" ? "page" : undefined} onClick={() => setOpen(false)}>
                <Grid2X2 size={19} strokeWidth={1.6} aria-hidden />
                <span>首页</span>
            </Link>
            {dramaProductModules.map((item) => {
                const Icon = icons[item.id as keyof typeof icons];
                return (
                    <Link key={item.id} to={item.path} className={`pw-nav ${active === item.id ? "is-active" : ""}`} title={item.title} aria-label={item.title} aria-current={active === item.id ? "page" : undefined} onClick={() => setOpen(false)}>
                        <Icon size={19} strokeWidth={1.6} aria-hidden />
                        <span>{item.title}</span>
                    </Link>
                );
            })}
        </nav>
    );
    return (
        <>
            <button ref={trigger} type="button" className="post-mobile-navigation" aria-label="打开主导航" aria-expanded={open} onClick={() => setOpen(true)}>
                <Menu size={19} />
            </button>
            <aside className="post-studio-rail">
                <Link to="/drama" className="post-rail-logo" aria-label="OceanWay Drama 首页">
                    <img src={appURL("/brand/drama/oceanway-ai-symbol-current.svg")} alt="OceanWay" />
                </Link>
                {navigation}
            </aside>
            <dialog
                ref={dialog}
                className="pw-navigation post-navigation"
                aria-label="主导航"
                onCancel={() => setOpen(false)}
                onClose={() => {
                    setOpen(false);
                    trigger.current?.focus({ preventScroll: true });
                }}
            >
                <header>
                    <strong>drama.</strong>
                    <button type="button" aria-label="关闭主导航" onClick={() => setOpen(false)}>
                        <X size={19} />
                    </button>
                </header>
                {navigation}
            </dialog>
        </>
    );
}

export default function DramaLayout({ children, workspace = false, production = false }: { children: ReactNode; workspace?: boolean; production?: boolean }) {
    const { pathname } = useLocation();
    const current = dramaProductModule(pathname)?.title || (pathname.replace(/\/+$/, "") === "/drama" ? "首页" : dramaProductTitle(pathname).replace(" · Drama", ""));
    const user = useUserStore((state) => state.user);
    const tasksEnabled = useUserStore((state) => state.features.taskCenterEnabled);
    const setTitle = useDocumentTitleStore((state) => state.setPageTitle);
    useLayoutEffect(() => setTitle(dramaProductTitle(pathname)), [pathname, setTitle]);
    useLayoutEffect(() => () => setTitle(""), [setTitle]);
    const scroll = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        scroll.current?.scrollTo(0, 0);
    }, [pathname]);

    if (production) {
        return (
            <div className="drama-product-root drama-production-shell" data-ow-product="drama" data-ow-profile="post-studio" data-ow-workspace>
                <div className="drama-workspace-host">{children}</div>
            </div>
        );
    }

    return (
        <div ref={scroll} className="drama-product-root" data-ow-product="drama" data-ow-profile="post-studio" data-ow-workspace={workspace || undefined}>
            <div className="pw-shell">
                <DramaRail />
                <main className="pw-main">
                    <div className="pw-context">
                        <span>创作工作台</span>
                        <ChevronRight size={12} aria-hidden />
                        <strong>{current}</strong>
                        <div className="pw-context-spacer" />
                        {tasksEnabled ? (
                            <Link to="/tasks" aria-label="任务中心" className="drama-header-tasks">
                                <ListVideo size={14} aria-hidden />
                                <span>任务</span>
                            </Link>
                        ) : null}
                        <Link to="/drama/account" className="drama-account-trigger" aria-label="账户">
                            <CircleUserRound size={16} aria-hidden />
                            <span>{user?.displayName || user?.username || "账户"}</span>
                        </Link>
                    </div>
                    {workspace ? <div className="drama-workspace-host">{children}</div> : children}
                    {!workspace ? (
                        <footer className="pw-footer">
                            <span>OCEANWAY / DRAMA</span>
                            <SuiteStudioLink>
                                Studio <ChevronRight size={12} aria-hidden />
                            </SuiteStudioLink>
                        </footer>
                    ) : null}
                </main>
            </div>
        </div>
    );
}
