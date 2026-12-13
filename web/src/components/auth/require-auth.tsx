import { DramaRouteSkeleton } from "@/components/drama/drama-loading";
import { appProduct } from "@/lib/app-product";
import { lazy, Suspense, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";
import { FullScreenLoader } from "@/components/ui/aceternity/full-screen-loader";
import { useUserStore } from "@/stores/use-user-store";

const PlatformLoginPanel = lazy(() => import("./platform-login-panel"));

export function RequireAuth({ children, allowAnonymous = false }: { children: ReactNode; allowAnonymous?: boolean }) {
    const location = useLocation();
    const navigate = useNavigate();
    const hydrated = useUserStore((state) => state.hydrated);
    const user = useUserStore((state) => state.user);
    const fallback = appProduct === "drama" ? <DramaRouteSkeleton fullPage /> : <FullScreenLoader />;
    if (!hydrated) return fallback;
    if (!user && !allowAnonymous) {
        return (
            <Suspense fallback={fallback}>
                <PlatformLoginPanel next={location.pathname + location.search + location.hash} onDismiss={() => navigate("/", { replace: true })} />
            </Suspense>
        );
    }
    return children;
}
