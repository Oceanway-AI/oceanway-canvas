# 贡献指南

Studio、Drama 与 Commerce 在本仓共用 `main`。开始任务前，请先说明目标和外部行为变化，核对[代码归属、分支与发布规则](AGENTS.md#drama-与-studio-并行开发)。

## 在 Codex 中并行开发

已有独立工作区时，分别在两个会话中打开各自的仓库根目录。首次创建可以在本仓任一工作区运行以下命令。示例分支仅用于各自的一个任务，实际使用时替换任务名和未占用的目录。

```sh
git fetch origin main
git worktree add --no-track -b feat/drama-episode-list ../canvas-drama origin/main
git worktree add --no-track -b fix/studio-project-entry ../canvas-studio origin/main
git worktree list
```

两个目录共用 Git 历史，各自有独立的工作文件和暂存区。每个会话先核对 `git status -sb` 与任务范围。涉及共同服务时，约定哪个会话先提交、另一个从哪个提交继续。交接时列明分支、提交、影响的入口、验证结果、未验范围和环境占用。

## 开发环境

- 前端：Bun、Vite、React、TypeScript。
- 后端：Go、Gin、GORM、PostgreSQL 与 Redis。
- 本地开发按 [README](README.md) 和[三站运行手册](docs/runbooks/three-site-runtime.md) 准备独立 PostgreSQL、Redis、数据目录与三组产品配置。仅在获准联调时启动服务。

不要提交 `.env`、数据库、数据目录、生成产物、编辑器配置或真实 API/OSS 密钥。新增配置项时只在 `.env.example` 中提供无敏感信息的说明。

## 提交要求

- 保持改动聚焦，沿用现有目录职责、命名和错误处理风格。
- 写路径必须明确失败；不可用默认值掩盖保存、权限、生成或删除错误。
- 后端对象读取必须同时校验当前用户和资源归属。
- 涉及上传、外部请求或模型调用时，必须说明大小、频率、费用和 SSRF 边界。
- 用户可见文案使用中文；核心业务入口和安全边界使用简短中文注释说明原因。

## 质量检查与合并

日常开发按 [运行与验证](AGENTS.md#运行与验证)仅验证改动涉及的行为。共享改动覆盖受影响的产品。推送主线、创建 PR 或打标签前，先核实工作流触发条件和发布授权。

下列完整检查供正式发布时按授权范围使用，实际命令以 `.github/workflows/quality.yml` 为准。`bun run build` 只做类型检查和打包，不包含 lint、单元测试或浏览器 E2E。

- 前端使用 Bun 1.3.9 和 `bun install --frozen-lockfile`，执行 `bun run typecheck`、`bun run lint`、`bun run test`、`bun run test:previs:e2e`（均在 `web/` 下）。E2E 需要 Chrome/Chromium，可用 `CHROME_BIN` 指定。改动文件另做 Prettier 检查；CI 用 `web/scripts/check-changed-formatting.mjs` 检查提交差异。
- 后端在 `backend/` 下运行 `gofmt -l .` 并修复列出的文件，按质量工作流的包列表和 app 分片运行测试。完整测试需要 Node 22.19.0、`backend/agent-runtime/pi/` 中的 `npm ci --omit=dev --ignore-scripts`、`redis-server` 和独立的 PostgreSQL 测试库；连接通过 `CANVAS_TEST_POSTGRES_DSN` 提供。缺少服务导致用例跳过时，不能声称与 Backend checks 等价。
- CSS、组件结构、路由或协议变动时，同时核对相邻回归测试。测试应表达当前约定；不要为了通过旧断言恢复已修复的行为，也不要直接跳过失败用例。
- 合并、解决冲突或同步主干后，针对最终代码重新验证。先确认 `git status` 无未解决冲突、`git diff --check` 通过，再查看该提交的 CI 结果；旧提交的成功不能代表新提交通过。
- Web checks 或 Backend checks 失败时，先定位并修复。即使失败来自主干遗留问题，也不能将红色检查视为可忽略的背景噪声。

Pull Request 应包含改动摘要、风险、验证方式和必要截图，并分别写明已执行、未执行或因环境跳过的检查。提交即表示你有权按本项目 MIT 许可证贡献相关代码或素材，并保留已有上游署名和许可证通知。
