import { useUserStore } from "@/stores/use-user-store";

function projectScope(state: ReturnType<typeof useUserStore.getState>) {
    return JSON.stringify([state.user?.id, state.workspaceContext?.workspaceId, state.workspaceContext?.membershipGeneration]);
}
export function workspaceProjectScope() {
    return projectScope(useUserStore.getState());
}
export function useWorkspaceProjectScope() {
    return useUserStore(projectScope);
}
export function assertProjectScope(scope: string) {
    if (workspaceProjectScope() !== scope) throw new DOMException("项目空间已切换", "AbortError");
}
