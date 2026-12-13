import { afterEach, expect, test } from "bun:test";
import { QueryClient } from "@tanstack/react-query";
import { dramaKeys } from "../src/lib/drama/drama-query-keys";
import { useUserStore } from "../src/stores/use-user-store";
import type { StudioWorkspaceContext } from "../src/services/api/studio-workspace";

const original = useUserStore.getState();
afterEach(() => useUserStore.setState(original));
function select(actor: string, workspaceId: string) {
    useUserStore.setState({ user: { id: actor, username: actor, displayName: actor, status: "active" }, workspaceContext: { workspaceId } as StudioWorkspaceContext });
}

test("identical project ids cannot read another actor or payment workspace cache", async () => {
    const client = new QueryClient();
    select("alice", "personal-a");
    const a = dramaKeys.episode("same-project", "same-episode");
    client.setQueryData(a, { text: "alice script" });
    select("bob", "personal-b");
    const b = dramaKeys.episode("same-project", "same-episode");
    expect(client.getQueryData(b)).toBeUndefined();
    client.setQueryData(b, { text: "bob script" });
    select("alice", "team-a");
    expect(client.getQueryData(dramaKeys.episode("same-project", "same-episode"))).toBeUndefined();
    await client.invalidateQueries({ queryKey: dramaKeys.resource("same-project") });
    expect(client.getQueryState(a)?.isInvalidated).toBe(false);
    expect(client.getQueryState(b)?.isInvalidated).toBe(false);
    select("alice", "personal-a");
    expect(client.getQueryData(dramaKeys.episode("same-project", "same-episode"))).toEqual({ text: "alice script" });
    client.clear();
});

test("a delayed query result remains in its captured identity cache", async () => {
    const client = new QueryClient();
    select("alice", "personal-a");
    const a = dramaKeys.summary("same-project");
    let finish!: (value: string) => void;
    const pending = client.fetchQuery({
        queryKey: a,
        queryFn: () =>
            new Promise<string>((resolve) => {
                finish = resolve;
            }),
    });
    select("bob", "personal-b");
    const b = dramaKeys.summary("same-project");
    finish("alice response");
    await pending;
    expect(client.getQueryData(a)).toBe("alice response");
    expect(client.getQueryData(b)).toBeUndefined();
    client.clear();
});
