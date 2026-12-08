# 原生短剧 UI 交付记录

> 2026-12-08：用户要求撤销 PR #44。本次回退恢复其合并前的短剧业务源码；本文保留原交付证据，仅适用于固定历史提交 `ee803acb`，不代表当前 main 或运行环境。回退范围见 [回退记录](../revert-pr44-20261208/README.md)。

当前源码已于2026-12-01通过 [PR #44](https://github.com/Oceanway-AI/oceanway-canvas/pull/44) 合入 `main`，合并提交为 `ee803acb84438f13d1e30464321dc96923980502`。技术接手先读 [接手说明](HANDOFF.md)，其中列出代码位置、本机启动方式及正式业务联调顺序。

本轮采用 Canvas 原生短剧模块，适配用户认可的 Drama 工作台 UI 和交互。原生后端与创作数据流程保留，前端补齐资产匹配与 @ 引用、自由阶段导航及高级功能折叠。已完成源码/UI交付；正式短剧入口、真实生成及部署尚未启用或验收。

下文保留分阶段证据。其中“仅上传分支”“未合并”和 Windows 全量检查失败只描述当时批次；当前合并状态以上文为准，前端质量检查以以下 Linux 复验为准。合并后查询 GitHub Actions 尚无运行记录，不据此宣称远端 CI 或部署通过。

## 合并前Linux复验（2026-12-01）

用户追加授权GitHub合并后，按CI固定Bun1.3.9在Ubuntu24.04 WSL独立检出、冻结安装依赖。对干净提交 `9fabc6aa56065d8d78d82af58c5ea46e542b700f` 执行根验证脚本，**共4项、失败0项、用时131.9秒**；format、typecheck、lint、完整test通过，主测试集3286 pass/0 fail、483个文件。结果见[合并检查](merge-checks.json)及`logs/merge-linux-*.log`。这替代先前Windows环境未完成的前端质量结论，旧失败记录保留为历史。

Linux首轮仅剩旧视频恢复夹具失败，在原main `96d83a6b` 独立检出也复现。当前首页按既有合同仅从具名conversation恢复历史，旧夹具却打开裸地址；9fabc6aa只补打开`/create?conversation=legacy`并恢复原URL三行，原断言与业务逻辑均保持。最终检出的源码与原功能分支相同；本轮无后端或预演台改动，脚本按范围未运行对应检查，真实生成/PG/Redis/生产仍未联验。

## v1.4 原版交互与全 UI 复查（首次上传批次）

用户指出旧版漏掉分集hover、资产分类和生成操作区，要求“能做到和原来一样的尽量一样”。采用PRD v2.5、FS/REV/WP/PROC v1.4；从29dbfbad继续，原版仍为73f7d7ec。新增与修正均在真实`web/src/pages/projects/`页面。

- 分集双箭头悬停展开剧本与当集资产、缩略图放大；卡片铅笔改名、成片直达。
- 资产栏分类/计数、搜索、范围、折叠、列表/网格与hover操作；高级参考、音色和排序保留。
- 提示词放大/恢复和当前草稿复制，渐变AI/白色生成命令；剧本可拖动/缩放/折叠的非模态浮窗。
- 视频独立播放/暂停、进度、音量、全屏及连续播放；三栏/时间线鼠标或键盘调尺寸。切段/切集/编辑停止连续播放。
- 首页导入、原生创建/设置、模型弹层、音色/造型、分镜/成片皮肤及窄屏问题修正。

TC-DU-15 v1.0和五项保真结论见[当前设计QA](../../../design-qa.md)。`all-compare-console.jpg`、`all-compare-hover.jpg`、`all-compare-home.jpg`及四张`all-focus-*.jpg`为原尺寸组合对照；`all-target-*.jpg`包含其它页面/弹层、1098深浅、932常规和390移动证据。最后浏览器warn/error为空。预览仍是隔离HTTP夹具，未接真实生成，用户`.local/drama-preview/state.json`未重置。

源码提交 `727fdf878b5572091c3fdccd1479ef0bdbc7d101` 已上传原功能分支。最终 `bun run build` 含TypeScript通过，Vite 8.40秒；短剧专项14 pass/0 fail。干净提交执行 `bun scripts/verify-before-push.mjs --jobs 2`，总结为“共 4 项，失败 1 项，用时 218.2s（并行 2）”：format、typecheck、lint通过，完整test出现23条失败记录（含子进程），随后Windows Bun 1.3.14 segmentation fault、退出3，未完成全量测试。格式测试中的2条超时单独复跑9 pass/0 fail，不替代完整test结论。

失败测试与相关Agent/画布/同步模块未在本批次修改；没有把全部失败归为同一根因。当时仅交付不触发CI的功能分支，尚未建PR、合并main、打tag或部署。后续已完成上文 Linux 复验及 PR #44 合并；真实身份、生成与PG/Redis仍未联验。摘要见[本批次检查](interaction-checks.json)，源码和32张当前截图摘要见[本批次清单](interaction-manifest.json)，旧manifest/push-checks仅代表历史版本。

Docs流程登记close通过；redirects与registry通过，docs:test仍为29通过/25项Windows symlink EPERM，docs:check仍为9个已有Platform文档front matter解析失败。保留共享Docs工作树，规范未提交或发布。上述工程检查与本机UI复验分别记录。

## 历史 v1.3 固定版本与范围

- 实施提交：`52f06f78`；父提交 / Canvas 基线：`96d83a6b05843478168b6d156fdfe9eb4f468148`。
- 视觉来源：`Oceanway-AI/oceanway-drama`，提交 `73f7d7ecaf770a9680e874d6e997943bc139e8c9`。
- 采用规范：PDOC-STUDIO-03-002 v2.5、FS-STUDIO-002 v1.3、REV-STUDIO-005 v1.3、WP-STUDIO-021 v1.3、PROC-STUDIO-021-001 v1.3。Docs 开始基线为 `5b942436a5faf852117e46e9a5ccf71cfae64c25`，本轮规范修改尚未发布。
- [视觉验收](../../../design-qa.md) 与本目录 `screenshots/` 保存来源及实现对照。

改造直接位于原生 `web/src/pages/projects/`：项目首页、创建、剧本、资产、分集总览和单集视频工作台。已采用单顶栏、资产/提示词/预览三栏、底部片段条及按需打开的详情；高级设置折叠，内部工程话语移出产品界面。

阶段可自由切换和编辑，移除全局暂停与样片审阅墙。新建项目使用原生 `reviewMode=auto`、`videoContinuity=parallel`；旧项目只在用户显式生成时经原设置 API 切换 auto，打开页面不写入。图片和视频仍按原生操作生成。

全剧或当前片段支持资产匹配：保留原有引用和上传资源身份，处理长名称、别名、重名选择、对白及离场排除，使用原更新 API 保存引用和提示词。保存前重读并检测变化，部分失败保留已成功项；此检查不是服务端 CAS。API 类型只补充已有 endpoint 的可选 `videoPromptOverride`。

后端、正式应用/路由入口、release gate、依赖锁文件保持基线。Canvas 原生章节、分集、分镜与提示词流程保留，没有移入来源 UI 的导演级/专业级二次分镜流程。

## 启动

按 [预览说明](../../../web/tools/drama-preview/README.md) 准备来源仓库媒体，从 `web/` 运行：

```sh
bun run vite --config tools/drama-preview/vite.config.ts
```

默认使用同级的 `oceanway-drama/`；不同位置通过 `DRAMA_DONOR_ROOT` 指定。工作台入口：<http://127.0.0.1:18802/projects/drama-preview/e/ep-1?segment=0>。仅监听 loopback，固定端口 18802。

示例数据为两集，每集三个片段、每片段两个镜头。编辑存入忽略的 `.local/drama-preview/state.json`，不包含在 Git 中。使用既有视频与真实帧；模型生成、重试、发布、上传、新建及未支持操作返回明确的 409，不连接真实后端、不伪造模型成功。

## 已执行验证

| 范围 | 结果 |
| --- | --- |
| 本机真实页面 | 导航、搜索、筛选、详情、片段切换、提示词保存刷新、资产匹配与去重、设置保存、镜头抽屉、视频播放通过 |
| 自由操作 | paused 示例仍可导航和编辑；生成不弹样片审阅墙；旧 sample 设置转 auto，mediaMode 仍为 manual |
| Product Design | 四页同尺寸组合及五张局部对照；1440 深浅主题、1098 四页、820 剧本、390 窄屏及正常932宽度通过；用户已确认 |
| 专项测试 | `bun test src/lib/drama/asset-match.test.ts src/lib/drama/storyboard.test.ts src/lib/drama/asset-prompt.test.ts`：14 pass、0 fail |
| 构建 | `bun run build` 包含 TypeScript 通过，Vite 14.44 秒；保留既有大包和动态导入提醒 |
| UI 检查 | `bun run lint` 通过；最终刷新后浏览器 warn/error 为空 |

历史浏览器输出与构建/专项日志在本机验收缓存保留；随分支提供视觉对照截图及浏览器最终 JSON。

2026-12-01 在干净提交 `599e77f92a84bdf5c86d2ddc0e0d167d5c8bf9c7` 上执行推送前脚本。第一次并行4项中，登录测试的子进程30秒超时；单独复跑6项通过。降低并发后再次执行 `bun scripts/verify-before-push.mjs --jobs 2`，实际总结为 **共4项，失败2项，用时239.8s（并行2）**：typecheck和lint通过；format遇到Git子进程异常，随后用相同base/head单独重跑通过；完整test在21条断言失败后因Windows Bun v1.3.14 segmentation fault退出，无法取得完整套件结论。原始输出保存在忽略的 `.local/cache/verify/`，摘要见 [push-checks.json](push-checks.json)。

这21条失败分布在11个未修改的测试文件；已核对相关Agent、画布、同步和工作流文件与基线无差异。部分静态断言期待LF而工作树为CRLF，另有超时、同步行为及shell脚本失败，不能将全部失败归为同一原因。本轮没有修订这些测试或无关模块。本轮短剧专项在同一提交再次执行为14 pass、0 fail。

因此该历史批次只上传功能分支，当时不宣称全量质量检查通过。仓库现有Quality工作流只在PR、特定旧分支或手动调用触发；镜像发布只由main、版本tag或手动调用触发。该次功能分支上传未创建发布tag或合并main；后续 Linux 质量检查和实际合并见本页顶部。

## 未覆盖与接续

正式 Studio 的 short-drama gate 仍关闭，原生后端短剧路由尚未注册到 `RegisterStudioAPI`。这些是换皮前已有的正式应用边界，本轮没有新增阶段锁。没有验证真实登录、PostgreSQL/Redis、Platform、模型账务、上传、worker 和生产恢复；源码定位与接续顺序见 [接手说明](HANDOFF.md#正式业务接续顺序)。

真实任务明细的内部字段过滤及异步生成和编辑的竞态只做了源码检查。未做完整屏幕阅读器验收。

Docs 的 workflow start/close、redirects、registry 已通过；docs:test 有25项 Windows symlink EPERM，docs:check 有9项已有 Platform front matter 失败。这些是独立 Docs 工作区问题，本轮没有修改其他会话文件或将失败称为通过；规范仍未提交和推送。
