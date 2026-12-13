import { ArrowRight, BookOpen, Clapperboard, FolderOpen, Images, Palette, Settings, Users } from "lucide-react";
import { Link, useLocation } from "react-router";

import { dramaProductModule, type DramaProductModule } from "@/lib/drama/product-navigation";
import { DramaDiscoveryHome } from "./discovery-home";
import "./product-framework.css";

const moduleIcons = { film: Clapperboard, scripts: BookOpen, restyle: Palette, assets: Images, space: FolderOpen, team: Users, account: Settings };

function ModulePage({ module }: { module: DramaProductModule }) {
    const ready = Boolean(module.entry);
    const Icon = moduleIcons[module.id as keyof typeof moduleIcons];
    return (
        <>
            <header className="pw-page-heading">
                <div>
                    <span className="pw-eyebrow">OCEANWAY / DRAMA</span>
                    <h1>{module.title}</h1>
                    <p>{module.summary}</p>
                </div>
            </header>
            <section className="drama-product-empty">
                <Icon size={28} strokeWidth={1.4} aria-hidden />
                <h2>{ready ? module.title : `${module.title}暂未开放`}</h2>
                {!ready ? (
                    <>
                        <p>{module.id === "scripts" ? "目前可以在影视项目中导入、编辑和保存剧本。独立剧本工作区将分批开放。" : module.id === "team" ? "当前使用个人空间。团队协作将分批开放。" : "视频转绘流程将分批开放。可以先继续已有影视项目。"}</p>
                        <Link className="drama-product-entry" to="/drama/film">
                            {module.id === "scripts" ? "进入影视项目编辑剧本" : "返回我的影视项目"}
                            <ArrowRight aria-hidden />
                        </Link>
                    </>
                ) : null}
                {module.entry ? (
                    <Link className="drama-product-entry" to={module.entry.path}>
                        {module.entry.label}
                        <ArrowRight aria-hidden />
                    </Link>
                ) : undefined}
            </section>
        </>
    );
}

export default function DramaProductPage() {
    const { pathname } = useLocation();
    const module = dramaProductModule(pathname);
    const home = pathname.replace(/\/+$/, "") === "/drama";
    return (
        <div className="pw-home drama-product-page">
            {!home ? (
                <Link to="/drama" className="drama-product-breadcrumb">
                    Drama
                </Link>
            ) : null}
            {home ? (
                <DramaDiscoveryHome />
            ) : module ? (
                <ModulePage module={module} />
            ) : (
                <section className="drama-product-empty">
                    <h1>页面未找到</h1>
                    {
                        <Link className="drama-product-entry" to="/drama">
                            返回 Drama
                            <ArrowRight aria-hidden />
                        </Link>
                    }
                </section>
            )}
        </div>
    );
}
