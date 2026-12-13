import { createServer } from "node:http";

const user = { id: "101", username: "framework-preview", displayName: "框架预览", status: "active" };
const features = { shortDramaEnabled: true, ecommerceEnabled: false, nativeWorkspaceDraftsOnly: true, taskCenterEnabled: true };
const workspace = { userId: user.id, workspaceId: "personal-101", workspaceKind: "personal", workspaceName: "个人空间", membershipGeneration: 0, supported: true };
const empty = { items: [], tasks: [], models: [], assets: [], projects: [], folders: [], executions: [], hasMore: false, total: 0 };
const responses = new Map([
    ["/api/auth/session", { user, provider: "platform", features, runtimeLimits: { activeTaskLimit: 5, resourceUploadMB: 50 } }],
    ["/api/features", { features }],
    ["/api/auth/workspace-context", workspace],
    [
        "/api/auth/account-summary",
        {
            ...workspace,
            displayName: user.displayName,
            membership: { state: "none" },
            benefits: { state: "ready", items: [] },
            spending: { state: "ready" },
            capabilities: { can_read_finance: false, can_purchase: false },
            balance: { state: "unavailable", kind: "unavailable" },
            applications: [],
        },
    ],
    ["/api/model-catalog", { source: "platform", catalogRevision: "framework-fixture", models: [], channels: [], hasMore: false }],
    ["/api/model-catalog/summaries", { source: "platform", catalogRevision: "framework-fixture", models: [], channels: [], hasMore: false }],
    ["/api/public/appearance", { appearance: { brandName: "OceanWay", logoConfigured: false } }],
    ["/api/user-data/snapshot", { projects: [], assets: [] }],
    ["/api/auth/workspaces", { userId: user.id, items: [{ id: workspace.workspaceId, name: workspace.workspaceName, kind: "personal", membershipGeneration: 0, supported: true }] }],
]);

// Explicit loopback-only UI fixture. Successful reads contain synthetic data.
createServer((request, response) => {
    const url = new URL(request.url || "/", "http://127.0.0.1:18844");
    const allowed = request.method === "GET" || (request.method === "POST" && url.pathname === "/api/auth/session");
    response.writeHead(allowed ? 200 : 409, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
    response.end(JSON.stringify(allowed ? { code: 0, data: responses.get(url.pathname) || empty, msg: "" } : { code: 409, data: null, msg: "框架预览暂未开放此操作" }));
}).listen(18844, "127.0.0.1", () => console.log("Drama framework fixture at http://127.0.0.1:18844"));
