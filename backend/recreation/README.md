# Studio 爆款视频复刻运行手册

在 `backend` 目录启动 Studio。除现有 Platform、PostgreSQL 和 Redis 配置外，复刻还需要：

| 变量 | 用途 |
|---|---|
| `STUDIO_RECREATION_DATA` | 启用试验接口；绝对路径，服务私有、可写，按账户和命令隔离。不可放在静态文件目录。 |
| `STUDIO_HYPIT_ROOT` | 已安装工作区依赖并完成构建的原版 `hypit-ai/hypit`，版本 `0.3.8`，提交 `11ddf34c`。 |
| `STUDIO_HYPIT_CHROME` | Hypit 本地合成用的浏览器可执行文件路径。 |
| `STUDIO_HYPIT_SKILL` | 固定提交的原版 Skill 压缩包，供应用导入并校验指南摘要。 |
| `STUDIO_RECREATION_CATALOG`、`STUDIO_RECREATION_LIBRARY` | 已发布目录 JSON 和只读媒体根目录；见下方打包说明。 |
| `STUDIO_SITE_MODE` | 独立 Studio 实例显式使用 `studio-only`。共用后端保持默认 `suite`，不因缺配置自动降级。 |

后台需要 Go 版 Studio、现有 PostgreSQL 和 Redis、Node、FFmpeg / ffprobe、Python 3.11+（Pillow）。`hypit/packages` 中是 Studio 的模型定义及执行适配器，原版 Hypit 的 Skill、编译、Build、状态和时间线仍由原包提供。工作目录内的依赖链接由 `project.setup` 创建，不能把本地运行目录打进源码。

通过已登录的 Studio 客户端 `POST /api/viral-recreations/runs`，请求为 `RecreationInput`。使用已采用的 `source`（视频 Resource ID）、`identity`（图片 Resource ID）、用户的 `prompt`、账户已安装的固定版 `skillId`、`director`、`image`、`video`、`ratio`、`resolution` 和稳定的 `commandId`。本轮试点验证 `gpt-6.2-astra`、`gpt-image-2.6-flare`、`seedance-2.0-ch04` 与 `seedance-2.0-mini-ch04`，720p。通过 `GET /api/viral-recreations/runs/:command` 查询，完成后按 `resourceId` 走 Studio 原有读取流程。重启后同一账户使用原命令和原输入继续。执行中关闭页面不取消任务。

## 制作约定 v1.7 · 2026-12-14

本版取代所有冲突的历史决定。功能页提供原视频、人物或物体图、修改要求、模型及规格，可选结合两类输入优化要求。助手与页面进入同一个任务，画布每份作品只显示一个视频复刻节点。

1. Studio 的 Pi 加载固定版本原版 Hypit Skill 和相关指南，先理解全片，追踪目标、动作、机位与遮挡。按画面自主切分、决定参考窗口、代表帧和组合，类似视角优先复用，不按手势制图，不按时长均分。模型只限定真实能力。独立工作并行。
2. 所选生图模型（优先 Image 2.6）直出全片共用的统一白底图，锁定身份、体型、服装与细节。机位编辑的 @image1 是对应原帧，@image2 是统一图。只替换指定目标，保留原景、画幅、位置、比例、动作、配角与遮挡。
3. 机位图使用模型返回的带景 Resource 原件。验证文件、回执与版本后直接定稿。取消机位白底、分离模型、缩放补白及一切后加工；不复看机位图，不因主观判断补图或循环重生。只在视频回片后剪辑评估。
4. 每次有目标的请求按序使用 @image1 统一白底图（外观），@image2 起为本段所选带景机位原件（构图、人物空间），@video1 为对应时段的带声原片（动作、节奏、机位、背景和声音）。Pi 根据勘片、计划与真实制图映射逐项写提示，要求目标从首次出镜至遮挡后再出现都保持替换后的身份与服装，其他人物与场景尽量不变。无目标的独立镜头可保留原片。
5. Hypit 编译执行，Studio 核对能力、时段覆盖、引用次序、版本、费用和恢复。优先原生音画。只有明确音频版权拒绝且用户选择后，才对失败段去声重试，复用成功段，按原时间线回填原声。Pi 对照真实回片选连续取用区间、标记问题时间；主观问题不阻止交付、不自动收费重做。用户可选单段重做。合成中断先找回原回片和剪辑记录，保存并回读成片。

**合成中断。** 从原任务继续。`timeline.json`、`facts/delivery.json` 和各素材回执固定帧区间、回片偏移、问题、画幅、帧率、音轨和原件版本。已有合成直接核对这些记录，跳过模型目录及 Pi；旧版原任务可从剪辑回执还原。已完成的 Build 取回输出，活跃的继续观察，执行进程丢失且原生状态明确失败时仅发起零模型请求的 `film-retry-N` 合成，保存后回读核对文件摘要。不要手工改任务状态。

`facts/scheduled.json` 标识新调度。Pi 在 `plan.json` 自主选择制作组、所需的 `cameraMs`、重点 `riskMs`、连续动作 `continues` 或同一闪回的 `reuseFromMs`。分组和镜头数量由内容决定。`schedule.py` 接收逐项制图回执，所选机位齐备的独立组即可定稿、准备原片窗口与发单。批次只限制视觉输入，`review-groups.json` 仅供旧工程恢复。单画布一次一个 Pi 会话，已提交的媒体可以并行执行，独立素材每次最多并发上传四个；Hypit 与平台继续执行渠道限额。

`inspection.py` 合并普通回片，每个选段仍绑定实际观察、原片时间、回片偏移和版本。确实依赖前一段时，Pi 先选择取用区间，再按需选 `bridgeMs`。只有在区间内、已经看过且不落在已标注问题中的画面，才会提取到 `bridge-*.png`，供下段定稿选择。若使用，按统一图、带景图、衔接图、对应带声原片的顺序发送；不会占用必需的机位图位置。普通硬切不受此约束。重复闪回按成片时间区分重做位置。`final-check.json` 记录编码成片的回看与音画测量；`unreviewed-*.json` 表示检查未完成，不能当成无问题。回看不发媒体任务。

遇到 Build 提前结束，继续核对已发出的 Studio 命令。仅对明确失败、未产生费用或结果、额度已释放的临时故障做有限退避重试（最多五次）。审核失败或费用不确定不走重试。表观质量不会触发自动付费重做。

**原件保存失败。** 刷新、重复提交创建请求只返回原任务。只有用户在原作品点击继续（`POST /api/viral-recreations/runs/:command/resume`）时，才允许处理该次失败记录中的 `result_capture_failed`。Studio 核对原任务、再向 Platform 查询同一请求。两份回执都必须明确执行失败、预扣已释放、无结算、无输出、原件不可恢复，且没有待写回的结果。任一条件不明时暂停。符合条件才用原指令和原素材新建缺失项，将 `retryOf` 关联到失败 Task。已成功的同批素材复用。如果新请求再次保存失败，需再次选择继续。这是补做，不能当成原结果恢复。其他媒体入口的恢复规则不变。

本地检查：在本目录运行 `python -m unittest -v test_worker`。在 `backend` 目录配置用于独立测试 schema 的 `CANVAS_TEST_POSTGRES_DSN`，运行 `go test ./internal/app -run 'Test(Recreation|StudioVideoObservation|StudioAgentImage|StudioAgentVisionVerifiedPixels|StudioCompressedVision|StudioInspectionRestores)'`。回放与真实出片分别记录。

## 测试站打包

在仓库根目录执行。前两行的上游路径、素材目录由部署者提供，输出目录不纳入 Git。原版来源为 [hypit-ai/hypit](https://github.com/hypit-ai/hypit/tree/11ddf34c5a5f20cc17e82e9277fc879d2c371fd3)，内部研究使用，保留上游 [LICENSE](https://github.com/hypit-ai/hypit/blob/11ddf34c5a5f20cc17e82e9277fc879d2c371fd3/LICENSE)。不得把用户安装的任意同名 Skill 当作受信制作指南。升级时同步核对固定提交、71 文件包摘要、八份必读资料摘要、模型适配与 Linux 合成。

```sh
python deploy/studio/prepare-recreation.py <hypit-checkout> <new-context> --version <version>
python deploy/studio/prepare-recreation-library.py <catalog-offline.json> <library-root> <published-only>
docker build --platform linux/amd64 -t <tag> -f deploy/studio/recreation.Dockerfile <new-context>
docker build --platform linux/amd64 -t <agent-tag> -f yingce-agent/Dockerfile .
```

使用独立 PostgreSQL、Redis 和持久化 `/data`，已发布素材单独只读挂载到 `/library`。旧挂载不要覆盖镜像中的 Go 程序、Pi 或迁移工具。套件测试站的边缘已剥去 `/studio`，因此只在该站的 Studio Web 容器使用生成的 `studio-nginx.conf`，将 API 恢复为 `/studio/api` 并保留 Host 与 Origin。静态资源按 `/studio/` 构建。运行 `migrate-schema up` 前核实数据库、兼容回退点、在途任务与挂载，严禁以空库覆盖现有库。

测试套件有独立 `yingce-agent`。设置 `YINGCE_AGENT_URL` 时后端转交独立服务执行，模型、费用和工具仍经 Go 桥接。要同时更新对应 Studio Agent 及后端，不能挂载旧的 `/app` 覆盖新 Pi。独立服务失败不降级为内嵌执行，防止同一步运行两次。未设置该变量的本地联调由同一 Studio 后端直接拉起 Node。

运行边界、真实测试和后续事项见[技术交接](HANDOFF.md)。
