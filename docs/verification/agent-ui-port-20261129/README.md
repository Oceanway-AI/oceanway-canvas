# 画布助手 UI 选择性移植

2026-11-29，WP-STUDIO-026 / PROC-STUDIO-005。在 Studio main
`72d733399a63a3f3937081716be90196f502c89c` 上建立
`codex/studio-agent-ui-20261129`。原主工作区已有修改未动。

## 采用范围

固定 OAC main `732b7c37100028300be9075cfc1e30c16333e18a`，
沿仓库 MIT / LICENSE / NOTICE 采用以下展示层：

- `5d812549`：紧凑标题、欢迎入口、场景技能进入技能弹层、默认停靠、
  内置形象首帧占位。保存过的浮窗偏好不覆盖。
- `163956dc`：选区提示固定占位，选择节点不使输入框跳动。
- `8c0fc030`：已加载历史标题/摘要搜索及日期分组、连续思考与工具工作记录、
  问卷独立滚动、问卷回执可读展示、图标发送按钮和工具布局。
- `3602201c`：模型触发器按容器宽度分档。非助手调用方默认不启用。

新增原始资产 `web/public/doll/mascot-idle.webp` 来自 5d812549：
blob `ca0578e2910b8f8a62e8f69a026cb8cf2eb805c1`，
SHA256 `9933a2daa378a90df157989903164975b222d241a7df5cb4347450083abb467c`。
通过 appURL 适配 /studio，而非请求站点根路径。

## Studio 边界

三方补丁逐处处理，保留 SDK rc.8、Platform 身份/目录、媒体报价审批、
changeExecutionMode、提交中状态、账号隔离、SSE、合法重试编号和不自动重放 POST。
没有换成 OAC 的旧渠道报价，没有移植管理员专属 Skills 限制、短剧上下文、
MCP、云端删除或冷归档。历史搜索只对已经载入的数据工作，不是服务器全文搜索。
上游画布手势监听依赖不在本轮范围，保留原头像暂停行为。
原欢迎页品牌及现有视觉资产保留，不全量替换整个前端。

## 实际验证

- `bun run test`：3272 pass，0 fail，75060 assertions，481 files，74.33s。
- `bun run typecheck`、`bun run lint`、改动文件 Prettier、`git diff --check` 通过。
- `VITE_APP_BASE_PATH=/studio bun run build` 通过；保留原大 chunk 提示。
- 子进程单独重验：侧栏真实 DOM 24 pass/211 assertions；
  目录含自适应触发器 36 pass/147 assertions；
  完整面板状态（账号、原模型、原请求、网络与审批）32 pass/205 assertions。
- 初次 typecheck 因移植的问卷滚动前置、模型属性与上游手势 API 缺失失败，
  拆分适配后通过。面板夹具因 ModelPicker 移入提交附件区域引入真实依赖而失败，
  按实际挂载位置更新夹具后通过；未削弱产品保护。

真实 Chrome 打开本地 Vite 的 /studio/create 生产路由，临时在该页面设置
合成用户/目录 HTTP adapter，业务写入一律拒绝。不是独立 HTML 或仿制 UI。
进入前无后端而出现 appearance/session 连接拒绝，随后安装隔离数据并通过重试进入。
观察到 AntD 原 Modal 弃用提示；不据此宣称无控制台警告。

- 390x844 手机视口：助手宽390，工具条宽340，模型按钮56x32，
  发送按钮28x28，无面板/工具条水平溢出，模型弹层可开合。
- 420px 面板为图标档；540px 面板主文字显示、次标签隐藏；
  740px 面板显示次标签，模型按钮宽288，均无面板横溢出。
- 真实输入框填写草稿、不发送，切历史/返回草稿仍在；明暗主题截图检查通过。
- 页面记录业务写请求0，未生成、未请求付费模型。临时标签关闭、
  Emulation 覆盖清除，Vite 验收进程停止。没有保留注入夹具供用户误用。

本轮是本机实现与免费验收，不是服务器登录、持久新画布、真实 Agent 执行或
测试站最终制品验收。没有 push、main 合并、测试站/生产部署或历史重试。
本地日志：/tmp/studio-agent-ui-{full-tests,build,sidebar,catalog,sync}.log。
前序测试站72d73339保持原发布状态，新UI需后续发布批次。
