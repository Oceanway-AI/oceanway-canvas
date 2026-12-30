# 项目引用与素材位置联验 · 2026-12-15

本次为 WP-SUITE-001 的个人项目和平台目录专项。Studio、Drama 共用 Canvas 服务与项目键。使用一次性数据库、合成作品、组件测试、回环 HTTP 和本地文件。无模型请求、付费、真实队列消费、真实作品修改、旧项目迁移或站点变更。

## 可复验的版本

| 范围 | 组织主线起点 | 本地候选 |
| --- | --- | --- |
| Canvas 共用 | `d6b3db34674ba21c8500b9fea898b98bfd64de4a` | `feat/shared-project-materials-20261215`，a2de5f479 → 48d366f09 → `c35eef2ab5ba39dddd5fdf0dc4e962fd87a08aa1` |
| Drama 消费方 | 以上共同提交 | `feat/drama-20261215-01` 的 `bf709c41bdbc0738fadc22e78971d1128d76aed8`。干净联验分支 `fix/drama-materials-check-20261215` 在此之上只补后端用例 10cedc1d5 和 `4522766fda440bad3d3ebc7636fae410a45589a9`。复验取后者 |
| Platform 和 Console | `dc1ea8133f87723c36ce452015f44a26fb0b645b` | `feat/project-materials-t08-20261215`，884de053 → a600b322 → `38a7a318df0548a64bee2ce2d4d27d40772d3608` |

Canvas 用 Go 1.26.3、PostgreSQL 17.10 的独立 Unix socket、每例新 schema，Studio schema 114。Platform 使用 T-13 独立 PostgreSQL 16.14 及受限环境。Bun 1.3.14。Canvas 锁定 `platformclient v1.0.0-rc.9.0.20261210053245-79dd940e0a9d`。Platform 另用仓内 SDK 的临时副本验证，源码与副本 SHA-256 均为 `c25c4458d10ad70bca4a8cb07f3ed030d445b2f11cf964c84435a18df9bc6578`。未重发 SDK。没有数据库迁移或配置变更。

## 失败、对应改动与结果

| 用例 | 观察与边界 |
| --- | --- |
| TC-CORE-MAT-01 v1 | 同名项目按归属、ID 和缩略图辨认。类型、操作者和个人空间在分页前限制。旧请求到达前更换账号或成员资格时不写。Commerce 只覆盖目录归属和入口 |
| TC-CORE-MAT-02 v1 | [Studio 注册路由](../../../backend/internal/handler/studio_project_materials_test.go)最初两次 POST 成功后 DELETE 返回 501。修复后重复增加与移出均 200。未登录 401，他人素材或项目 404，影视项目移出及手工节点依赖 400，未开放的 PATCH 仍 501。重开时仅通用项目该条消失。并发写入按项目去重，丢响应先回读 |
| TC-DR-LAUNCH-04 v3 | [位置](../../../backend/internal/app/workspace_material_usage_test.go)覆盖同名作品、造型切换、片段手工图、原视频槽位 2、明确无输入和缺历史。仅参考的另一作品没有伪造使用。主辅画布、制作页和 Agent 工具处理函数读取相同造型、版本及资源，其他用户与自由画布不能取得该作品。四类参考只在打开面板时读取 |
| TC-CORE-MAT-03 v1 / TC-ASSET-PROJECT-02 至 04 v1 的子集 | [样本生成](../../../backend/internal/app/drama_material_projection_test.go)在隔离库中得到 4 条本地参考，含 1 条纯文本。3 个有固定绑定的版本涉及 2 个素材。Platform 同一份样本的写入回执为 3，叠加只作来源、只被使用、两者重叠的记录后该项目可见 4 个素材。撤去成员后还有 3 个。无权限成员、上下文取消、重复、旧修订、同修订冲突、删除与更高版本恢复均有断言 |
| T08-D | 原目录见 2、同口径明细见 4。修复后目录、分页明细、详情均为 4。4 条结果读取项目表次数从 4 次降至 1 次。此计数只测项目表，未测完整页面响应时间。旧版读取保留原版本，当前指针不被改写 |
| T08-C/E / TC-ASSET-PROJECT-04、05 v1 子集 | 已完成的合成归档样本有来源时保留，无来源时为空，团队成员退出不转属。Console 区分来源与有效使用，回站通过原导航服务复核。拒绝外部、错 ID 和未登记路径，忽略成员变化后的迟到响应。没有打开真实站点或调用模型 |

历史夹具原来绕过原生资产版本写入、将造型指针断言为值、使用停用的暂停状态。按现有保存入口和等待状态修正，保留历史、越权、原子回滚与冲突检查。Drama 工作区原有三个文件的总差异 SHA-256 始终为 `aed37d748b530513a59eeb3ca36eeb08a2e14f7dac76fa9f45a8880c341dc0fa`。额外后端夹具修正在干净联验分支内完成。前端取 bf709c41b 的相关文件，未加载原有项目列表夹具。未动旧集成目录。

## 复验命令与实际批次

仅给独立的可丢弃 PostgreSQL 设置 CANVAS_TEST_POSTGRES_DSN。Canvas 根目录执行以下两个子进程。后端 3 包 25 个顶层测试通过。前端类型检查与 16 个文件 46 项通过，其中独立资产组件夹具 30 项，未重复加总。

```sh
(cd backend;go test -v -p 3 -count=1 ./internal/handler ./internal/app ./internal/repository -run '^Test(StudioNativeAssetLibrary.*|UserAssetsPage.*|UserAssetsBatch.*|DramaMaterialChannels.*|DramaMaterialProjectionSample|DramaCastImport.*|DramaVersionedCastConcurrentCategoryDoesNotLoseEdit|StudioDramaCastEditKeepsManualPromptAndCurrentVideo|WorkspaceMaterialUsage.*|WorkspaceProject.*|StudioProjectReference.*|StudioProjectMaterialRemove|StudioProjectLibraryReferenceUsesOriginalOwnedLink|StudioOriginalProjectReadsStayOwnedAndDoNotOpenWrites|DramaTake.*|DramaSegmentLookEditKeepsOriginalVideoInputs)$')
(cd web; bun run typecheck && bun test ./test/drama-asset-workspace.test.tsx ./test/drama-asset-import-recovery.test.ts ./test/drama-cast-controls.test.tsx ./test/drama-direct-canvas.test.ts ./test/drama-console-workspace.test.tsx ./test/drama-workspace-edit-guard.test.tsx ./test/drama-workspace-route.test.ts ./test/suite-native-canvas.test.ts ./test/studio-workspace-projects.test.ts ./test/library-project-reference.test.ts ./test/drama-asset-references.test.ts ./test/studio-workspace-entry.test.ts ./test/suite-resource-transfer.test.ts ./test/suite-adoption.test.ts ./test/asset-library-selection.test.tsx ./test/canvas-asset-picker.test.ts)
```

在 Canvas 日志中取 T08-WIRE 后的紧凑 JSON 及末尾一个换行，与 Platform 的 `controller/testdata/materials-w2/drama-project-v2.json` 同为 SHA-256 `eab3a35dba48f2ec76c7680a991724c1234628d8cb279f42d9c834ec6cbecc20`。样本修订 2 是测试序号，没有建立线上序列。只可投给本地测试。

Platform 根目录的原批次有四个 controller 用例和三个 service 用例。补分页后 controller 七项通过，固定样本后单独复验目录通过。SDK 必须用自带脚本开启 materials_sdk 标签，普通批次最初未发现这两项，独立 SDK 批次两项通过。对应脱敏报告位于执行工作区 `.local/platform-commercial/` 下的 run-dc2_k0qj、run-f52_vcmo、run-b1akudlc、run-y1bo7e9t 及 `.local/cache/psdk11/results.json`。Console 四个文件 117 项通过，调整失效回调后重验相关 31 项通过，指定文件格式、oxlint 和类型检查通过。

```sh
python3 scripts/platform-commercial-test.py --pg-bin /opt/homebrew/opt/postgresql@16/bin --packages controller --filter '^Test(MaterialProjectCatalogUsageAndReplay|MaterialReferenceProjectSnapshots|MaterialOriginalMeasurementsInAssetDetailAndList|MaterialReferenceLifecycle|MaterialLibrarySearchTitleAndTags|MaterialArchiveFrozenProjectOrNone|MaterialArchiveTeamOwnerFrozen)$'
python3 scripts/platform-commercial-test.py --pg-bin /opt/homebrew/opt/postgresql@16/bin --packages service --filter '^Test(MaterialProjectReturnPath|PlatformConsoleNavigationPostgresAuthorityAndPaths|PlatformConsoleReturnPathStaticPagesExactAndBaseScoped)$'
python3 scripts/platform-materials-sdk-test.py --sdk platformclient --output-dir .local/cache/psdk-$(date +%s) --filter '^Test(MaterialsSDKReferencesAccessAndProject|MaterialsSDKConsoleNavigation)$'
(cd web; ./node_modules/.bin/oxlint -c .oxlintrc.json src/features/platform/{account-asset-details,account-assets,asset-scope-provider,console-product-return,workspace-boundary,asset-project-link}.tsx src/features/platform/{asset-scope,console-return-target,unified-assets-api}.ts src/features/platform/__tests__/account-assets.test.tsx && bun run typecheck)
(cd web;bun run test src/features/platform/__tests__/{account-assets,console-product-return,asset-scope,workspace-boundary}.test.tsx)
```

## 交接限制

- 本批在 Provider 侧验证事务冲突、中断与同一请求重放。没有跨库持久投递、生产断网重连或存量核对。Studio 原合同以画布为键，按业务项目归并的具体决策和后续处理沿 Docs DEV-X-01-010 与 WP-SUITE-001。
- Platform 媒体命令到预留尚缺受信业务项目上下文，不能从任务号、文件名或当前页面补推。未进行真实生成、重试或旧素材后处理。
- 未跑真实浏览器、全团队及全量 CI，未切换站点、发布镜像或推送源码。回退时停止使用本地候选，沿原主线构建即可。无业务数据回退步骤。
