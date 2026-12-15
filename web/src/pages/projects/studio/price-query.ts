import { useEffect, useState } from "react";
import { dramaPriceScope } from "@/lib/drama/price-queries";
import { useUserStore } from "@/stores/use-user-store";

export function useDramaPriceScope() {
    return useUserStore(({ user, workspaceContext }) => dramaPriceScope(user?.id, workspaceContext));
}

// The first read starts immediately. Later edits change the query identity
// synchronously, but only a settled selection can start a new price request.
export function useChangingPriceKey(key: string | null) {
    const [settled, setSettled] = useState(key);
    useEffect(() => {
        if (key === null || settled === null) {
            setSettled(key);
            return;
        }
        if (settled === key) return;
        const timer = window.setTimeout(() => setSettled(key), 120);
        return () => window.clearTimeout(timer);
    }, [key, settled]);
    return key !== null && settled !== null && key !== settled;
}
