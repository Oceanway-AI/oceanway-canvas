# 生产 Agent 默认模型与停止后会话阻塞

2026-12-10，生产故障排查及 Studio 消费方修复。当前用户要求核对默认模型缺失、停止和新建对话失效，并明确要求与 Platform 协调。

## 基线与分工

- 采用 oceanway-devops v2.4.5，已读开发交付、运行、测试和跨项目步骤，以及 BDOC-03-002 v1.8、BDOC-03-005、BDOC-03-006。Docs 基线 `cab1b7acfe2403bb158caa98201f607fe7ec06d1`。
- 查重关键词为 Agent、默认模型、原生工作台；沿 PDOC-STUDIO-03-002 v2.8、FS-STUDIO-001 v1.16、PLAT-02-062 v0.23 维护，旧 PLAT-02-087 已由 PLAT-02-062 替代。本批修复既有独立会话、显式选择和原请求恢复规则，不增设 Studio 默认型号。
- 关联 PDOC-STUDIO-03-003，start 检查通过；该包仍有其他范围，不能以本次专项结果标为整体完成。
- 生产 Studio `main-78798bc93673` / `78798bc93673a71343cfa1c14dc10213e6a28a50` / schema102，Platform 容器版本 `62a3e1e41377`。本次从 Studio 生产提交建立独立 `codex/agent-unblock-20261210`，主工作树已有修改不动。
- Platform 提供方负责查全局和个人默认配置、目录候选过滤、原文本请求终态；Studio 负责终态清理与会话操作解耦、缺型号提交校验。跨会话协调由用户明确授权。

## 生产观测

| 对象 | 实际结果 |
| --- | --- |
| `/api/health/ready` | HTTP 200、ready=true，schema102，数据库/runtime/schema 检查通过；不据此判定模型调用通过 |
| 当前账号文本默认查询 | `GET /api/model-catalog/summaries?model_type=text&defaults_only=true&limit=50` 返回 code=0，平台 channel 的 models 为空；revision `7ce4b40e99a55c930a2b429e9f87bae5f0d9ec00f952a8b0191614f7c355e10e` |
| 同账号 `query=gpt-5.6` | 返回该型号 published_text、available=true、有效价格与能力修订；没有默认标记。目录可调用标记不能证明本次供应请求成功 |
| Agent 停止 | 实际点击停止，POST cancel 返回 HTTP 200、`accepted=true`；随后 GET run 为 cancelled、cleanupPending=true。面板同时显示“已停止”“正在处理”，继续提供停止按钮 |
| Studio PostgreSQL | 原 Agent 控制载体为 text_replay；一个 gpt-5.6 子任务为 running、execution=submitted，阶段“正在查询平台原请求，请勿重复生成”，无保存的响应。未改数据库、未重放请求 |
| 提供方默认值取证 | 生产 `options` 无 `PlatformModelPickerDefaults`，当前账号无个人模型偏好；有效默认在候选层已为空，尚未进入资格、价格或 SDK 过滤。该配置由管理员手工维护，迁移不自动写入具体型号；测试库 revision2 的文本默认为 gpt-6.2-sol，不代表生产设置授权 |
| 提供方恢复取证 | 原文本任务底层 FAILURE、quota0、钱包结算完成，但 failure 为 model_not_found / HTTP503 / no_execution=false / retry_allowed=false。实际 RecoverText HTTP202、status=pending、response_timed_out=false、openai-responses；不是仍在执行的证明 |

生产代码把 `cleanupPending` 算进运行状态，`canSwitchConversation` 直接拒绝新建/切换。后端保留已提交子任务并查询原回执属于原单恢复机制；不能通过伪造完成、清库或重发解除界面阻塞。

提供方核对当前合同：failed 只适用于已确认未执行，结果不确定时保持 pending，包括超过截止以后。因此不能仅凭数据库 FAILURE 或零结算推断从未派发。本轮不改 Studio worker 的恢复合同；提供方继续精确核对 model_not_found 的来源及派发证据。生产是否设置全局或个人默认型号已向用户询问，尚未自行修改。

## Studio 修复

源码提交：`aa34472b69f8854ba8011f0ac6a075b0abf52a4b`。

1. 服务端已确认终态且仍有后台清理时，允许新建/切换独立会话。原会话、清理标记、画布占用和后台请求保持，原会话仍不能提交下一轮。
2. 终态清理显示具名说明和新建入口，取消重复停止按钮与误导的“正在处理”动画；活动轮次及结果未知的提交继续保持原保护。
3. 当前没有默认且未手选模型时，明确提示先选本轮型号，阻止空型号发送或排队，保留草稿。已有显式选择和待确认原请求沿原模型继续，不自动替换收费型号。

## 验证

- 用例 `AGENT-CLEANUP-01/02`：cancelled/failed 且 cleanupPending 时可新建，旧记录与标记保留，旧订阅退出，focus 不抢回原会话，零自动生成。
- 用例 `AGENT-CLEANUP-03`：实际 running 的轮次仍保持原切换限制。
- 用例 `AGENT-DEFAULT-01`：目录有可选型号但没有默认时，草稿保留、零请求；显式选择后才恢复提交。
- 生产源码加新用例：36 pass / 3 fail，失败为两种终态清理和缺默认提交校验，见 `panel-red.log`。
- 修复后真实面板组件夹具 39 项通过；模型恢复、会话及历史另 20 项通过。外层专项输出 21 pass / 0 fail，其中一项包裹面板 39 项，见 `panel-green.log`。接口和存储为模拟，不能写成生产或浏览器修复验收。
- 默认依赖安装因本机空间不足失败，仅清除本任务新建的不完整依赖目录。尝试复用主树依赖时发现 model-picker 版本不同；最终用生产锁文件 `bun install --frozen-lockfile --backend=hardlink` 完整安装，使用 model-picker 0.1.7，没有修改锁文件。
- 已读取 Modern Web Guidance 的 JavaScript 异步指南；沿用既有取消超时与原请求核对，未将前端取消等同后台终结。

`bun run build`（含 TypeScript）和 `bun run lint` 均通过。构建仅有既有动态/静态导入与大 chunk 提示。

随后在干净工作树 fetch，远端 main 仍为生产基线 `78798bc93673`，rebase 确认已是最新。完整执行 `bun scripts/verify-before-push.mjs --jobs 2`：**共 4 项，失败 0 项，用时 90.3s（并行 2）**。四项为 Web 全量测试、typecheck、lint、改动格式；全量测试 3294 pass / 0 fail，75171 个断言，486 个文件，另含 pretest。见 `verify-before-push.log` 与 `web-test.log`。没有 backend 改动，后端检查按脚本跳过；没有预演台改动，Chrome E2E 按脚本跳过。未执行支付插件双架构、PG/Redis 后端用例或生产浏览器修复验收。未启动本地开发服务，未将组件夹具冒充真实路由浏览器验收。

本轮生成的依赖与构建目录迁入 `/Volumes/MacData/codex-agent-unblock-20261210`，依赖以 Git 忽略的符号链接引用，构建输出仅留外盘，避免占满系统盘。生产恢复和提供方精准诊断仍待后续回填。当前没有发布、改变默认模型、数据库修复或付费重试。
