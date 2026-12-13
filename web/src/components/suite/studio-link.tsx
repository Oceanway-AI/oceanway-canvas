import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { siteURL } from "@/lib/site-url";
import { appProduct } from "@/lib/app-product";

export function SuiteStudioLink({ children, className, canvas = false, onClick }: { children: ReactNode; className?: string; canvas?: boolean; onClick?: () => void }) {
    const path = canvas ? "/canvas" : "/projects";
    const external = appProduct !== "studio";
    const navigation = useQuery({ queryKey: ["site-url", "studio", path], queryFn: () => siteURL("studio", path), enabled: external, retry: false });
    if (!external)
        return (
            <Link to={path} className={className} onClick={onClick}>
                {children}
            </Link>
        );
    if (!navigation.data)
        return (
            <span className={className} aria-disabled title={navigation.error ? "Studio 入口暂不可用" : "正在读取 Studio 入口"}>
                {children}
            </span>
        );
    return (
        <a href={navigation.data} className={className} onClick={onClick}>
            {children}
        </a>
    );
}
