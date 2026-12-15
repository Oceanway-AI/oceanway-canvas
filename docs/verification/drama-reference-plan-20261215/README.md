# Drama 剧情段附图验收 · 2026-12-15

对应 WP-SUITE-DRAMA-001 D03、FS-SUITE-001 v0.55 DR-P03、AC07/09、TC-DR-LAUNCH-06 v13。沿 `523087684` 的制片台验证。此记录与源码同提交。

## 输入与边界

- 仅运行定向 Go、React 和类型检查。在独立 PostgreSQL 集群的 Unix socket 上按测试建 schema。模型能力、图片、草稿、报价及结果均为夹具。未连接在线项目，未调用真实模型、提交生成、重试或运行旧队列。测试集群已停止。
- 未改 Platform、价格或预算合同。沿用 OAC `maxImagesFor`、首帧模式、图片编号绑定和段保存命令。`position` 是原参考图 JSON 中可省略的顺序。`promptLabels` 只随新撰稿输入保存，省略时保留原作业的校验语义。没有数据库迁移。
- 暂未做正式环境、实际视频输出、真实 Agent 对话或结算验证。未启动应用服务或发布制品。

## 复现与结果

1. 原始分配测试在同场续接、五个图片位的输入下失败。实际选择 `[crowd look guest cup]`，期望 `[look guest key room]`。修正后，选定造型、台词角色、动作钥匙与场景入选。尾帧预留直到就绪，其余角色与道具仅文字。断言原生编译把正文中 2、6、5 号素材分别绑定到实际第 2、5、4 张，开场图占第一张，手写编号始终按身份处理。
2. 同样时长与段数的三镜输入优先选择少超额的切点。可整段处理时仍只规划一次请求。并行、换场、专用首帧、模型分模式限制、项目上限和手调覆盖均有定向断言。写稿返回未分配的图片编号时保留稿件待核，不覆盖手写正文。
3. 在合成项目中将手绘图排到角色前，再恢复自动，手写正文按引用身份换号并恢复原文。旧版写入被拒。无任务和作业新增，模型切换的单段预览只查一次模拟价格，未改已存模型或授权。
4. 制作页组件以十项素材、九张上限、同场续接检查八张素材图、预留一张、仅文字两项。临时切换和换回模型均跟随当前询价。手调保留全部 ID，文字素材新插入只写名称。画布投影只移动自动附图连线，保留手工连线、节点位置和历史。中途发现移除普通角色时重复提交无关上传图，改为只有位置需要联动时才提交，覆盖混排删除与原有删除用例。

## 定向命令

```sh
# backend，CANVAS_TEST_POSTGRES_DSN 指向独立临时 PostgreSQL
go test ./internal/production ./internal/app -count=1 -run '^(TestDramaReferenceAllocation|TestDramaReferenceRemap.*|TestDramaImagePlan.*|TestStudioDramaVideoPlan.*|TestReferenceAware.*|TestDramaTakeReferenceImagesAreFixedToTask|TestStudioDramaTailUsesPublishedReferenceCombination|TestStudioDramaSegmentPreviewUsesExecutionCompiler|TestReferenceTokens.*|TestSegment(VideoPrompt|Shots|Prompt|Condense).*|TestSmartSegments.*|TestEpisodeTiming.*|TestSegmentWriter.*|TestScriptPrompt.*|Test.*Partition.*|TestDramaLookSwapPreservesManualPrompt|TestRewriteReferenceTokens.*)$' -v
# web
bun test ./test/drama-cast-controls.test.tsx ./test/drama-console-workspace.test.tsx ./test/drama-live-workflow.test.ts ./test/drama-action-preview.test.tsx ./test/drama-asset-references.test.ts ./test/drama-direct-canvas.test.ts ./test/drama-prompt-document.test.ts ./test/drama-prompt-editor.test.tsx
bun run typecheck
```

Go 两包 43 个顶层用例和 20 个子例通过。Web 八个文件 35 个顶层用例和 281 条断言通过，包含独立制片台 DOM 夹具 26 例。类型检查、改动文件格式与差异检查通过。仅核对本轮输入分配范围。
