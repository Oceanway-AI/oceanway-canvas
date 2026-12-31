# 共享测试站作品与素材同步切换

2026-12-15 16:21 至 16:23（北京时间），`test.oceanway.tech`。沿 [前一批隔离专项](README.md) 和 PROC-SUITE-012，覆盖 WP-SUITE-001、CORE、DRAMA 与 WP-PLAT-029 的个人目录子集。仅切换测试站。未启动旧任务、调用生成或执行重试。

## 制品与数据版本

| 对象 | 版本 | 本次核对 |
| --- | --- | --- |
| Platform | `739b30ccde59` → `83bc00981bbf6ea8c43343675819fc6d36bd412b` | 实际返回 `test-83bc00981b`，含 Console。素材归档 worker 保留原容器 |
| Drama | `4d524fa35`，114 → `34ddee64e9ddac8fe49d4681d6b7e93c9da14e2d`，116 | 先应用原 115，再加 116。前端 2020 个制品文件，另保留原静态资源供已打开页面使用 |
| Studio | `054f8bd5a`，115 → 同一 Canvas 构建，116 | 复刻 115 保持在站校验值，原 7 条运行和 3 条草稿保留。前端 2212 个制品文件 |
| SDK | `platformclient v1.0.0-rc.9.0.20261215070020-00f9919b8e6b` | 固定 Go 模块，未单独发布远端 SDK |

Canvas 在独立工作区合并本地 `95849b586` 和在站 Studio `054f8bd5a`。原隔离库的目录同步 115 未上站，实际迁移使用 116。更新历史迁移测试夹具，使旧表列和迁移历史与 112 一致。生产库和其他工作区未改动。

Linux amd64 制品在切换前核对 SHA-256，保留同批 `manifest.json` 和运行交接单 `lease.json`。

```text
337a19faf0c76354e4f480f9d7ced83489846476c5753cc0a4b2193f5cb2105e  new-api
40b96e64871e7b09c87d37c6dce7ebda3af016dfb9a0180f4be1df849b0abd38  yingce-backend
20b4128d1b2a92b264f36c558c8ea099c77cbff57ffc097458ad4175cc95904a  migrate-schema
442242d5a22ab5d819b9d09fa907e429f9fbaad332a2c6db6ae7785307098d87  drama/index.html
00200f9cf8d594b3ac2ec18ab5e6cf779a9ab6c4ab08d99b601c73cd724e98a8  studio/index.html
1899602c2dc94952b6fd00d60971f5c43e3dc02c30406ec36c170cb185b3d4f7  manifest.json
```

## 免费验收

- 独立 PostgreSQL 17，Go 21 个顶层测试通过，涉及 114、在站 115 到 116 的迁移、归属、旧数据、回执、权限及复刻。Bun 7 文件 23 项通过，类型检查和两个入口构建通过。Go 仅在隔离测试库设置 `CANVAS_TEST_POSTGRES_DSN`，不连站点数据库跑测试。
- 切换前分别对三个库执行自定义格式备份，检查目录并完整读出至空设备。下表为受控目录内结果，未做还原演练。比较范围排除新增目录及正常授权更新。Studio 的 `studio_executions` 大字段全量摘要超时，改核 `task_id, state, released, xmin, ctid`，其余业务表按行排序摘要比较。
- 执行前后均检查在途、未结和恢复入口。没有发布新命令，未更改预算、执行开关、历史作品或素材文件。

| 备份 | 字节 | SHA-256 前 16 位 | 切换前后 |
| --- | ---: | --- | --- |
| platform.dump | 94970633 | `31a2256fe38e87b0` | 12 项无差异。4105 任务、1142 生成命令、18 预算、2222 素材、2222 版本 |
| drama.dump | 12702145 | `d8d7677bba0bded6` | 61 表无差异。5 作品、104 任务、75 作业、16 命令、33 视频版本、36 资源 |
| studio.dump | 2534788092 | `084440b1f2047b31` | 62 表核对无差异。983 任务、28 自由画布，保留 90 条 Agent 执行 |

TC-CORE-MAT-03 v2、TC-DR-LAUNCH-04 v4、TC-ASSET-PROJECT-01/04 v2 本轮核对在站目录、回执修订和版本关联。对照应用已同步快照与 Platform 生效成员的产品、项目、素材及版本四元组，双向差集为空。原 21 条 creative 目录保留。

```text
drama   synced  2   pending 3   pinned  34
studio  synced 23   pending 5   pinned 180
exact matched versions 214 214 0
```

其余 3 部作品和 5 张画布缺少对应产品授权，保留原件并等待有效授权，未代开权限。Commerce 109 的两条旧记录缺少对应项目头，需单独保护原名称、状态与时间，本次未动。

重启间短时 502 和 TLS 连接中断已恢复。实际 HTTPS 验收如下。

```text
200 /api/status  test-83bc00981b
200 /console/assets  static/js/index.9ccd92cc77.js
200 /drama/api/health  ready 116/116 34ddee64e9dd
200 /studio/api/health ready 116/116 34ddee64e9dd
200 /drama/projects /drama/assets   assets/index-H4UTTPVE.js
200 /studio/projects /studio/assets assets/index-n8DZ_Eq7.js
401 /drama/api/workspace/projects /studio/api/workspace/projects (anonymous)
```

三个入口脚本摘要匹配，已登录浏览器打开 Drama 项目列表可见两部作品。没有用新生成、跨设备写入或生产流量作验证。

## 接续

在原测试主机 `/opt/oceanway-test/releases/suite-sync-34ddee64e-83bc0098` 保留三份备份与上版配置。Platform 当前配置绑定该目录的 `bin/new-api`。Drama 和 Studio 分别叠加 `drama.override.json`、`studio.override.json`，使用该目录的二进制和各自静态目录。迁机须重新确认生效挂载与数据库，增量同步本批和切换后写入。若回退，先保护新增写入，再按上版配置和对应数据版本共同恢复并复核目录修订。禁止直接降级 116 或用早期预传清单覆盖当前站点。
