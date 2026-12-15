# Drama 与 Studio 主线专项验收 · 2026-12-15

对应 WP-SUITE-DRAMA-001 D03、WP-SUITE-001，采用 Docs 5afb09d89 的 PRD-SUITE-001 v0.18、FS-SUITE-001 v0.57、AC03 v13 和 AC07/09 v13。用例 TC-DR-LAUNCH-03 v12 与 TC-DR-LAUNCH-06 v13 中的参考图、分集、成片和跨入口子集。用户明确将个人分集修复与本地参考图分配一起纳入正式提交，限免费联验。

## 固定范围

| 代码 | 核对结果 |
| --- | --- |
| Canvas | 组织 main 09db375f5。采用测试站 4d524fa35 和验收 9016a7d36，带入 d77164aaf、dfbac01a6。以正式线 2e39df1af 和个人线制片台恢复后的源码比较。523087684 与 1e01e18c1 的 Web 和后端一致，已撤回的新版制片台和演示材料未纳入。 |
| Platform | 组织 main 0624ccc0。采用 739b30cc 模型选择表单，补齐隔离测试库初始化。沿用现有 SDK，未修改平台价格或授权规则。 |
| 验收源码树 | Canvas web `b31235d41cae11962b958bf32f59aa711a310884`，backend `106820b57f56a9e9c24605aa06bc133efcb9ac89`。Platform service `f95e98a045d26db8aafc3c91a8910cd0a50ec695`。 |

保留正式线的原视频发布等待、历史参考图核对和按需展示，同时接入分集任务筛选、未放行队列、同场开场图预留、手动附图优先级和模型上限。队列状态与生成后准备尾帧分别判断。制片台真实 React 测试夹具包含 27 个场景。

## 隔离复验

仅使用临时 PostgreSQL 17.10 的本机 Unix socket，不同产品测试分库，Canvas 用例再隔离 schema。费用、媒体和执行使用模拟服务。以下统计不重复累加嵌套夹具。

- 第一轮分集任务面板缺项目标识，补齐真实摘要结构后 4 项通过。角色名旧断言直接读取旧列，改按统一资产关联读取，校验原资产 ID、角色名、草稿状态及零派发。原生资产编辑、Agent 读取和造型隔离通过。
- 分集完成和角色编辑两项在 9016a7d36、dfbac01a6 分别复现。自动制作到达可剪辑阶段后会等待显式保存。最后一集成片保存事务在整剧规划完成、每集成片有效且没有排队和执行作业时标记完成。原有其他阻塞原因保持。验证部分集保存、全部保存、手工再编辑、过期版本拒绝、回执重放及无二次提交。
- Platform 首次单跑作用域测试时缺少 platform_picker_forms，加入产品原有的建表步骤后，6 项目录与权限测试通过。另在全新空库单跑作用域测试也通过。
- Canvas 定向 Go race 共 96 个顶层用例、66 个子项通过（四包 95 + 65，流程阶段单独 1 + 1）。Web 三组通过 67 + 2 + 15 项，437 + 49 + 122 条断言。类型、ESLint、改动文件 Prettier、gofmt 和差异检查通过。
- 同一 Web 源码分别按 drama 与 studio 构建。核对入口产品标记、基础路径与入口脚本存在。Drama 2019 个文件，首页 SHA-256 `adb07dab38e983e51f39882f5f4bcb0d60c691d02aeb7f2bbec9191634241833`。Studio 2202 个文件，首页 SHA-256 `8fdd8121ea4c537a50b5eaae17dcbd7fa839eb2bd60570218db509dd93184dc3`。有既有的动态导入与分包体积提示。两份产物仅用于本机构建验证。

## 主要复验命令

前置条件为独立可丢弃的测试数据库。禁止把下列环境变量指向任何业务库。Canvas 使用 CANVAS_TEST_POSTGRES_DSN，Platform 使用 OCEANWAY_ACCOUNTING_AUDIT_DSN。

```sh
# Canvas backend
go test -race -count=1 -p 3 ./internal/production ./internal/app ./internal/handler ./internal/platformintegration -run '^Test(DramaReferenceAllocation|DramaReferenceRemap.*|DramaImagePlan.*|StudioDramaVideoPlan.*|ReferenceAware.*|DramaTake.*|DramaSegmentLookEditKeepsOriginalVideoInputs|StudioDramaTailUsesPublishedReferenceCombination|StudioDramaSegmentPreviewUsesExecutionCompiler|ReferenceTokens.*|Segment(VideoPrompt|Shots|Prompt|Condense).*|SmartSegments.*|EpisodeTiming.*|SegmentWriter.*|ScriptPrompt.*|.*Partition.*|DramaLookSwapPreservesManualPrompt|RewriteReferenceTokens.*|StudioDramaRetryPreviewReadOnlyClassifiesOriginals|DramaJobDetailKeepsEveryAttempt|DramaProductionPage.*|DramaPromptSlotFollowsAcceptedJob|DramaPreparedAssetsDoNotGrowWithStoryboard|DramaRemainingScope|DramaJobsPagesKeepAllRequests|DramaEpisodeAssetsReadyRequiresWholeEpisode|DramaEpisodeAssetsMalformedReferencesFailClosed|DramaJobQueueProjectsAuthoritativeTextSettlement|DramaLocalEditNextActionIsNotFailedRetry|StudioInternalOriginalPublication|DramaTailWaitsForPublishedOriginal|StudioDramaCanvas.*|DramaBudgetProjectCannotUseLegacyPerCallTask|StudioNativeDramaPrompt.*|StudioPublicTaskInput.*|Studio.*FrameReferences.*|StudioDramaFinalCommand.*|DramaLocalFinalOwnershipRevisionAndHistory|DramaNativeAssetSharedEditingDoesNotDispatch|ThreeSitePathsSelectRegisteredIdentity|ConfiguredProduct.*|StudioProductAdminRoleUsesConfiguredIdentity|DramaWorkspaceUsesPersonalPicker|StudioWorkspaceEntryResolvesBeforePersonalData|StudioWorkspaceDeepLinkKeepsStoredPersonalOwnership|StudioDramaRemainingQuoteRoute|StudioDramaFreeEditingDoesNotDispatch|StudioDramaPicker.*|StudioDramaMediaEstimate.*|StudioDramaEstimate.*|DramaEstimateConcurrentSamples|DramaRemainingAndFormalQuoteReadOnly|DramaSelectedSegmentDoesNotResumeOtherWork|DramaDispatchPolicyRejectsUnknownBeforeMutation|DramaSelectedCastKeepsPausedWorkAndOldMedia|DramaCompletedEditWaitsForNewFinalWithoutResuming)$'
go test -race -count=1 ./internal/app -run '^TestDramaFlowInteraction$/^phase_follows_real_prerequisites_despite_old_approval_flags$'
# Canvas web
bun test --timeout 30000 ./test/drama-{workspace-route,stage-navigation,project-script,console-workspace,asset-workspace,workspace-edit-guard,action-preview,settings-impact,task-panels,create-estimate,candidate-recovery,cast-controls,live-workflow,asset-references,direct-canvas,prompt-document,prompt-editor}.test.ts* ./test/{suite-native-canvas,platform-native-video-input,canvas-native-reference-routing}.test.ts
bun test ./test/fixtures/drama-native-asset-editor.harness.tsx
bun test --timeout 30000 ./test/{cloud-agent-panel-sync,drama-product-framework,model-catalog-refresh,personal-catalog-ready}.test.ts* ./src/lib/drama/drama-styles.test.ts
# Platform
go test ./service -run '^Test(PickerMediaSnapshot.*|PickerDramaUsesStudioFormsUnderItsOwnProduct|PickerGeminiDisplayOnlyForm|PlatformModelCatalogPostgresPickerShadowScope)$' -count=1
```

本批没有切换站点、运行完整 CI、发布镜像或访问用户业务数据。未在真实环境提交生成、重试、后处理或计费。合并版浏览器在线回归与真实模型出片仍未执行。
