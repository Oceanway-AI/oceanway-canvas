# 原生漫剧工作台技术接手说明

> 2026-12-08：用户要求撤销 PR #44。本次回退恢复其合并前的短剧业务源码；本文保留原交付证据，仅适用于固定历史提交 `ee803acb`，不代表当前 main 或运行环境。回退范围见 [回退记录](../revert-pr44-20261208/README.md)。

核对日期：2026-12-01。本文为已交付源码的代码地图和运行交接说明，关联 `WP-STUDIO-021`，不新增业务规范。

## 一句话说明

**业务基础使用 `oceanway-canvas` 原生短剧模块，界面和交互适配用户认可的 `oceanway-drama` 漫剧工作台。** 后续在 Canvas 继续开发和联调。

UI 已通过 [PR #44](https://github.com/Oceanway-AI/oceanway-canvas/pull/44) 合入 `main`，对应提交 `ee803acb84438f13d1e30464321dc96923980502`。正式短剧入口及真实生成链路尚未在本轮启用或验收。

## 已经交付的内容

- 直接改造真实 `web/src/pages/projects/` 页面：项目首页、创建、剧本、资产库、分集总览、单集视频工作台、分镜、成片、设置及相关弹层。
- 还原分集卡片悬停展开、当集剧本与资产预览、分类资产栏、提示词放大/复制、非模态剧本浮窗、播放器及可调整的三栏和底部片段区。
- 采用原生章节解析、分集、镜头、片段、提示词、模型目录、任务及资产 API。后端源码、正式路由注册、依赖锁未为换皮修改。
- 增加前端资产匹配：全剧或当前片段匹配现有资产，补齐 @ 引用和提示词，经原更新 API 保存。已有引用、造型和上传资源身份保留；重名选择、重复执行和部分失败处理见实现及专项测试。
- 去掉全局暂停和样片审阅墙，各阶段自由进入和编辑；高级选项折叠保留。新建项目采用原生 `reviewMode=auto`、`videoContinuity=parallel`；旧项目只在显式生成前读取设置并按需切换 auto，进入页面不触发写入。

因此交付包含 UI、交互和少量前端辅助逻辑，不只是 CSS。创作流程仍按 Canvas 执行：批量处理当前所选章节，不加入来源工作台的导演级/专业级二次分镜步骤。原生首次默认选前十章的规则保留，不能把所选章节描述为已经处理全书。

`DramaSegment` 是一段视频，内部可以包含多个镜头。后续沿此粒度编辑提示词、绑定参考和生成视频，保持原生数据关系。

## 先拿到正确版本

在自己的干净 Canvas 检出中执行：

```sh
git fetch origin main
git switch main
git pull --ff-only origin main
git merge-base --is-ancestor ee803acb84438f13d1e30464321dc96923980502 HEAD
```

最后一条退出码为 0，只证明历史合并提交在祖先链中；发生回退后不能据此判断当前 UI 仍存在。复现本文应独立检出固定 `ee803acb`，不要改变当前主线。若自己已有未提交工作，先保留该工作，另开检出核对。

来源 UI 仓库固定参考为 `Oceanway-AI/oceanway-drama` 的 `73f7d7ecaf770a9680e874d6e997943bc139e8c9`；Canvas 改造前基线为 `96d83a6b05843478168b6d156fdfe9eb4f468148`。正式产品继续维护 Canvas，来源仓库仅供视觉对照及开发预览的示例媒体。

## 先复现已确认的界面

按 [本机预览说明](https://github.com/Oceanway-AI/oceanway-canvas/blob/ee803acb84438f13d1e30464321dc96923980502/web/tools/drama-preview/README.md) 准备同级 `oceanway-drama/`，从 Canvas 的 `web/` 执行：

```powershell
bun install --frozen-lockfile
# 来源仓库不在默认同级位置时，填写它的实际绝对路径。
$env:DRAMA_DONOR_ROOT = (Resolve-Path '../../oceanway-drama').Path
bun run vite --config tools/drama-preview/vite.config.ts
```

- 项目/分集：<http://127.0.0.1:18802/projects/drama-preview>
- 单集工作台：<http://127.0.0.1:18802/projects/drama-preview/e/ep-1>

此入口直接加载产品 React 页面，通过隔离 HTTP 示例数据复现交互。编辑保存于忽略的 `.local/drama-preview/state.json`；共享预览中保留已有用户编辑。图片和视频为既有示例媒体，真实生成、上传、新建等未支持操作返回 409。

正式应用使用正常 `application.tsx` / `router.tsx` 及原生 API；`tools/drama-preview/` 的路由和数据服务只用于开发验证，不作为正式数据源。

## 代码从哪里看

以下路径均相对 Canvas 仓库根目录。

| 要接手的部分 | 入口 |
| --- | --- |
| 首页、创建、项目导航 | `web/src/pages/projects/index.tsx`、`create.tsx`、`detail.tsx` |
| 分集卡片与悬停展开 | `web/src/pages/projects/studio/episode-overview.tsx`、`episode-card-preview.tsx` |
| 视频工作台与三栏布局 | `web/src/pages/projects/studio/episode-console.tsx`、`console-layout.tsx` |
| 资产、提示词参考、播放器、剧本浮窗 | `web/src/pages/projects/studio/panels.tsx`、`segment-references.tsx`、`console-player.tsx`、`script-window.tsx` |
| 分镜、成片与高级选项 | `web/src/pages/projects/studio/storyboard.tsx`、`final-view.tsx`、`advanced-section.tsx`、`web/src/pages/projects/step-settings.tsx` |
| 皮肤样式 | `web/src/pages/projects/drama.css`、`drama-workbench.css` |
| 资产自动匹配 | `web/src/lib/drama/asset-match.ts`、`asset-prompt.ts`；交互入口 `web/src/pages/projects/studio/asset-match-dialog.tsx` |
| 原生 API 和类型 | `web/src/services/api/drama.ts`；通用请求入口 `web/src/services/api/request.ts` |
| 原生后端路由 | `backend/internal/handler/project.go` 的 `RegisterProjectRoutes`、`drama_routes.go` 的 `registerDramaRoutes` |
| 原生业务、编排和生成 | `backend/internal/app/drama_service.go`、`drama_orchestrator.go`、`drama_dispatch.go`、`drama_segment_video.go`、`drama_editing.go` |
| 当前正式应用注册与能力返回 | `backend/cmd/server/main.go`、`backend/internal/handler/studio_api.go` |

## 正式业务接续顺序

**接手重点是把现有页面与原生短剧业务在正式 Studio 环境联通。** 本轮没有证明所有旧短剧执行路径已经适配当前 Platform，不能只打开一个开关就当作完成。

1. **核对正式入口。** `backend/cmd/server/main.go` 调用 `RegisterStudioAPI`；该函数当前没有调用 `RegisterProjectRoutes`，原生 `/dramas` 实现存在但尚未挂入此入口。`studio_api.go` 的 `studioFeatures` 仍强制 `ShortDramaEnabled=false`；前端 `web/src/router.tsx` 中 `/projects`、`/projects/new`、项目详情及单集页受 `RequireFeature` 管理。通用功能配置的默认值不能覆盖此正式能力返回。技术需要一并接续路由、能力返回和相应测试。这是换皮前已有的应用开放状态，区别于创作页面内部的自由导航。
2. **核对原生依赖。** 沿原 `/dramas` API 逐项核对项目归属、模型目录、提示词、任务、素材上传/采用/访问和结果保存，复用现有 Platform 身份及模型执行边界。原生调度与 worker 是否已经适配现行平台，需要以真实调用确认；发现差异后在既有实现补齐。不要将预览数据处理器复制成业务服务。
3. **准备真实环境。** 按根目录 `.env.example` 和本仓运行手册配置 PostgreSQL、Redis 及 `STUDIO_*`。宿主机数据使用明确的 `CANVAS_BACKEND_DATA_DIR`，真实测试采用独立数据范围；数据库专项使用 `CANVAS_TEST_POSTGRES_DSN` 独立 schema。环境变量的实际值由环境负责人交接，文档与浏览器不放密钥。
4. **跑一条完整创作链。** 从真实登录、新建/导入、批量所选章节解析，到分集/分镜/提示词、资产匹配与 @ 保存、图片/视频生成、结果播放及成片；核对刷新、关页重开和任务运行期间再次进入的恢复结果。已存在提示词的集应直接进入工作台，保持原生片段粒度，不额外引入逐集确认分镜流程。
5. **复验并开放。** 对后端接续做专项和必要集成测试，再在正式入口复验已确认的 UI/交互。按现行发布流程启用和部署，记录运行版本及真实结果；当前文档仅交接这项后续工作，没有执行它。

## 接续时要保留的体验

以 [设计验收](../../../design-qa.md) 和 `screenshots/all-compare-*.jpg`、`screenshots/all-focus-*.jpg` 为对照。保持分集卡片悬停展开、分类资产栏、提示词放大与复制、可操作底层页面的剧本浮窗、播放器和可调整分栏；原生独有功能沿同一视觉样式适配。

阶段可以自由导航、编辑；后台任务状态不锁住整个工作台。高级功能收起后仍保留原值和入口。技术字段、内部阶段枚举和调度说明留在工程记录中，产品界面只显示创作所需信息及有效错误反馈。

## 已有证据与尚未覆盖

| 范围 | 已核实结果 |
| --- | --- |
| 本机 UI | 真实 React 页面 + 隔离 HTTP 夹具；交互、深浅主题及多尺寸对照见 `design-qa.md` 和本目录截图 |
| 前端完整检查 | Linux / Bun 1.3.9；干净提交 `9fabc6aa56065d8d78d82af58c5ea46e542b700f` 执行 `bun scripts/verify-before-push.mjs --jobs 2`，**共4项，失败0项，用时131.9s**；format、typecheck、lint、test通过，主测试集3286 pass / 0 fail |
| 检查源码与合并源码 | PR #44 合并提交的 `web/`、`backend/` 与上述已验源码无差异；后续提交只增加证据 |
| 远程 CI / 部署 | 合并后查询没有 Actions 运行记录；没有据此认定远程 CI 通过或发生部署 |
| 未覆盖 | 真实短剧身份/账务/生成、PG/Redis、多用户并发、上传、worker恢复及生产；本轮无后端和previs改动，对应检查未运行；支付插件双架构未覆盖 |

当前工程结果以 [merge-checks.json](merge-checks.json) 为准；旧 Windows 失败批次作为历史保留。维护者推送后续代码前按根 `AGENTS.md` 重新执行适用检查。

## 规范与交接位置

沿用 Docs 中 `PDOC-STUDIO-03-002` v2.5、`FS-STUDIO-002` v1.4、`REV-STUDIO-005` v1.4、`WP-STUDIO-021` v1.4 和 `PROC-STUDIO-021-001` v1.4。本轮源码说明对应 `DU-T06 / TC-DU-11` 工程交接，不改变需求与验收定义。

Docs 的这些修订目前仍在本地工作树，尚未提交/发布；共享 Docs 存在另行登记的检查失败，不能假定远端已有最新规范。规范接手时由文档维护者提供上述确切版本及后续发布提交。已发布到代码仓的 UI 源码、[交付记录](README.md)、[预览说明](https://github.com/Oceanway-AI/oceanway-canvas/blob/ee803acb84438f13d1e30464321dc96923980502/web/tools/drama-preview/README.md)、[设计验收](../../../design-qa.md) 和实际证据可以直接使用。

本次交接类型为源码交付接续说明；已读 BDOC-03-002、项目入口及 oceanway-devops 开发与交付步骤，检索 registry 与原生工作台/原 WP 后复用既有 ID。下一动作由接手技术沿本页“正式业务接续顺序”推进，在原规范体系记录实际联调范围和结果。
