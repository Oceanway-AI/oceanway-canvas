# 作品与素材目录同步专项验收

2026-12-15，WP-SUITE-001、WP-SUITE-CORE-001、WP-SUITE-DRAMA-001、WP-PLAT-029。用例采用 FS-SUITE-001 v0.59、DEV-X-01-010 v1.13 的项目归属条款。过程沿 PROC-SUITE-012，上一轮样本见[项目与素材组织](../project-materials-20261215/README.md)。

## 候选组合

| 仓库 | 本地分支与固定提交 | 本批改动 |
| --- | --- | --- |
| Platform | `feat/project-sync-20261215` 从 `38a7a318df0548a64bee2ce2d4d27d40772d3608` 到 `83bc00981bbf6ea8c43343675819fc6d36bd412b` | `00f9919b8e6b3b139ece4477fd10b52793802112` 提供媒体请求、SDK、契约、原任务和素材预留改动。之后两次提交只补测试和本地运行说明 |
| Canvas | `feat/shared-project-sync-20261215` 从 `c7690eda6b66df5d39a04f4dd106443e3b5c0311` 到 `55b93f586b8230477d885b5ab145115c46f613a2` | `01bef504d` 冻结来源，`dd6e4ac3b` 为 schema 115 和后台目录投递，`55b93f586` 为使用位置、接口与回跳 |
| SDK | `github.com/Oceanway-AI/oceanway-platform/platformclient v1.0.0-rc.9.0.20261215070020-00f9919b8e6b` | 模块摘要 `h1:Fnk/t09GOrTikPajFdGdhICLvpmDro9jW7gOhDqpe80=`，使用上述 Platform 的本地 Git 对象，未添加 replace 或发布 SDK |

## 观察结果

| 用例及范围 | 隔离验收 |
| --- | --- |
| TC-CORE-MAT-03 v2 | [升级与事务](../../../backend/internal/database/material_project_sync_test.go)在独立 PostgreSQL 17 schema 模拟从 114 升级并重复执行。1 个作品、主辅两张画布、1 张自由画布、1 张他空间画布最终产生 2 个待同步键。原排队任务状态、画布 ID 和输入未变，回滚改名不留投递。旧原生版本升级夹具重验通过 |
| TC-CORE-MAT-03 v2、TC-ASSET-PROJECT-01 v2 | [投递测试](../../../backend/internal/app/material_project_sync_test.go)只接受本机目录 PUT。无对应产品的授权时不投递。503 后重新构建服务对象，沿用相同修订。内容不变不重新发送。发送中改名，旧回执失效。缺少原件保留原清单，移除后只剩 2 条固定版本。自由画布删除和恢复保留原 ID。错版回执停在 conflict，不覆盖远端。未启动调度服务 |
| TC-DR-LAUNCH-04 v4 | [精确引用](../../../backend/internal/app/material_project_history_test.go)的初测漏掉声音样本和 Pi 会话素材。补充后保留当前、已引用旧版本、旧版试听音频与会话真实资源，未用版本不加入。他人声音和破损会话阻止不完整替换。造型、片段和历史输入位置用例同批通过 |
| TC-DR-LAUNCH-04 v4、TC-ASSET-PROJECT-04 v2 | [冻结测试](../../../backend/internal/app/studio_media_origin_test.go)覆盖制作、主辅画布、Agent 任务参数、无项目与自由画布，越权、空间、站点与预算不匹配均拒绝。移动辅助画布后，封存请求仍指向原作品，原任务定位不变。Platform 检查产品和授权，区分请求指纹，归档用原预留，未提供项目则留空。仅构造参数、任务和归档夹具 |
| TC-CORE-MAT-01、03 与 TC-ASSET-PROJECT-01、04 的定位子集 | [使用位置](../../../backend/internal/app/material_project_locations_test.go)按个人范围、画布与节点精确返回，同名主辅画布归入同一作品，自由画布另页可查。React 验证同名主辅、自由画布、旧片位置和目录状态。修复节点定位依赖父项目 ID，测试确认移入、移出和跨作品的旧地址失效。Platform 个人账号对照、同名作品及自由画布的项目数依次为 2、1、2。Console 核对 /studio 基址、无重复前缀和拒绝额外查询参数 |

Canvas 的既有投影与新投递两份 `T08-WIRE` 紧凑 JSON 各加一个换行后都与 Platform 的 `controller/testdata/materials-w2/drama-project-v2.json` 逐字节相同。SHA-256 为 `eab3a35dba48f2ec76c7680a991724c1234628d8cb279f42d9c834ec6cbecc20`。3 个版本对应 2 份素材。Platform 的回执计版本，目录按实际素材去重并计入生成来源。两仓用固定样本分侧验收，SDK 另走本机 HTTP。

## 免费重放

以下均在独立、可丢弃的测试库执行。Canvas 只向 `CANVAS_TEST_POSTGRES_DSN` 提供本次隔离 PostgreSQL。Platform 使用仓库测试脚本自己的临时 PostgreSQL 和对象夹具。没有启动业务服务、模型调用、原任务重试或付费请求。

尚未发布的 SDK 可在本机用包含该提交的 Platform 检出复核。先把 `PLATFORM_REPO` 指向该检出的绝对路径，保持命令级 Git 配置，不修改全局设置。

```sh
(cd backend && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.file://${PLATFORM_REPO}.insteadOf" GIT_CONFIG_VALUE_0="https://github.com/Oceanway-AI/oceanway-platform" GIT_ALLOW_PROTOCOL=file GOPROXY=direct GOPRIVATE="github.com/Oceanway-AI/oceanway-platform/*" go mod download -json github.com/Oceanway-AI/oceanway-platform/platformclient@00f9919b8e6b3b139ece4477fd10b52793802112)
```

在 Canvas 根目录，后端 3 包共 14 个顶层测试通过。前端 4 文件共 6 项通过，其中 Drama 组件夹具内的 30 项不重复计数。TypeScript 通过。

```sh
(cd backend && go test -p 3 -count=1 -v ./internal/app ./internal/database ./internal/handler -run '^Test(MaterialProjectNativePins|MaterialOriginFreeze|MaterialProjectDelivery|MaterialProjectIndependentLocations|WorkspaceMaterialUsageKeepsExactInputs|DramaMaterialProjectionSample|StudioSchema|DramaNativeAssetUpgradePreservesIdentitiesAndHistory|MaterialProjectSyncMigration|SiteOwnerCatalogAndPersistedRecovery|StudioProjectMaterialRemove|StudioProjectReferenceDirectory|StudioProjectReferenceConcurrent|WorkspaceProjectLifecycle)$')
(cd web && bun test ./test/drama-asset-workspace.test.tsx ./test/studio-workspace-projects.test.ts ./test/studio-workspace-entry.test.ts ./test/suite-native-canvas.test.ts)
(cd web && bun run typecheck)
```

在 Platform 根目录，SDK 编码和契约各 1 项，service 3 项，controller 4 项，带 materials_sdk 标签的 HTTP 用例 3 项通过。脚本报告提供方和 SDK 源码在执行期间保持一致。

```sh
(cd platformclient && go test -count=1 . ./contracts -run '^Test(MediaProjectCommandEncoding|PinnedReferenceClosure)$')
python3 scripts/platform-commercial-test.py --pg-bin /opt/homebrew/opt/postgresql@16/bin --packages service --filter '^Test(MaterialGenerationProjectAttribution|MaterialProjectRoutesUnderStudioBase|PlatformConsoleReturnPathStaticPagesExactAndBaseScoped)$'
python3 scripts/platform-commercial-test.py --pg-bin /opt/homebrew/opt/postgresql@16/bin --packages controller --filter '^Test(MaterialProjectCatalogUsageAndReplay|MaterialReferenceProjectSnapshots|MaterialArchiveFrozenProjectOrNone|MaterialPersonalProjectAndFreeCanvas)$'
PATH=/opt/homebrew/opt/postgresql@16/bin:$PATH python3 scripts/platform-materials-sdk-test.py --sdk platformclient --output-dir .local/cache/psdk-sync-$(date +%s) --filter '^Test(MaterialsSDKReferencesAccessAndProject|MaterialsSDKConsoleNavigation|MaterialsSDKCrossProductOriginalReuseAndIndependentReferences)$'
```

## 切换边界

- 未改运行库和站点，未推送两仓代码或构建镜像。原 Drama 工作区 3 个文件的 `git diff --binary HEAD` 摘要仍为 `aed37d748b530513a59eeb3ca36eeb08a2e14f7dac76fa9f45a8880c341dc0fa`，集成工作区的 17 项仍封存。
- 后续先发布 Platform 与可解析的配套 SDK，再切换 Canvas。核对身份配置中各站相对路径 `/projects/` 和 Studio 的 `/canvas/`，保留原前缀。备份后才执行 115。历史主键冲突先比对身份与修订，不以名称合并或强制覆盖。无有效授权时保持本地待同步，间接变更约每 10 分钟核对，状态可在原页面刷新。
- 当前可直接停用候选。实际部署后回退需配套快照、应用版本及目录修订对账。未验证线上历史映射、真实登录跨设备、完整团队空间、收费生成和全量 CI。
