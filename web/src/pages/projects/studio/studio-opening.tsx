import { useLocation } from "react-router";
import { DramaRouteSkeleton } from "@/components/drama/drama-loading";

export function StudioOpening() {
    const { pathname, search } = useLocation();
    return <DramaRouteSkeleton pathname={pathname} search={search} />;
}
