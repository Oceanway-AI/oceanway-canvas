import { useLayoutEffect } from "react";
import { create } from "zustand";
import type { ThemeName } from "./use-theme-store";

// A route presentation never changes the user's saved appearance preference.
export const useWorkspaceThemeScopeStore = create<{ theme?: ThemeName }>(() => ({}));

export function useWorkspaceThemeScope(theme?: ThemeName) {
    useLayoutEffect(() => {
        useWorkspaceThemeScopeStore.setState({ theme });
        return () => useWorkspaceThemeScopeStore.setState({ theme: undefined });
    }, [theme]);
}
