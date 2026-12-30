# 统一素材入口和作品资产 · 2026-12-15

WP-SUITE-001、WP-SUITE-CORE-001、WP-SUITE-DRAMA-001。沿 PRD-SUITE-001 v0.20、FS-SUITE-001 v0.60、DEV-X-01-010 v1.13。项目身份和目录投递沿 [前一轮证据](../project-sync-20261215/README.md)。

## 候选组合

- Canvas `feat/shared-library-20261215` 从 `6b189d66e` 到 `a581e5621c25265f91af92c2e30841ae786ea3d3`。共享读取、选择、画布及 Agent 为 `d801708bf`，Studio 为 `a4c837376`，Commerce 为 `aab0b19d0`，Drama 为 `a581e5621`。
- Platform `feat/platform-unified-library-20261215` 的 `f83457b8616313a9476a8b84429182d1d8873602`。沿原 platformclient 版本及数据结构。项目生成结果要求提供端支持 `usage=origin`，最近使用要求支持 `sort=recent`，如切换环境需先提供端再消费端。此轮未改 SDK、数据库版本、运行配置、旧队列和已存文件。

## 隔离验证

| 用例 | 结果 |
| --- | --- |
| AC04 v7、TC-CORE-MAT-03 v3 | 实际页面和选择器挂载在 Happy DOM。首次文件列表仅读容量与文件。专业资产另查业务库。工作区成员版本变化、403、空结果、同名项目不会回填其他范围。选用精确文件版本，复用原手工标题。自由画布只绑定文件。通用项目移出保留文件，手工节点占用会阻止移出 |
| TC-DR-LAUNCH-04 v5 | 项目链接替代旧名称缓存。角色、场景、道具读取已就绪的自有当前形象。旧图、外部账号图片不能冒充当前形象。项目文件和本项目生成结果分开查询，手动参考单列。验证原生角色与造型跨作品独立编辑、声音、工作台位置、Agent 只读上下文及选图版本 |
| TC-ASSET-PROJECT-01、04 v3 的消费端 | 项目以产品和 ID 共同过滤。SDK 透传项目、来源、收藏、使用和排序参数。缺一半标识、未带项目查询原始归属、非法收藏条件均拒绝。提供端的项目计数、有效引用时间及 Console 结果见 Platform 同名目录 |

首次复现列表携带过期项目、道具缺图。扩大范围后复现异常角色跨账号封面，再验证项目详情同样拒绝。旧测试夹具缺少角色表、分站路由和加载状态仍按旧行为断言，按实际入口修正后重跑。改动未写入原有独立开发树。

[最终通过项](results.json) 由本次测试输出提取。Canvas Web 的 28 个文件合计 106 项通过，459 条断言。Go 使用本轮独立 PostgreSQL 17，app 20 项与 13 个子例、handler 3 项通过，无跳过。Web 类型检查、改动文件 ESLint 和 Prettier 检查、git diff --check 通过。

- Web 在 `web` 下对结果清单中的文件运行 `bun test`。组件请求用本机适配器，确认、回收与绑定走合成数据。
- Go 在 `backend` 下显式指定空的隔离库 `CANVAS_TEST_POSTGRES_DSN`，运行 `go test -count=1 ./internal/app ./internal/handler -run '^Test(LibraryDisplay|ProjectAssetImage|ConfirmChapterVisual|BindProjectAssetImage|UserAssets|ProjectAssetsPage|CloudAgentDramaReadsReportSourceAndFreshness|WorkspaceMaterialUsage|DramaMaterialProjection|DramaAsset|DramaCastImportCopiesGraphAndIsolatesEdits|BindProjectCharacterVoice|CharacterVoiceRebind|CreateProjectCharacterCandidates|StudioProjectMaterialRemove|StudioAccountLibrary|StudioMaterialLibraryScope)'`。本次临时集群已关闭。
- 未执行付费生成、旧任务重试、真实采用写入、全量 CI、浏览器实站或真实团队会话。个人工作区以现有授权为准。复查时在同一账号比对两站文件、同名作品、主要及辅助画布和历史引用。保留测试站旧版直至另行切换。
