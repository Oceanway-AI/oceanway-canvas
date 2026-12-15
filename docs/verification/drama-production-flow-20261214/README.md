# Drama 制作页分集与任务状态专项

2026-12-14，WP-SUITE-DRAMA-001 D03。以 c4b05c0ed 为修改前基线，候选取本文件所在提交。对照 FS-SUITE-001 v0.48。以下均为离线结果。

## Web

在 web 目录运行。测试通过 React 组件、内存路由、模拟请求及本机存储夹具核对页面状态。

```sh
bun run typecheck
bun test --timeout 20000 test/drama-{workspace-route,stage-navigation,project-script,console-workspace,asset-workspace,workspace-edit-guard,action-preview,settings-impact,task-panels,create-estimate,candidate-recovery}.test.ts*
```

- TypeScript 通过。11 文件，25 个顶层测试通过、0 失败，外层 86 条断言，31.33 秒。嵌套的导航夹具 20 项全部通过，不叠加到顶层数。改动文件 Prettier 检查通过。
- TC-DR-LAUNCH-01 v16、06 v6 制作页子集。分集列表、剧本对照、按集核查、制片台与成片往返保持集和片段。核查的必备列表返回恢复滚动，未归段的镜头按道具筛选后不再显示角色，进详情再返回保留筛选。草稿保留手工首镜头入口。导航夹具对每例断言无写请求。
- 保存失败或保存期间继续编辑须留住输入，已保存的资产和新增造型切换避免重复拦截。命令回执未知只检查原命令。执行队列按集定位，需处理筛选与重试范围一致，区分历史账务及本次作业结果。
- TC-DR-LAUNCH-03 v11 相关估价、手动预算、设置影响与选段展示由夹具核对。没有以模拟报价认定真实平台已完成结算。

## 服务端

在 backend/internal/app 目录运行。CANVAS_TEST_POSTGRES_DSN 指向本轮独立 PostgreSQL 17 临时库，仅本机 Unix socket，未连接真实库。临时库已停止。

```sh
GOPROXY=off go test . ../handler -run '^Test(StudioDramaRetryPreviewReadOnlyClassifiesOriginals|DramaJobDetailKeepsEveryAttempt|DramaProductionPage.*|DramaPromptSlotFollowsAcceptedJob|DramaPreparedAssetsDoNotGrowWithStoryboard|DramaRemainingScope|DramaJobsPagesKeepAllRequests|DramaEpisodeAssetsReadyRequiresWholeEpisode|DramaEpisodeAssetsMalformedReferencesFailClosed|DramaJobQueueProjectsAuthoritativeTextSettlement|DramaLocalEditNextActionIsNotFailedRetry)$' -count=1
GOPROXY=off go test . -run '^TestDramaFlowInteraction$/^phase_follows_real_prerequisites_despite_old_approval_flags$' -count=1 -v
```

- 14 个 app 顶层测试通过，handler 编译通过且无匹配测试。另按名称执行的流程子例通过。改动 Go 文件 gofmt 检查及 git diff --check 通过。
- TC-DR-LAUNCH-02 v10、03 v11 制作页子集。两集夹具保留 11 条原始排队记录，其中 6 条等尾帧、5 条未放行，可执行排队为 0。第一集定位至第 1 段视频后处理失败，已生成视频不重复报价。恢复计划指向原任务，已有成功尝试却缺原任务身份时拒绝降级重新生成。第二集旧记录可查，手动编辑在临时库回滚验证。待制作估价识别 7 段视频、7 段提示词与 6 条在途，未放行项不计在途。
- 跨集共用必备项仅补一次，混合样例可补 1 项，锁定、缺描述、原图不可读共 3 项提示手工处理。验证分镜前置和选段依赖。只核对计划与本地状态，没有派发任务。

## 范围

未切换 HTTPS 入口，未运行真实浏览器联验、全仓 CI、真实结算或成片导出。未读写原作品、原队列、预算或运行配置，未调用模型、重试、重处理或 Agent，不含画布。后续可在获准切换候选后复验原两集作品的定位与状态，保持旧队列不启动。
