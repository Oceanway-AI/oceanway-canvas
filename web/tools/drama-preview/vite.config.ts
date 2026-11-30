import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { existsSync, mkdirSync, readFileSync, writeFileSync, createReadStream } from "node:fs";
import { catalog, createSeed, summarize, type PreviewState } from "./seed";

const web = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const dataDir = resolve(web, "../.local/drama-preview");
mkdirSync(dataDir, { recursive: true });
const stateFile = resolve(dataDir, "state.json");
let state: PreviewState = existsSync(stateFile) ? JSON.parse(readFileSync(stateFile, "utf8")) : createSeed();
const save = () => writeFileSync(stateFile, JSON.stringify(state, null, 2));
const donor = process.env.DRAMA_DONOR_ROOT || resolve(web, "../../oceanway-drama");
const media: Record<string, string> = {
    "video-1.mp4": resolve(donor, "apps/web/public/source/creation/home-b-drama-ep-dseRk7I5.mp4"),
    ...Object.fromEntries([1, 2, 3, 4].map((i) => [`image-${i}.jpg`, resolve(donor, `tools/drama-camera/post-assets/frame-${i}.jpg`)])),
};
export default defineConfig({
    root: web,
    plugins: [
        react(),
        {
            name: "native-drama-local-preview",
            configureServer(server) {
                server.middlewares.use(async (req, res, next) => {
                    const url = new URL(req.url || "/", "http://127.0.0.1");
                    const reply = (data: unknown, status = 200, msg = "") => {
                        res.statusCode = status;
                        res.setHeader("Content-Type", "application/json");
                        res.end(JSON.stringify({ code: status === 200 ? 0 : status, data, msg, reason: status === 200 ? undefined : "local_preview_only" }));
                    };
                    if (url.pathname.startsWith("/preview-media/")) {
                        const file = media[url.pathname.slice("/preview-media/".length)];
                        if (!file || !existsSync(file)) {
                            reply(null, 404, "示例素材不存在");
                            return;
                        }
                        res.setHeader("Content-Type", file.endsWith(".mp4") ? "video/mp4" : "image/jpeg");
                        createReadStream(file).pipe(res);
                        return;
                    }
                    if (!url.pathname.startsWith("/api/")) {
                        if (req.headers.accept?.includes("text/html")) req.url = "/tools/drama-preview/index.html";
                        next();
                        return;
                    }
                    try {
                        let raw = "";
                        for await (const chunk of req) raw += chunk;
                        const body = raw ? JSON.parse(raw) : {};
                        const path = url.pathname.slice(4),
                            method = req.method || "GET";
                        if (path === "/resources/access" && method === "POST") {
                            reply({
                                items: body.map((entry: { resourceId: string; variant: string }) => ({
                                    resourceId: entry.resourceId,
                                    access: {
                                        resourceId: entry.resourceId,
                                        url: `/preview-media/${entry.resourceId === "video-1" && entry.variant === "playback" ? "video-1.mp4" : entry.resourceId === "video-1" ? "image-1.jpg" : `${entry.resourceId}.jpg`}`,
                                        requestedVariant: entry.variant,
                                        actualVariant: entry.variant,
                                        delivery: "origin",
                                        issuedAt: new Date().toISOString(),
                                        refreshAt: new Date(Date.now() + 3600_000).toISOString(),
                                        revision: "preview-1",
                                    },
                                })),
                            });
                            return;
                        }
                        if (path === "/dramas/models") {
                            reply(catalog);
                            return;
                        }
                        if (path === "/dramas/asset-schemes") {
                            reply({
                                schemes: [{ mode: "portrait", name: "角色肖像", description: "单张角色形象参考", ratio: "9:16", frameHint: "半身肖像", characterPrompt: "{{角色名称}}，{{角色设定}}" }],
                                scenePrompt: "{{场景名称}}，{{场景设定}}",
                                characterVariables: ["{{角色名称}}", "{{角色设定}}", "{{项目画风}}", "{{画面规则}}"],
                                sceneVariables: ["{{场景名称}}", "{{场景设定}}", "{{项目画风}}", "{{画面规则}}"],
                            });
                            return;
                        }
                        if (path === "/skills/added") {
                            reply({ skills: [] });
                            return;
                        }
                        if (path === "/dramas/estimate") {
                            reply({ episodes: body.chapterCount || 1, shots: 6, images: 4, videos: 3, textCalls: 0, note: "", durationMinutes: 1 });
                            return;
                        }
                        if (path === "/dramas" && method === "GET") {
                            const summary = summarize(state),
                                q = url.searchParams.get("q") || "",
                                status = url.searchParams.get("status");
                            const items =
                                (!q || summary.project.name.includes(q)) && (!status || status === summary.production.status)
                                    ? [
                                          {
                                              project: summary.project,
                                              status: summary.production.status,
                                              stage: "produce",
                                              pauseReason: "",
                                              episodeCount: summary.episodes.length,
                                              doneCount: summary.episodes.filter((e) => e.stage === "done").length,
                                              coverResourceId: "image-1",
                                              coverResourceIds: ["image-1", "image-2"],
                                              aspectRatio: "16:9",
                                              styleName: "东方奇幻",
                                              updatedAt: summary.project.updatedAt,
                                          },
                                      ]
                                    : [];
                            reply({ items, page: 1, pageSize: 24, total: items.length, hasMore: false, statusCounts: { all: 1, paused: 1 } });
                            return;
                        }
                        if (path === "/dramas/drama-preview" && method === "GET") {
                            reply(summarize(state));
                            return;
                        }
                        if (path === "/dramas/drama-preview/cast" && method === "GET") {
                            reply({ cast: state.cast });
                            return;
                        }
                        if (path === "/dramas/drama-preview/takes") {
                            reply({ takes: [], currentResourceId: "" });
                            return;
                        }
                        if (path === "/dramas/drama-preview/jobs") {
                            reply({ jobs: [], total: 0 });
                            return;
                        }
                        if (path === "/dramas/drama-preview/chapters") {
                            reply({ chapters: Object.values(state.episodes).flatMap((e) => e.chapters) });
                            return;
                        }
                        if (path === "/dramas/drama-preview/settings" && method === "PATCH") {
                            Object.assign(state.summary.production.settings, body.settings);
                            save();
                            reply(summarize(state));
                            return;
                        }
                        const episodeMatch = /^\/dramas\/drama-preview\/episodes\/(ep-\d+)(?:\/segments\/(\d+))?$/.exec(path);
                        if (episodeMatch) {
                            const detail = state.episodes[episodeMatch[1]];
                            if (!detail) {
                                reply(null, 404, "示例剧集不存在");
                                return;
                            }
                            if (method === "GET") {
                                reply(detail);
                                return;
                            }
                            if (method === "PATCH" && episodeMatch[2] === undefined && typeof body.title === "string") {
                                detail.episode.title = body.title;
                                save();
                                reply({ episode: detail.episode });
                                return;
                            }
                            if (method === "PATCH" && episodeMatch[2] !== undefined) {
                                if (Object.keys(body).some((key) => !["referenceCastIds", "videoPromptOverride", "added"].includes(key))) {
                                    reply(null, 409, "当前预览暂不支持此操作。");
                                    return;
                                }
                                const segment = detail.segments.find((s) => s.index === Number(episodeMatch[2]));
                                if (!segment) {
                                    reply(null, 404);
                                    return;
                                }
                                if (body.referenceCastIds) {
                                    segment.referenceMode = "custom";
                                    segment.request.references = [
                                        ...body.referenceCastIds.map((id: string) => {
                                            const cast = state.cast.find((c) => c.id === id);
                                            if (!cast) throw new Error("资产不存在");
                                            return { castId: id, kind: cast.kind, name: cast.name, resourceId: cast.imageResourceId, sent: true };
                                        }),
                                        ...segment.request.references.filter((r) => !r.castId),
                                    ].map((r, index) => ({ ...r, label: `参考图${index + 1}` }));
                                    segment.request.header = segment.request.references.map((r) => `${r.label}：${r.name}`).join("\n");
                                }
                                if (typeof body.videoPromptOverride === "string") {
                                    segment.videoPrompt = body.videoPromptOverride || segment.generated;
                                    segment.custom = Boolean(body.videoPromptOverride);
                                }
                                segment.revision++;
                                if (segment.videoResourceId) segment.videoStatus = "stale";
                                detail.episode.finalStale = Boolean(detail.episode.finalResourceId);
                                save();
                                reply({ saved: true });
                                return;
                            }
                        }
                        const castMatch = /^\/dramas\/drama-preview\/cast\/([^/]+)(\/impact)?$/.exec(path);
                        if (castMatch) {
                            if (castMatch[2]) {
                                reply({ segments: 6, episodes: 2 });
                                return;
                            }
                            if (method === "PATCH") {
                                const cast = state.cast.find((c) => c.id === castMatch[1]);
                                if (!cast) throw new Error("资产不存在");
                                Object.assign(cast, body, body.aliases ? { aliasesJson: JSON.stringify(body.aliases) } : {});
                                save();
                                reply({ cast });
                                return;
                            }
                        }
                        const shotMatch = /^\/dramas\/drama-preview\/shots\/([^/]+)$/.exec(path);
                        if (shotMatch && method === "PATCH") {
                            const shot = Object.values(state.episodes)
                                .flatMap((e) => e.shots)
                                .find((s) => s.id === shotMatch[1]);
                            if (!shot) throw new Error("镜头不存在");
                            Object.assign(shot, body);
                            save();
                            reply({ shot });
                            return;
                        }
                        reply(null, 409, "当前预览暂不支持此操作。");
                    } catch (error) {
                        reply(null, 400, error instanceof Error ? error.message : "示例数据操作失败");
                    }
                });
            },
        },
    ],
    resolve: { alias: { "@": resolve(web, "src") } },
    define: { __APP_VERSION__: JSON.stringify("local-ui-preview"), __APP_CHANGELOG__: JSON.stringify("") },
    server: { host: "127.0.0.1", port: 18802, strictPort: true },
    build: { outDir: resolve(dataDir, "build") },
});
