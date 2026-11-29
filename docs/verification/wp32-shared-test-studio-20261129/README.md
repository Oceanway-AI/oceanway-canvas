# WP32 Studio 共享测试环境更新

记录时间：2026-11-29，最终现场复核 `2026-11-29T08:00:42Z`。本记录仅覆盖
ow-test 的 Studio backend/web 更新和免费只读验收。执行依据为用户已确认的
最终代码合并及共享测试切换，沿 WP-PLAT-032 消费者范围收口。

## 固定版本

- 运行源码：`8369ba1f151f388b28a376cb2d4060537890c978`，tree
  `d5a151c5be1950d684943dc3b1b0f0171a546cad`。包含原生最终账单确认 PR #37
  和已合并的助手 UI PR #38，协调方冻结该版本后停止追逐其他并行 main 更新。
- PR #37 的检查运行 `46224130232`、PR #38 最终提交 `1abab36c` 的检查运行
  `46238769713` 均为 8 个 job 成功；PR #38 最终提交和合并提交 tree 相同。
- 切换前 backend/web 为 `72d733399a63a3f3937081716be90196f502c89c`。
- Agent 保持 `0240dab794ba7fb66f6177e5de99fdf7344214d3`，容器 ID 未变，
  后端仍通过原 `yingce-agent` 服务连接。72d 至 8369 没有 Agent 源码改动。
- 同步观测到 Platform `da71903f01364830044e0696dd5ff1fee3d4a522`、
  Drama `126720d542a5f02c2bb3e8d9f69bc4771556dab8`；二者由协调任务部署，
  本次没有改动其服务字段、容器或数据库。

本记录的后续 docs-only 提交不改变运行源码标签；运行制品仍明确对应 8369。
本次未派发全局 Publish，未改生产，未部署 Media Gateway。

## 构建与切换

后端沿现有 Go 1.25.14、linux/amd64、CGO_ENABLED=0、正式 SDK rc.8 和原缓存
构建 server/migrate-schema，并显式注入 8369 提交和构建时间。没有执行迁移，
`CANVAS_AUTO_MIGRATE=false` 保持不变。前端采用原锁文件和已有依赖，Bun 1.3.14、
Vite 8.1.5，本地生成 `/studio` 静态包；packageManager 的声明仍为 Bun 1.3.9，
未改锁文件或安装依赖。保留既有大 chunk / dynamic import 构建提示。

两个运行镜像均由现场 72d 镜像增量构建，替换本组件可执行文件或静态产物。
source/web 归档在传输两端校验 SHA256 一致。完整摘要见 `deployed.json` 和
`postcheck.json`，核心制品如下：

| 制品 | SHA256 |
| --- | --- |
| source.tgz | `af093b211e1dc8221c9f417378df10e636e19c5e321314109f7497eef9a1dafe` |
| server | `82228f3fde087eeac97761f3716781d2a74a440782cbd75f5d802ebfa01722c8` |
| migrate-schema（未执行） | `b16668988d3ce670b81629ed49ebaf4bbd2907b51c12acd09f03d364b92e6ac7` |
| web-dist.tar.gz | `abc54023573cc7f73f99e1641cd484b0441856c1451b7c7a8bb5e830c5eff926` |
| backend image | `a1e0be43f6ddf55934547a9970b019bea167521df23a0e275450a2b6e3b9f497` |
| web image | `80f92bb4d1939391cd4cbacab9cf64592783e6e2dfed8f82db331a97a539a994` |

切换使用 ow-test 共享原子目录锁 `.wp019-compose-update.lock`，锁内重新读取
现行 Compose，只修改 Studio 两服务的 image 与 source 标签，再执行这两服务的
`up -d --no-deps`。其他服务定义逐项断言未变，环境和持久挂载逐项核对一致。
只重载 Studio edge 和共享路径 edge 的 nginx，以刷新解析的容器地址。
最终共享锁已释放；余盘 34,417,364,992 bytes，约 32.05 GiB，高于 30 GiB 门槛。
Platform 原 4 GiB 构建预留已由其 Owner 在切换前正式释放。

## 现场验收

- backend/web 均 healthy。实际 `/proc/1/exe` SHA256 与上述 server 制品一致；
  readiness 返回源码 8369、Go 1.25.14，schema 当前/预期均 102，活动 Worker 任务 0。
- 15 项 HTTP 检查全部 200，覆盖 `/studio/`、`/studio/tasks`、readiness、
  入口引用的 JS/CSS、普通免费种子用户 profile 和其 Tasks 列表。
  公网 HTML SHA256 与本次静态包一致，旧 72d 的一个哈希 JS 仍可读取且摘要一致。
- backend 到原 Agent 的 healthz 正常，active/queued 都为 0；Agent 未重建。
- 原文本、图片、视频三笔已成功 Task 在 PostgreSQL `READ ONLY` 事务内取证，
  ID 摘要、状态和完整行 SHA256 在切换前后完全相同，未重放原命令。
- 昨日原任务 Owner 的旧会话已返回 401/unauthorized，未伪造恢复验证。
  获授权的当前种子用户只读 profile/空 Tasks 返回 200，查三笔他人原 Task
  均返回 404/not_found。数据库保全证据和当前用户 HTTP 权限证据分开登记。
  使用完已立即通知会话 Owner 注销临时会话；本记录不保存 Cookie 或令牌。
- 本次生成 POST 为 0、迁移为 0、财务调账为 0；配置、持久数据库、会话存储、
  原任务回执和原素材均未迁移或重置。

这是已部署制品的健康、静态资源、权限和旧数据保全验收，不是新的付费出片、
真实 Agent 生成或浏览器交互全量验收。原生最终账单分支的隔离 PostgreSQL/Redis
专项结果见 `../wp32-native-final-consent-20261129/`；助手 UI 的本机浏览器
范围见 `../agent-ui-port-20261129/`。后续用户可在
`https://test.oceanway.tech/studio/` 使用自己的登录态继续产品流程测试。

服务器原始构建、部署日志及私有 Compose 快照保留在任务所属 release 目录；
本目录只保存去除宿主机私有挂载源路径后的元信息、HTTP 状态、摘要及断言结果。
