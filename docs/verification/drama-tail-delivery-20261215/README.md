# Drama 原视频发布与尾帧交接

2026-12-15，北京时间。WP-SUITE-DRAMA-001 D03，FS-SUITE-001 v0.56 AC05、AC06，TC-DR-LAUNCH-02 v11 发布等待子集。服务只更新正式测试站 Drama，Platform 739b30cc 和数据库版本 114 保持。

## 现场与实现

- 08:44:59.755 视频返回成功，.795 原件访问批次 HTTP 200，.805 作业报告“素材访问地址无效”。日志没有逐项响应正文。相同文件 08:45:42 才完成发布，发布后 HEAD 200。原始故障依据时间线与服务合同定位，未重放线上请求。
- 08:59:17 另一次原结果处理已受理，08:59:54 原视频作业成功，已存尾帧。此事早于本轮切换，验收未执行该命令。
- Canvas e8e927514de66c0d07be9922758b374ca03346ec，源码树 3be3880057d0e290345a460bde8cb02481688e3c。仅当 Platform 原件访问结果与请求项目匹配、错误码为 materials_variant_not_ready 且 retryable 为真时继续等待。正常结果仍检查原件身份、有效期、HTTPS 和出站目标。原作业保存下次检查时间与 5 分钟期限，先按 5 秒、1 分钟后按 15 秒检查。按现有调度节拍执行。不得复用已过期链接、生成新任务或重复结算。
- 制片台与画布沿用原视频和任务区域。原任务成功且作业仍在后处理时，作业视图提供 preparingTail 和 taskStage。上一段真实尾帧就绪方可解除接续依赖。

## 隔离验证

- 独立 PostgreSQL 17 本地 Unix socket，仅测试库。Platform service 的 TestPublicMaterialDeliveryPostgresPendingFileDoesNotIssueDownload、TestPublicMaterialUploadPostgresPublicationFailureKeepsSealedUploadRecoverable 均通过。
- 后端 internal/app 指定 TestStudioInternalOriginalPublication、TestStudioDerivedMaterialRoundTrip、TestDramaTailWaitsForPublishedOriginal、TestStudioDramaReprocessCommandRejectsChangedSegmentOrTask，go test -race 共 4 个顶层用例通过。客户端接本机 HTTP / TLS 夹具，首次等待不取文件。段作业使用已完成任务夹具和提取钩子，验证异步结果交接、冷却与期限重读、就绪、超时、单次尝试和单个版本。未创建线上任务。
- VITE_APP_PRODUCT=drama 下 bun test ./test/drama-console-workspace.test.tsx ./test/drama-live-workflow.test.ts 共 13 项通过，含制片台包装用例内的 24 项和 12 项共享工作流检查。先修正旧的 23 项计数，并按正式产品模式提供共享目录夹具。类型、ESLint、gofmt、构建通过。Vite 保留既有的动态导入同时被静态导入警告。未执行全量 CI 或收费验收。

## 首次上线与复核

- 09:18:47 在共享发布锁内切换 API 和 Web，健康检查用时 8.3 秒。前端以 /drama 为基路径、产品为 drama。linux/amd64 API 二进制 SHA-256 为 `479ba3ef0dcd1b89d2940aa5ca64b6a955836b6a2244227e910a2bf449766160`。index.html 为 `71504e26fd246897eaaba1695133dff4f1fdb8e6e59c3e7e2ae06cbfb998caa6`。线上入口、制片台和画布资源与本地摘要一致。HTTPS health 业务码 0，ready 为真，提交与 schema 相符。
- 切换前后、浏览器复验后 61 张业务表数量和逐行摘要相同。5 个作品、9 集、17 段、33 个历史版本、36 个素材引用、104 条任务、75 条作业、16 条命令均保留。非终态任务和作业均 0。历史 segment.generate 受理记录关联的任务及作业已经成功。未操作生成、重试、重新处理或 Agent。
- 只读浏览器新标签打开原第一集。第 1 段视频已生成，第 2 段显示第 1 段正片尾帧，预览图实际加载 180 × 320。模型总上限 9 张，8/10 张本段参考外加 1 张尾帧，核价 1490.4 积分，按钮可用。未点击提交。运行 0、排队 0。线上验证仅覆盖既有结果，新出片时的发布延迟与超时在本机模拟。
- 回退组合为 Web 2e39df1af、API d78a4c96c，复核原配置和两个制品摘要。保留前端旧资源兼容已打开的页面。API 原目录和迁移工具所在目录仍被恢复配置、挂载引用，保留并登记，不删除共享文件。清理本次两个传输包，残留 0，磁盘剩余 55.48 GiB。未切换其他服务。独立附图分配候选 dfbac01a6 未随本轮发布。
