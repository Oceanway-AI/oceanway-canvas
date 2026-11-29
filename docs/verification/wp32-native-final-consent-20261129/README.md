# WP32 原生 Task 最终账单确认缺口

记录时间：2026-11-29（Asia/Shanghai）。本轮为已确认最终账单流程的消费者缺陷修复，不是新增生成入口、第二计费流程或生产发布。

## 基线与范围

- Base：`72d733399a63a3f3937081716be90196f502c89c`，已 fetch 核对的 `origin/main`。
- Branch：`codex/wp32-studio-final-consent`。
- Worktree：`/Users/wangzihao/.codex/worktrees/wp32-studio-final-consent/wp32-studio-task-receipts`。
- SDK：保持正式 `platformclient v1.0.0-rc.8`，`GOWORK=off`，没有本地 replace 或依赖升级。
- 需求依据：既有 WP-PLAT-032 的 Task 结算及最终金额确认合同、已发行 SDK 的 `ConfirmMediaTaskFinalBill`。已读 Studio AGENTS、项目文档入口及 oceanway-devops 开发/测试/运行步骤。
- 当前状态：本地修改与验证完成，未提交、推送、合并或部署。先前用户对平台侧的验收不被扩写为覆盖了本次发现的分支。

## 缺陷与改动

旧消费者要求 `operation_id` 非空且 `funds_state=reserved` 才提供最终费用确认，并只调用旧原单确认方法。原生 Task 账单无 Operation ID，资金状态可以省略，导致已成功生成但需要最终金额同意的视频无法从现有页面确认。

修复保持原个人视频、当前用户、原请求、原 Task 和金额校验。后端读取 SDK 已验证的 `FinalWalletConsent`，原生回执使用 `ConfirmMediaTaskFinalBill` 原封传递该账单的价格版本与总额，旧有 Operation 回执仍调用原方法。没有任意生成 POST、自动重试或自动代用户同意。已经 recorded 的同意只读回，不重复提交。

前端同一按钮读取后端权威 `finalWalletConsent`，不再以旧 `reserved` 为显示前提；确认仍只发送原 Studio Task ID 与用户可见总额，由后端重新读原账单。该确认区不再显示“原单”或“预留金额”文案。其他页面和原有入口不变。

Owned paths：

- `backend/internal/app/studio_final_wallet_consent.go`
- `backend/internal/app/studio_generation.go`
- `backend/internal/app/studio_final_wallet_consent_test.go`
- `backend/internal/handler/studio_final_wallet_consent_test.go`
- `web/src/pages/tasks/task-detail-modal.tsx`
- `web/test/studio-native-final-consent.test.tsx`
- `web/test/fixtures/studio-native-final-consent.harness.tsx`

## 实际验证

真实组件为独立 PostgreSQL 18 cluster、每用例独立 Redis Unix socket、正式 Studio handler/repository/SDK；Platform HTTP 使用本机免费夹具，不连接生产、ow-test 或模型供应商。

1. RED：新 native helper 和两个 native handler（正常确认、丢失确认回执）失败；历史旧原单和已有媒体回归通过。结果 `red.json`，原始输出仅本机 `red.jsonl`。
2. GREEN：同一测试选择器在 `go test -race` 下 **22 节点 PASS，0 FAIL，0 SKIP**，结果 `green.json`。覆盖团队/其他Task/其他请求/图片/失败/已结算/缺价格版本/全赠次零金额不误出确认；两种确认回执、原人权限、改金额拒绝、丢 ACK 后原 Task 重启回查、旧 Operation 确认及5项既有媒体 handler、Agent声明、原生文本展示。
3. 前端使用真实 `TaskDetailModal` React 组件与 happy-dom：原生未知资金状态下可见正确金额按钮，仅向原 Task POST；旧 reserved 可用；recorded 与无账单不显示可提交按钮。新增测试与原任务媒体/取消回归共 **5 PASS、0 FAIL**。不是浏览器或生产页面验收。
4. `go vet ./internal/app ./internal/handler`、`go build ./cmd/server`、前端 `tsc --noEmit`、改动文件 ESLint、Prettier、`git diff --check` 通过。构建生成的既有跟踪二进制已恢复本轮构建前原样，不作为源码修改或交付制品。

后端选择器：

```text
^TestStudio(NativeFinalWalletBillScope|NativeWalletConsent|HistoricalWalletConsent|MediaGeneration(OriginalAdmissionAndRead|SlotsAndEarlyBrowser|Synchronous|OriginalBindingLostAck|BrowserAdoptsFromOriginalReceipt)|AgentGenerationDeclaresTaskFundingReceipt|NativeTextDoesNotInventUnknownFundingReceipt)$
```

原生确认夹具检查请求体恰好为 `task_id`、`price_version`、`total_points`，不得携带旧 Operation ID；跨用户拒绝，没有新的生成请求。最终账单在 Provider 端的财务事务仍由既有 Platform 原生专项验收负责，本批不重复造账本。

PostgreSQL 在 runner finally 中停止并删除；Redis由每用例清理。没有常驻开发服务或收费调用。生产联合发布仍需固定此修复提交、运行制品和必要的发布验证；本地 GREEN 不表示当前生产或共享测试已经采用。
