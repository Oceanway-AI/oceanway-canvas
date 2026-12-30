<!-- oceanway:governance:start -->
<!-- OceanWay project: oceanway-canvas -->
## OceanWay 项目协作规范

开工和恢复主动使用 [oceanway-devops](<../operations/oceanway-docs/governance/skills/oceanway-devops/SKILL.md>)。从当前目录运行已安装技能的 `node "$OW" context`，`OW` 是该技能的 `scripts/workflow.mjs` 绝对路径。核对工程、工作树、适用的工作区及各级 AGENTS 和本轮授权。按 context 核实的 Docs 根读取[治理规范](<../operations/oceanway-docs/content/docs/01_组织与品牌/03_仓库与治理/policy.documentation_文档归属修订与交付状态规范.mdx>)和[项目入口](<../operations/oceanway-docs/content/docs/03_项目/oceanway-canvas/index.mdx>)。相对链接失效时沿该根定位相同路径。来源冲突先核实，不沿用历史授权。

1. 在 Docs 执行 `pnpm --silent agent find "业务原话"`，按产品与例外补查。用 `inspect` 核对能力条款、契约、实际调用和版本。说明已读步骤、基线与下一动作。只读讨论不写文件。
2. 同一目标用 `resume` 接续原 Change。独立修复只记一份 Change，业务改变再改受影响的 Spec。并行前明确读写范围、前置和汇合条件，用 `plan` 核对已声明的 DAG。跨仓交接绑定实际工作树并用 `check` 复核原摘要。保留本地修改、首次失败与重验结果，外部动作未知时禁止重发。
3. 工程维护源码说明、测试、运行手册和脱敏原始证据。需求、规则、决定与进度归 Docs。交付说明版本、实测结果和未验项。CI 使用 GitHub 托管，CD 经 ow-test2，合并和发布分别核对授权。
4. 按技能 `references/operations.md` 的标准交付和产品仓脚本执行，无需独立适配器验收或额外签批。测试核对团队范围，生产切换、迁移与回退分别核实明确授权。保留目标、摘要、清场、互斥、健康与业务验证、兼容回退和渠道强制签名。工程专属约定见下文。
<!-- oceanway:governance:end -->

# OceanWay Canvas

## Drama 与 Studio 并行开发

`Oceanway-AI/oceanway-canvas` 的 `main` 是共同源码基线。跨产品协作查 Docs 的 `architecture.suite`，项目归属与草稿恢复按 `suite.projects` 核实。短剧仅在本仓接续，退役独立工程不参与开发、回归和交付。Commerce 先区分本仓入口和独立服务。产品分工决定修改范围，发布版本看各环境的实际部署记录。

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
4. 同一共享文件、Docs 写入、主线合入和同一环境切换各自串行。两个会话可在 Canvas 的 `git rev-parse --path-format=absolute --git-common-dir` 所指目录中用 `mkdir` 分别占用 `ow-shared`、`ow-docs`、`ow-main`、`ow-release-<环境>`。成功后登记分支和范围，完成后只释放自己的目录。已占用或中断时先核对交接，不抢占。跨克隆在同一 Change 或已有联合工作包协调。Docs 在自己的 `main` 上更新。
5. 交接写清「产品和任务、分支与提交、改动文件和消费者、已验与未验、环境占用和下一步」。合入前刷新主线，在干净候选上整合最新提交，解决冲突后重验受影响范围，检查 `git diff --check origin/main...HEAD`。按授权依次合入，回读远端 SHA，禁止强推共享分支。

## 工程边界

- 前端从 `web/src/router.tsx` 和 `lib/app-product.ts` 找实际页面，后端从 `backend/cmd/server/main.go` 和 `internal/platformintegration/sites.go` 找身份与路由。三站共用一个 Go API、一套业务库和 worker。独立 Drama、Commerce 工程、归档 Studio 和旧独立 Runtime 不能代替本仓实现。核对 Creative 的宿主接线后再判断共享范围。
- 在 Docs 查 `suite.projects`、`suite.materials`、`studio.platform`、`studio.library`、`studio.drama`、`drama.production` 和 `studio.assistant`。平台维护身份、模型、价格、执行授权、结算和长期素材。本仓维护项目、画布、业务任务、Agent 会话和素材引用。按 `api.identity`、`api.catalog`、`api.media`、`api.assets` 核对实际调用和消费版本。
- Go SDK 按 [go.mod](backend/go.mod) 与 go.sum 核对，前端选择器查 [package.json](web/package.json) 和 bun.lock。固定快照 [platformclient-source.json](contracts/platformclient-source.json) 要与当前依赖逐项比对，不能代替部署回执。浏览器和 Pi 不直连供应商，不恢复旧账号、渠道或本地支付路径。
- 上游采用版本及工程手册见[文档入口](docs/index.md)。同步前先核对许可、第三方归属、OceanWay 补丁和真实消费者。保留 [LICENSE](LICENSE)、[NOTICE](NOTICE)、子包声明、欢迎页读取的贡献者表、插件包的 README 和接口文档、运行时提示词及测试证据。上游升级不得覆盖当前工程指令。

## 实现约束

- 手工编辑使用 `apply_patch`，只改动和格式化本次涉及的文件。新增抽象应消除实际重复或隔离协议。前端路由和页面负责交互，跨页组件放 `components/`，副作用放 `services/`，算法和转换放 `lib/`，跨页状态放 `stores/`。后端按 `handler → service（别名）→ app → 领域包 → repository/model` 分层，域包不反向导入 app 或 service。跨层调用说明依据并补测试。
- 业务 JSON 统一用 `web/src/services/api/request.ts` 的 `http`，二进制用 `http.raw`。保留 `ApiError.reason/code`、取消信号和写入失败，HTTP 200 还要检查业务码。SSE 按事件 ID 续读，单独核对流式代理配置。大对象与资源缓存按账号隔离，切换时同步检查 React Query 和 localforage，区分本地缓存与服务端落库。
- 服务端逐对象核验身份、资源归属和操作权限。禁止用空 ID、默认权限或额度兜底。清理前核对所有引用、原绑定命令和所持委托，物理删除失败保留记录。使用 Platform 数字 ID。密钥、Cookie、签名 URL 不进日志、查询参数或持久化任务正文。私网出站仅按 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 精确放行。
- 画布组件、状态和算法分别归 `components/canvas/`、`stores/canvas/` 和 `lib/canvas/`。检查浮层、焦点、指针捕获、滚轮边界、可见的单击改名入口和图片比例。沿 [UI 组件约定](web/src/components/ui/README.md) 使用三级 token、AppModal 和 AppDrawer。主题放 `app-theme.ts` 与 AppProviders，避免全局覆盖，保留键盘焦点、切换语义和减弱动效。验证真实页面，不以独立 HTML 替代。
- Agent 先读 [提示词约定](backend/internal/prompts/AGENTS.md) 和 [独立运行时](yingce-agent/README.md)。配置远程 Agent 后失败不得切回内嵌进程。未知任务沿原请求、原产品和回执查询，禁止重发。

## 运行与验证

- 默认不启动服务。获准预览或联调后按 [README](README.md) 与[三站运行手册](docs/runbooks/three-site-runtime.md) 配置 HTTPS 入口、三个产品私密环境、PostgreSQL 和 Redis。每个工作树独立安装依赖，隔离端口、缓存、构建目录与 `CANVAS_BACKEND_DATA_DIR`，本机使用忽略的 `.local/project-workbench-debug`。独立后端隔离库、Redis 和队列。共用 API 只保留一组服务和 worker，其他会话不得重启、迁移或另起消费者。
- 开发阶段只做改动直接涉及的最小充分验证。正式生产切换前禁止全量 CI、全仓测试和组合回归，禁止通过推送或 PR 意外触发。不要自动运行 `scripts/verify-before-push.mjs`、`--all`、全量 `bun test`、`go test ./...` 或全 app 分片。仅为实际预览按需构建一次，相同候选已通过范围不重复执行。
- 在 `web/` 使用 Bun，按入口选择 `bun test ./test/drama-workspace-route.test.ts`、`bun test ./test/studio-workspace-entry.test.ts` 或 `bun test ./test/suite-native-canvas.test.ts`。共享改动在同一候选检查受影响产品，含相关 Commerce 路径。跨站往返核对项目、画布 ID、保存重开与权限。服务端在 `backend/` 指定包和用例，如 `go test ./internal/platformintegration -run '^TestThreeSitePathsSelectRegisteredIdentity$'`。数据库测试用 `CANVAS_TEST_POSTGRES_DSN` 和独立 schema。
- 默认免费验证。仅本次可丢弃夹具可按计划重建。保留作品、手改、预算、任务及共享数据。真实生成、重试、后处理、旧队列恢复及数据变更须分别获准。权限、费用、重复执行及写入错误要有针对性检查。同类失败连续三次后停止盲试，记录现象、已排除项和新假设。接口、数据或运行变化同步源码手册，文档改动验证链接、工作树、命令与读取方。静态检查、健康检查、模拟结果和业务实测分别报告。

## 审查与交付

- 按[贡献指南](CONTRIBUTING.md)与 [PR 模板](.github/pull_request_template.md)说明风险、检查结果、未验范围和必要截图。提交标题用 `<type>(<scope>): <业务模块> - <变更摘要>`，类型为 `feat|fix|refactor|perf|docs|test|build|ci|chore|revert`。只暂存本人任务文件。
- 推送、开 PR、合并、标签或手动运行前逐项核实授权与[实际触发条件](.github/workflows/quality.yml)。仅明确允许跳过 CI 时使用 `[skip ci]`。冲突处理或同步主线后复验最终候选，红色检查须定位修复，不沿用旧提交结果。
- 个人预览、测试站、生产及回退各自核实权限。按[交付说明](.github/CD.md)和 Docs 的 `policy.ci-images` 执行。镜像仅通过 `ow-build` 获取受控的 `linux/amd64` 制品，核对摘要和清场回执。不得恢复上游自动更新或 GitHub 直发。切换前核实各端兼容性、共享 API、worker、数据库迁移顺序、备份、在途任务和回退点。记录环境、前后端提交、制品、配置、数据版本、Platform 依赖和实测结果。
