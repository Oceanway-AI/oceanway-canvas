<!-- oceanway:governance:start -->
<!-- OceanWay project: oceanway-canvas -->
## OceanWay 项目协作规范

开工与恢复先读[文档治理规范](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-002_文档归属修订与交付状态规范.mdx>)、[本项目文档入口](<../operations/oceanway-docs/content/docs/03_项目/oceanway-canvas/index.mdx>)和 [oceanway-devops 统一技能](<../operations/oceanway-docs/governance/skills/oceanway-devops/SKILL.md>)。记录本次任务类型、已读步骤、PRD／FS／WP 与采用版本、实际证据和下一动作。链接以当前工程根目录为基准，路径不可读时定位本环境的 Docs checkout 并运行接入诊断。

1. 新需求先检索项目功能索引、`state/registry.json`、原名称和替代／修订关系，记录复用、修订、替代或新建结论。已有功能沿原 PRD／FS 的稳定 ID 维护。
2. PRD 写目标与范围，FS 写规则与验收，WP 写本轮任务与完成条件，过程记录写具名事实。正文使用项目总览、功能、交付、工程与运行、历史五类目录，共享合同引用唯一维护入口。
3. 追加、修改、删除同步原规范版本、验收映射和修订记录，核对消费者、数据、在途任务及旧结果的重验。已明确并获授权的任务持续推进，待决项关联受影响任务和所需决定。
4. 测试按 [BDOC-03-005](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-005_AI辅助测试与质量验证规范.mdx>) 维护大纲、用例 ID／版本、覆盖、实际批次、缺陷和重验。AI 用例预期以已确认 FS 为依据，结果引用实际工具证据，未执行项如实登记。
5. 资源、构建、CI/CD、部署与运行按 [BDOC-03-006](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-006_资源构建部署与运行规范.mdx>) 核对制品摘要、配置与数据版本、现场状态、并发、中断接续、迁移恢复及交接。操作采用当前任务授权和本工程环境规则。
6. 开源改造及上游更新按 [BDOC-03-007](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-007_开源项目接入与持续维护规范.mdx>) 保留来源与使用依据、原版证据、目标差异和维护安排。共同交付按 [BDOC-03-003](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-003_跨项目交付结构与流转规范.mdx>) 关联总包、工程子范围及实际版本组合。
7. 获准执行基线使用 Accepted，过程事实使用 Recorded。完成阶段及时更新 WP 的 `progress`、已完成项、`status_reviewed`、`status_evidence` 与结论范围，核对完成工作遗留的 Proposed。关联 WP 按阶段运行 start／close，满足本轮完成定义后登记 done。无 WP 的独立评估按具名记录交接。
8. Docs 集中维护需求、功能与架构规范，代码仓维护源码说明、运行手册、脚本和脱敏原始证据。交付列明源码、规范、契约、用例、制品、环境、结果与剩余项。批次进展写入关联记录，AGENTS.md 维护长期工程规则。
9. Docs 修改在 main 保留已有工作，依次运行 `pnpm docs:redirects`、`pnpm docs:test`、`pnpm docs:registry`、`pnpm docs:check`，核对后提交并立即推送 `origin main`。代码仓提交、PR 和发布采用本工程现行规则。
10. 新建或接手项目时核对本文件、工程职责、真实命令与运行位置。成员接入及更新按 [BDOC-03-004](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/BDOC-03-004_团队技能接入与文档实操手册.mdx>) 执行 agents 检查、doctor 和实际会话演练。流程调整或发现缺口时同批修订共享技能、模板与检查，记录实际生效的仓库提交和范围。

模板及填写规则见 [BDOC-04-001](<../operations/oceanway-docs/content/docs/01_组织与品牌/04_文档模板/01_通用与决策/BDOC-04-001_通用元数据模板.mdx>)。本节随共享技能维护，工程专属规则写在后续章节，并核对适用的子目录指令。
<!-- oceanway:governance:end -->

# AGENTS.md

## Drama 与 Studio 并行开发

`Oceanway-AI/oceanway-canvas` 的 `main` 是共同源码基线。沿 Docs 的 PRD-SUITE-001、FS-SUITE-001、DEV-X-01-018 和 WP-SUITE-001 协作。产品分工决定修改范围，发布版本看各环境的实际部署记录。

### 先按调用方确定归属

下表前端路径相对 `web/src/`，后端路径相对 `backend/internal/`。先查路由、导入、服务调用和相邻测试。多个产品消费的代码按共享处理，测试随被测行为归属。

| 负责范围 | 页面和交互 | 服务和数据 |
| --- | --- | --- |
| Drama 会话 | 影视项目、制作页、分集、影视画布适配。包括 `pages/drama/`、`pages/projects/` 内影视页面（含 `original/`、`studio/`）、`components/drama/`、`lib/drama/`、`pages/canvas/drama-workspace.tsx` | `services/api/drama*.ts`、`production/`、`handler/drama*.go`、`app/{drama*,studio_drama*,cloud_agent_drama*}.go` 中的影视规则。制作页、画布、Agent 共用领域命令和数据 |
| Studio 会话 | 通用项目目录、详情、创作入口和自由画布入口。包括 `pages/studio/` 及 `pages/create/` 中仅由 Studio 使用的交互 | 仅 Studio 消费的页面查询、展示适配和测试。项目读写、工作区身份、画布保存沿共同服务 |
| 共享模块 | `router.tsx`、`lib/app-product.ts`、公共布局和主题、原生画布组件、算法及状态、模型选择、资产、任务、Agent 公共界面 | `services/api/{request,suite,workspace-projects}.ts`、`app/suite*.go`、`platformintegration/`、通用 Agent、素材、计费、队列、权限、模型与迁移。依赖锁、构建、CI 和根规范也由一方统筹 |

`pages/projects/studio/console-layout.tsx` 是 Drama 制片台，`pages/studio/project-detail.tsx` 是 Studio 项目页。后端 `studio_*` 前缀也用于公共服务。改影视参考图展示归 Drama，改原生参考图上限或素材保存需核对全部消费者。Platform 的模型供给、授权与价格由 `oceanway-platform` 维护，涉及其合同需单独登记提供方和消费方版本。

### 一个任务一个分支，一个会话一个工作区

1. 开工或恢复先查 `git remote -v`、`git status -sb`、`git worktree list` 和 `git rev-parse HEAD`。核对组织仓、分支、目录、基线及未提交修改。不设长期产品分支。功能用 `feat/drama-<任务>`、`feat/studio-<任务>`，修复用 `fix/<产品>-<任务>`，共享改动用 `feat/shared-<任务>` 或 `fix/shared-<任务>`。
2. 新任务先 `git fetch origin main`，从同一主线用 `git worktree add --no-track -b <任务分支> <新目录> origin/main`。预建目录先核对与主线的差异，无本地提交或修改时可 `git merge --ff-only origin/main`。在 Codex 分别打开各自仓库根目录。只编辑和暂存本人任务的文件，不切换、清理或代提其他工作树。合入后可在自己的干净目录从最新主线再开短分支。清理前核对已合入、无修改及会话已结束。
3. 涉及共享代码时先在另一工作树只读核对 `git status --short` 和 `git diff --name-only origin/main...HEAD`。同一共享文件由一个会话负责。可由任一方接手，无需常驻第三会话。把公共改动拆为独立提交，跨任务共用时先集成共享分支，再让两侧同步并复验。另一方先做不相交部分，不复制实现或覆盖冲突。
4. 同一共享文件、Docs 写入、主线合入和同一环境切换各自串行。两个会话可在 Canvas 的 `git rev-parse --path-format=absolute --git-common-dir` 所指目录中用 `mkdir` 分别占用 `ow-shared`、`ow-docs`、`ow-main`、`ow-release-<环境>`。成功后登记分支和范围，完成后只释放自己的目录。已占用或中断时先核对交接，不抢占。跨克隆在联合工作包协调。Docs 在自己的 `main` 上更新。
5. 交接写清「产品和任务、分支与提交、改动文件和消费者、已验与未验、环境占用和下一步」。合入前刷新主线，在干净候选上整合最新提交，解决冲突后重验受影响范围，检查 `git diff --check origin/main...HEAD`。按授权依次合入，回读远端 SHA，禁止强推共享分支。

### 验收与发布

- 每个工作区独立安装依赖，隔离端口、缓存、构建目录及 `CANVAS_BACKEND_DATA_DIR`。独立后端隔离 PostgreSQL、Redis 和队列。共用开发 API 时只保留一套服务和 worker，另一会话不得重启服务、迁移或另起消费者。
- 仅改产品页面时验证该产品对应行为。在 `web/` 可按需运行 `bun test ./test/drama-workspace-route.test.ts` 或 `bun test ./test/studio-workspace-entry.test.ts`。共享改动在同一候选上覆盖两侧受影响路径，必要时加 Commerce。画布往返核对同一项目、画布 ID、保存重开与权限，往返定位可用 `bun test ./test/suite-native-canvas.test.ts`。服务端按第 8 节选包和具名用例。规则文档改动验证入口、工作区和命令。
- 默认免费验收，保留作品、手工修改、预算与任务。未获本次授权不得触发真实生成、重试、后处理、启动旧队列或重置共享数据。
- 需构建时在各自 `web/` 用 `VITE_APP_PRODUCT=drama VITE_APP_BASE_PATH=/drama/ bun run build` 或 `VITE_APP_PRODUCT=studio VITE_APP_BASE_PATH=/studio/ bun run build`，个人预览换成已登记的实际基路径。前端可分别选择兼容版本，产品身份由后端核验。共同 API、worker、数据结构变更要核对现网各端兼容性、迁移顺序、在途任务与回退，再统一切换。
- 个人预览、正式测试站、生产分别核对授权。合入源码不自动授权发布。先读 `.github/workflows/`，PR 可触发质量检查，推 `main` 或 `v*` 标签可触发镜像发布。仅在明确允许跳过 CI 时使用 `[skip ci]`，不擅自打标签或手动触发工作流。按环境记录前端和 API 提交、制品摘要、Platform 依赖、配置与数据版本、验证结果和回退点。

## 三站点当前实施基线（2026-12-07）

- 用户已批准收口前四阶段：原规范与唯一源码、共同项目/素材/画布结构、三站路由与 Studio 项目入口、已有影视流程完整归位 Drama。Commerce 完整业务归位留在下一阶段。
- 一个 OAC 工程、一套应用后端和业务库、三个站点页面；三站直接复用画布、任务、素材及 Agent 能力。不再为站点间通信扩展三库 peer、handoff ticket、远端画布 iframe 或互投协议。
- 早期 Studio 影视流程是 Drama 的核心业务实现；旧独立 Drama 仅作为 UI/交互来源，已移植的资产界面保留。主画布归业务项目，Drama 默认整剧主画布和左侧内容定位，多画布为可选扩展。
- 仅本次创建的可丢弃测试夹具可按计划重建。保留已有源码成果、用户数据及其他工作区修改。
- 开发阶段只做受影响行为的最小必要验证；正式生产切换前禁止全量 CI、全仓测试和重复组合回归。不得通过推送意外触发全量 CI。第 8 节规定当前验证方式，优先于下方历史验收记录。

## OceanWay Studio 历史改造边界（2026-11-07）

- 2026-11-08 首发范围：身份、素材、文本/图片/视频、原生 Pi Agent 与画布恢复。其他创作源码保留，未接通能力明确暂不可用；不以全插件/音频/3D 完成阻塞首发。应用侧仅改 backend、web、应用配置与计划，部署文件由协调会话负责；不推送、不部署、不操作远端配置。进度见 [应用侧实施进度](docs/plans/oceanway-studio-application-progress.md)。
- 本仓库是新 OceanWay Studio 的唯一代码基础；保留本项目全部创作功能和自带 Agent。
- 原 Studio 全部放弃，仅复用品牌、Logo、配色、字体等视觉元素；不继承旧业务代码、架构、数据模型、任务机制或历史约束，不迁移旧业务数据。
- OceanWay 独立 Runtime 已放弃，不接入或恢复。保留本项目自带的 Agent 进程/容器。
- 平台层通过服务端 `platformclient` 接入：身份、模型、执行授权、调用、资金及统一素材按实际发布契约改造。普通生成和 Agent 内部模型调用均须覆盖。
- 当前启动入口已强制使用 Platform 身份，已开放身份、画布数据、模型目录、素材 v2 上传/采用/访问、文本/图片/视频与原生 Pi；生成结果直接回填 Platform 素材。公开分享在独立素材授权接通前暂不可用，其他尚未接通入口见 [首发入口合同](docs/plans/oceanway-studio-release-surface.md)。启动必须注入 `STUDIO_*` 配置并保留已登记的 HTTPS Host/Origin，不能直接照下文旧命令启动未配置服务。执行顺序和阶段状态见 [逐步实施计划](docs/plans/oceanway-studio-implementation.md)，验证与配置边界见 [首批实施记录](docs/plans/oceanway-studio-first-milestone.md)。下文描述的自有账号、渠道、积分、支付和供应商直连是上游现状，不能作为继续保留第二套平台能力的目标要求。
- 需求见 [新 Studio 改造需求](docs/design/oceanway-studio-replacement.md)。后续发布必须使用 OceanWay 自有仓库与制品，安装器和在线更新不能切回未改造上游。本节与下文冲突时以本节及用户最新指令为准。

本文件是影策仓库中 AI、自动化工具和协作者的工作约定。用户当前任务优先于本文件；本文件优先于个人习惯。所有结论应能回溯到代码、配置、测试、日志或文档，不用历史印象替代现状。

## 1. 项目边界

影策（`ddcat-ai/open-ai-canvas`）是面向 AI 影视与短剧创作的工作台，当前仍在快速开发。公开接口、数据结构和部署配置可能直接调整；除非任务明确要求，不为旧字段、旧 API 或旧数据增加兼容层。

仓库由几个边界清晰但可独立运行的单元组成：

| 单元 | 技术栈 | 入口 | 责任 |
| --- | --- | --- | --- |
| `web/` | Vite、React 19、TypeScript、React Router、Ant Design、Tailwind、Zustand、TanStack Query | `web/src/application.tsx`、`web/src/router.tsx` | 工作区 UI、画布交互、浏览器缓存、API 调用和模型协议适配 |
| `backend/` | Go 1.25、Gin、GORM、PostgreSQL、Redis 协调 | `backend/cmd/server/main.go` | 登录、权限、业务 API、任务队列、资源、模型中转和后台管理 |
| `docs/` | Next.js、Fumadocs、MDX | `docs/content/docs/` | 面向用户和开发者的专题文档；构建配置见 `docs/source.config.ts` |

根目录的 `Dockerfile` 构建前端静态镜像；`nginx.conf` 托管 SPA 并代理后端。`docker-compose.dev.yml` 是源码热更新开发编排，根 `docker-compose.yml` 和 `docker-compose.local.yml` 是本地构建运行。服务器默认使用官方 Release 镜像、`docker-compose.deploy.yml`（PostgreSQL、Redis、独立 Agent、迁移服务）和宿主机 Host Updater，详细说明见 [Docker 部署](docs/content/docs/overview/docker.mdx)。

## 2. 开始工作前

### Agent 本地开发

详细说明请参考 [docs/AGENT_LOCAL_DEVELOPMENT.md](docs/AGENT_LOCAL_DEVELOPMENT.md)。

仅在获准启动后使用以下单工作区命令。先按第 7 节设置 `DATABASE_URL`、`REDIS_URL`、`STUDIO_*` 及各站点配置。并行预览须指定独立端口。

```bash
# 1. 安装 Agent runtime 依赖
cd backend/agent-runtime/pi && npm install && cd ../../..

# 2. 启动后端（自动使用嵌入模式）
cd backend
CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug go run ./cmd/server

# 3. 启动前端
cd web && bun run dev
```

本地开发不设置 `YINGCE_AGENT_URL` 时，后端在本进程内启动 Node，无需单独启动 yingce-agent。

生产 Compose 设置 `YINGCE_AGENT_URL` 后只调用 yingce-agent 容器。远程服务失败时不要回退到内嵌进程，否则同一步可能执行两次。不要删除 `yingce-agent/` 或把它从发布流程里撤掉。

---

### 其他本地开发说明

1. 先读取任务涉及的入口、调用方、配置、锁文件和相邻测试；先理解现状，再决定是否抽象或重构。
2. 使用 `rg` / `rg --files` 搜索，优先并行读取相关文件。不要为了“统一风格”改动无关模块、依赖、格式或用户已有修改。
3. 先形成目标边界：页面负责什么、service 负责什么、handler/service/repository 如何分层、数据和错误如何流动。新增 helper 必须消除真实重复或隔离明确协议，不能只透传参数。
4. 检查 `git status --short`。不覆盖、不回滚、不清理非本次产生的变更；不使用 `git reset --hard`、`git checkout --` 或宽范围删除。
5. 手工编辑使用 `apply_patch`；默认使用 ASCII，业务中文或已有 Unicode 文件除外。注释只解释非直观算法、核心入口、安全边界和降级原因。

## 3. 目录职责和依赖方向

### 前端

- `web/src/pages/`：路由页面及页面私有 hook/组件；页面协调流程，不直接拼装后端协议。
- `web/src/layouts/`：路由级布局、全局浮层和页面壳；不要在页面重复设置全局 body 状态。
- `web/src/components/`：真实跨页面复用的 UI 或交互能力；页面私有组件留在页面目录。
- `web/src/services/api/`：业务 API、模型渠道协议、资源 API；不依赖 JSX、路由或 AntD 提示。
- `web/src/services/`：文件、媒体、同步、缓存和生成任务等跨页面副作用。
- `web/src/stores/`：跨页面状态和持久化配置；页面临时状态留在页面，媒体大对象不进 `localStorage`。
- `web/src/lib/`：纯函数、画布算法、协议转换、设计 token 和可独立测试的基础能力。
- `web/src/styles/globals.css`：变量、重置和必要的第三方覆盖；页面样式优先使用现有 token 或页面样式。

### 后端

- `backend/internal/handler/`：HTTP 入参、鉴权上下文、调用 service、返回统一响应；不放业务判断和数据库查询。
- `backend/internal/service/`：稳定导入面。只再导出 `internal/app` 的类型、常量和包级函数（`aliases_*.go`）。handler/cmd 继续 import 本包。
- `backend/internal/app/`：HTTP 组合根和尚未拆出的业务实现。校验、权限、跨域编排从这里进入。画布生成调度仍主要在 `provider.go`；文本 / 图片 / 视频遗留 / 音频 / HTTP / 声明式协议分别在 `provider_text.go`、`provider_image.go`、`provider_video.go`、`provider_audio.go`、`provider_http_client.go`、`provider_protocol.go`。技能库在 `internal/skills`，提示词与风格在 `internal/prompts`，第三方画布导入在 `internal/canvasimport`，画布分享在 `internal/canvas`，资源引用解析在 `internal/assets`，运行时策略/限流/worker 在 `internal/platform`，错误码与通用工具在 `internal/kernel`，出站 SSRF 在 `internal/outbound`，Agent 上下文检查点契约在 `internal/agentcontext`。域包不得 import `internal/service` 或 `internal/app`。
- `backend/internal/repository/`：GORM 查询和持久化；不承载业务策略。
- `backend/internal/model/`：结构、枚举和简单模型方法；不调用外部服务。
- `backend/internal/provider/`：模型供应商能力和协议实现。
- `backend/internal/database/`：数据库连接、迁移和连接池。
- `backend/cmd/`：可执行入口、迁移和启动配置；启动参数不得绕过数据目录约束。

调用链应保持为：`HTTP -> handler -> service（别名）-> app（组合根）-> 业务域包 -> repository/model -> database/resource`；需要模型上游时由域包或 app 进入 `protocol` / `generation` / `outbound`。跨层调用必须有明确理由并补测试。

### Agent、插件和文档

- 修改文档前按顶部治理规范核对归属。需求、功能、架构与交付进度维护在 Docs，本仓 `docs/` 保存源码说明、运行手册与脱敏原始证据。

## 4. 前端 API 和状态合同

### 后端业务 JSON

业务 API 的唯一调用入口是 `web/src/services/api/request.ts` 导出的 `http`：

- 模块写 `http.get/post/put/patch/delete`，由 `http` 解包 `{ code, data, msg, reason }`。不要再写 `request(apiClient.*)`，也不要再 `axios.create`。
- 二进制或非信封响应用 `http.raw`（CSV、诊断包 zip）。
- `apiClient` 只留给拦截器和 `http` 内部；默认 `VITE_CANVAS_BACKEND_URL || "/api"`、`withCredentials: true`，登录 Cookie 不放进 URL。
- `request()` 仍可用于测试信封解包，不是业务模块的调用面。
- 后端成功响应为 `{ code: 0, data: T, msg: string }`；HTTP 200 不等于业务成功，`code !== 0` 必须抛错。失败时用 `ApiError.reason` / `ApiError.code` 判断类型，不要解析 `msg`。错误码见 `web/src/services/api/error-codes.ts` 与 `docs/content/docs/backend/http-api.mdx`。
- OpenAPI 3.0 在 `GET /api/openapi.yaml`。不要从规范生成 TypeScript 客户端来替换 `http` 模块。
- API 模块定义并导出接口类型；页面和 React Query 直接接收解包后的 `data`，不重复访问 `.data.data`。
- 查询参数使用 `compactApiParams` / `serializeApiParams`；取消请求传递 `AbortSignal` 并保留取消语义。
- `FormData` 不手动设置 `Content-Type`，让 Axios 生成 boundary。写路径失败必须向上抛出，不能 `catch { return defaultValue }`。

### 模型渠道和流式请求

- 自定义渠道 URL/Header 仍由 `custom-channel-relay.ts` 的 `channelRequest` 解析；实际发出走 `channel-transport.ts` 的 `createChannelTransport`。image / video / audio 只组协议 payload，不再各自 `axios + channelRequest`。
- 自定义渠道必须由登录态后端 `/api/ai/custom` 中转；重建 headers 时清除 `x-goog-api-key` 和旧的 `X-Canvas-Upstream-Headers`，不得把第三方密钥放入浏览器 URL。
- Provider 特有 payload、响应解包和状态机留在对应 `image.ts`、`video.ts`、`audio.ts`；不要塞进通用 `request.ts`。
- 原始 `fetch` 仅用于媒体 blob/data URL、资源、Worker 或 SSE；必须检查 `response.ok`，传递正确的 `credentials` 和 `signal`。
- 文本任务 SSE 是 `GET /api/tasks/:id/text-events`，游标是递增事件 `id`；断线使用 `Last-Event-ID` 或 `?after=`，不能把任务 ID 当游标。
- 代理只对文本任务和明确的系统模型事件流路径关闭缓冲/缓存/gzip；不要给所有 `/api/` 请求复制长超时和 `proxy_buffering off`。

### 数据、缓存和写路径

- 画布、项目、任务、素材和大 JSON 使用带用户 scope 的 `localforage`；`localStorage` 只保存小型配置、当前 scope 或 UI 偏好。
- 用户切换时隔离 React Query、localforage 和资源缓存；不能让账号之间串数据。
- 后端不可用时的本地缓存是降级，不代表服务端已保存。UI 必须区分“本地缓存成功”和“服务端持久化成功”。
- 生成、激活、审批、权限、删除、上传、配额、账务和密钥相关操作属于强校验写路径；不使用空 ID、默认用户、默认权限或默认额度兜底。
- 素材删除必须先检查项目、画布、任务和其他业务引用；有引用则保留并返回来源，无引用才清理物理对象。物理删除失败不得删除素材记录。

## 5. 后端响应、权限和安全

- Gin 接口统一返回 `{ code, data, msg, reason }`；失败时 HTTP status 和业务 `code` 都应表达真实失败，不把所有错误包装成 200。机器可读原因放在 `reason`，见 `docs/content/docs/backend/http-api.mdx`。
- 所有对象读取、更新、删除都在 service 校验当前用户和资源归属；管理员权限在 service 校验，不依赖前端隐藏按钮。
- 默认拒绝本机、私网和链路本地上游。可信开发主机只能通过 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 精确放行；不要设置“允许全部私网”来绕过 SSRF 防护。
- 用户 API Key 保存在浏览器本地，任务创建时可能提交给自部署后端；只在可信部署和 HTTPS 下使用真实密钥。日志、错误上报、URL、localStorage 和持久任务正文不得写入敏感 URL、Cookie 或 API Key。
- 生产必须配置明确的 `CANVAS_CORS_ORIGINS`，保持 HTTPS，限制数据库、备份、数据目录和 `.settings-key` 权限；默认关闭公开注册。
- 数据库字段或表变化时同步更新 `docs/content/docs/backend/backend-database.mdx`，不能只改 GORM model。

## 6. 画布、UI 和设计系统

- 画布组件、状态、算法分别放在 `web/src/components/canvas/`、`web/src/stores/canvas/`、`web/src/lib/canvas/`。事件忽略选择器必须覆盖 modal、popover、dropdown 等浮层。
- 画布拖拽、连接、缩放和快捷键要考虑 pointer capture、滚轮冒泡、焦点以及 `data-canvas-no-zoom` / `data-canvas-wheel-scroll` 边界。
- 节点和对象名称要有可发现的铅笔入口并支持单击编辑；双击或右键不能是唯一入口。图片节点保持原始比例，面板不能长期遮挡主要画布空间。
- Ant Design 共性主题和控件状态集中在 `web/src/lib/app-theme.ts` / `AppProviders`。自带外壳的产品弹窗用 `AppModal flush`，侧栏用 `AppDrawer`；不要再复制 `padding: 0` 的 Modal styles。内容外壳仍是 `.ant-modal-container`。
- 第三方覆盖限定在具体组件，不新增全局 `.ant-modal-*`、`.dark .ant-switch-*`、`.ant-checkbox-*` 或 Segmented 状态补丁。新增 CSS 前先搜索同名选择器，回到唯一源规则修改。
- 遵循 `docs/ui-design-system.md` 及项目三层 token：Primitive → Semantic → Component。inline style 优先引用 `var(--token-name)`，不要散落颜色、圆角、阴影和层级字面值。
- 主操作、普通选中、Checkbox/Radio、Switch 是不同颜色角色；持久切换使用 `aria-pressed`，`type="primary"` 只表示当前主要命令。尊重 `prefers-reduced-motion`，键盘导航保留 `:focus-visible`。
- 修改既有页面时直接修改真实组件、样式和路由。不得创建独立 HTML 来代替真实页面验证；只有用户明确要求原型或隔离设计稿时才可生成，并放在临时目录或用户指定位置，不得放入 `web/public/` 或产品构建目录。

## 7. 本地开发、部署和数据目录

- 先阅读 `.env.example` 和对应 Compose 文件。宿主机后端开发必须使用 Git 忽略的 `.local/project-workbench-debug`，通过 `CANVAS_BACKEND_DATA_DIR` 显式指定；不要把 `backend/data` 当作开发账号数据库。
- 本地缓存放 `.local/cache`；不要提交数据库、上传文件、`.env`、真实密钥、构建产物或编辑器配置。
- 宿主机开发：`backend/` 运行 `CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug go run ./cmd/server`，`web/` 使用 Bun 和 Vite；不要用 pnpm/npm 覆盖同一套 `node_modules`，也不要提交 `pnpm-lock.yaml` 或 `package-lock.json`。Docker 热更新使用 `docker-compose.dev.yml`；本地构建运行使用 `docker-compose.local.yml`。
- 用户要求“部署到服务器/云服务器/生产环境”且未指定方式时，默认采用 `scripts/install-server-image.sh` + 官方已发布 Release + `docker-compose.deploy.yml` + Host Updater；先确认该 Release 的镜像、更新器二进制和 `SHA256SUMS` 可用，按同一 Release 固定 `CANVAS_IMAGE_TAG` 和 `REPOSITORY_REF`。不要自行简化成 `web/backend` 两容器 SQLite 编排或生成替代 `compose.yml`；用户明确要求源码构建或轻量试运行时才选择对应方案，并说明在线更新边界。GHCR 拉取失败应排查网络、包可见性和认证，不静默切换为不受管源码部署。
- 生产 Compose 使用 `docker-compose.deploy.yml`（PostgreSQL、Redis、migrate、yingce-agent、backend、web）。源码构建可叠加 `docker-compose.build.yml`，但本地镜像不由 Host Updater 管理；`scripts/install-server.sh` 不安装更新器，不能当作在线更新安装入口。公网只暴露 web 的 `CANVAS_HTTP_PORT`（默认 `3000`），backend `8080` 留在 Compose 网络内。
- 诊断已有部署时，依据实际 Compose 文件、容器镜像、数据库驱动、数据挂载和 Host Updater 状态分别报告。源码构建不等于 local，SQLite 不证明使用了 `docker-compose.local.yml`，自定义文件名也不证明采用了任何仓库编排。已有 SQLite/自定义部署须先备份、迁移和验证，再转为受管部署；不要直接覆盖原 Compose 或数据卷。
- 默认不启动 dev server；只有用户明确要求浏览器预览或联调时才启动，并先确认端口、数据目录和现有进程。
- 健康检查只能证明入口可用，不能替代登录、SSE、任务生成和资源访问验证。

## 8. 验证纪律

用户于 2026-12-07 明确要求减少不必要验证。开发阶段只执行与改动直接相关的最小充分检查，正式生产切换前不运行全量 CI、全仓测试或全套回归。

- 页面变化：验证对应真实页面和关键动作；必要时对受影响文件做类型/格式检查，不默认重验全部主题、尺寸和页面。
- 数据与业务变化：针对创建、保存、重开或本次改变的行为做专项测试。涉及权限、重复执行或资金时保留直接相关的必要检查；不新建与实现镜像重复的测试。
- 后端测试指定包与 `-run` 用例，不使用 `go test ./...` 或全 app 分片；前端使用具名测试文件，不运行全量 `bun test`。
- 需要实际预览制品时可构建该前端/后端一次，不把构建扩成全量 CI。相同候选已通过的范围不重复执行；失败或后续修改才定向重验。
- PostgreSQL 测试显式指定 `CANVAS_TEST_POSTGRES_DSN`，每次用独立 schema。不得将工作区或站点业务库作为可丢弃夹具。
- 结果必须来自真实实现；不能把静态阅读、独立 HTML 或 `git diff` 写成实际运行通过。未执行项如实列出，不为补齐清单不断扩大验证。

同类失败连续三次时停止盲试，记录现象、已排除项和新假设，再切换路径或请求用户决策。

### 提交与正式发布验证

开发提交只记录本批必要检查和未覆盖范围；不自动运行 `scripts/verify-before-push.mjs`、`--all` 或全量质量流水线。需要推送时先核实其触发范围，避免违反生产切换前禁止全量 CI 的要求。

只格式化本次改动的文件。并行会话各用独立工作区，按上文协调共享文件和公共环境，避免重复检查。正式生产切换时再针对固定候选集中安排发布检查，届时以实际发布授权和范围执行。

## 9. 文档与交付

- 根 `README.md` 保留项目定位、能力概览、快速开始、部署、安全和文档入口。需求与架构规范进入 Docs，源码说明和运行手册由本仓维护。
- 功能规范沿 Docs 项目功能入口维护，交付任务、待验项与实际结果进入关联 WP 和过程记录。本仓代码地图及原始证据通过固定版本关联 Docs 的稳定 ID。
- API、数据表、SSE、资源存储、部署或安全边界变化时同步对应专题文档；不要只改代码和根 README。
- 文档默认中文，不写过期日期，不公开密码、Token、Cookie、真实账号或机器敏感路径。命令、端口、环境变量必须以当前脚本和 Compose 为准。
- Git 提交说明使用 `<type>(<scope>): <业务模块> - <变更摘要>`，`type` 为 `feat|fix|refactor|perf|docs|test|build|ci|chore|revert`。

交付前至少检查：改动是否聚焦、调用方和类型是否同步、错误/权限/数据归属是否完整、必要文档是否同步、验证是否如实说明、是否留下密钥或本地数据。

沿用 Platform 数字 ID，清理先释放实际绑定命令与所持委托。[2026 年 11 月首发、模型供给与资产验收原记录](https://github.com/Oceanway-AI/oceanway-canvas/blob/7bd591dd10d83d7a5b0a3fc38e61d2ee24f6f37e/AGENTS.md#L23-L37)保留当时的版本和交付范围。
