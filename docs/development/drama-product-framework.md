# Drama 产品外层框架

2026-12-04，沿 WP-SUITE-DRAMA-001 接续。用户要求先建设整体框架，影视制作由「梳理 OAC 漫剧拆解流程 (3)」继续推进。本批在 `codex/drama-outer-framework-20261204` 开发，采用影视工作区提交 `68cb8db6739612045ba1ac992090333a8dafe17d`。

用户随后明确 Drama 使用原 Drama UI。当前 `/drama` 已独立使用原项目的 Post 外壳，之前 Studio 外壳的框架尝试不作为交付界面。原 UI 来源固定为 `oceanway-drama` 远端 main `e36ff8172644252e42ba60cb627ec3488b7b3a30`（2026-12-04 fetch 核对），本轮涉及的外壳与本地 `e2364eb` 无差异。

## 页面关系

```mermaid
flowchart TD
  Studio[Studio 导航] --> Drama[Drama 工作台 /drama]
  Drama --> Film[影视制作 /drama/film]
  Drama --> Scripts[独立剧本 /drama/scripts]
  Drama --> Restyle[转绘 /drama/restyle]
  Drama --> Assets[资产库 /drama/assets]
  Drama --> Space[空间 /drama/space]
  Drama --> Team[团队 /drama/team]
  Drama --> Account[账户 /drama/account]
  Film --> Projects[现有影视工作台 /projects]
  Assets --> Library[现有素材库 /assets]
  Account --> Settings[现有账户设置 /settings]
  Drama --> Canvas[Studio 自由创作入口]
```

## 文件职责

| 位置 | 职责 |
| --- | --- |
| `web/src/lib/drama/product-navigation.ts` | 产品模块唯一清单、固定路径、模块查询与标题。作品内的剧本／资产／分集继续在影视域维护 |
| `web/src/pages/drama/` | 工作台首页、模块容器、筹备中状态及未知模块恢复入口。后续业务按模块接入容器 |
| `web/src/layouts/drama-layout.tsx` | 迁入原 PostRail / PostShellFrame，接宿主路由与用户会话，保留窄侧栏、原生 dialog 手机导航、顶部上下文及底栏 |
| `web/src/layouts/drama/` | 原 Post tokens、外壳 CSS 与宿主隔离适配；所有规则限定在 `.drama-product-root`，不设置 Studio 全局主题 |
| `web/src/layouts/user-layout.tsx` | `/drama` 选择 DramaLayout；共用一个 Agent 实例，在框架中隐藏其 Studio UI，返回后继续使用原实例 |
| `web/src/components/layout/workspace-sidebar-nav.tsx` | 仅新增 Studio 到 Drama 的导航入口 |
| `web/src/lib/workspace-route-modules.ts` | 实际页面的懒加载与悬停预取 |
| `web/src/router.tsx` | `/drama/*` 进入原登录及 `shortDramaEnabled` 功能门禁 |
| `web/src/layouts/drama-layout.tsx` 与标题 helper | 模块标题写入现有标题 store，刷新及路由切换一致 |

## UI 来源与适配

| 供体路径（均位于 `apps/web`） | 宿主采用方式 |
|---|---|
| `components/post-shell.tsx` | 保留 PostRail / PostShellFrame 的 JSX 结构、导航选择与 dialog 行为；改为宿主 Link、路径和 store，账户仅显示当前用户与入口，不迁供体账号服务 |
| `components/post-tokens.css` | 完整保留原 token 值，将 html 选择器限定为 Drama 根容器 |
| `components/post-workspace.css`、`post-studio.css`、`post-refinement.css` | 按原加载顺序提取外壳与页面容器所需规则，保留来源注释；不导入影视制作业务的全部样式 |
| `public/brand/platform-foundation-1.1.0/platform-v1/logo/oceanway-ai-symbol-current.svg` | 原文件进入 `web/public/brand/drama/` |
| 同一 foundation 的 `fonts/inter-latin-wght-normal.woff2` 与 `LICENSE.txt` | 原字体和 OFL 声明保留；中文使用原系统字体栈 |

宿主适配集中在 `host.css`：根容器独立滚动、长导航可滚动、手机菜单尺寸和焦点、顶部账户截断、固定字号与零字距。原设备换肤选择器未迁入，使用原默认 Sony 石墨面板和 OceanWay 蓝选中角色。

2026-12-04 用户进一步明确原首页是展示中心，`/drama` 已改为 `pages/drama/discovery-home.tsx`。沿原 DiscoveryHome 提供五轮播、四创作入口、五发现栏目、二十项展示作品、分类搜索和作品预览。原始素材在 `web/public/brand/drama/discovery/`；运行清单在 `discovery-content.json`。按用户追加要求，界面来源、品牌文案与外站跳转均移除，五张带第三方品牌的活动图改用既有本地图片及站内入口。工程来源只在验收记录中追踪。

`discovery-home.css` 保留原首页相关样式的顺序并限定到 Drama；`discovery-host.css` 负责宿主适配。此首页没有旧业务 Provider，未发 showcase 或广场业务请求，未开放的四栏目保留状态。后续真实运营数据接入后替换清单与内容容器，禁止用预览展示记录当作用户项目或已发行作品。

## 接续约定

影视会话维护 `/projects`、作品内剧本、资产、分集、生成与成片。外围框架只通过已存在的路由入口进入影视工作台。独立剧本库后续使用 `/drama/scripts`，其业务对象和选定版本送拍接口在正式功能批次定义。

当前剧本、转绘、空间和团队页面显示筹备状态。资产和账户是现有页面的导航入口，数据能力由各自原服务管理。顶部用户名称读取当前 Platform 会话，点击进入账户框架。产品域名、宿主凭据和业务 API 由独立接入批次验收。

前端门禁沿用已存在的 `shortDramaEnabled`。新增框架页面只读模块清单和路由状态，所有业务编辑、生成、迁移和采用在后续各模块实现。新增业务接入时优先扩展实际模块容器，统一外壳保留为轻量导航层。

## 核验入口

`web/` 执行 `bun test test/drama-product-framework.test.tsx test/studio-release-surface.test.ts test/workspace-route-loading.test.ts test/drama-workspace-route.test.ts`。检查深链、尾斜杠、未知模块、导航归属及门禁。类型与改动文件格式使用仓库现有命令。

浏览器核验使用实际应用 `/drama` 路由及本机只读账号夹具。外壳首次结果保留于 `docs/verification/drama-outer-framework-20261204/`；现行首页与品牌清理结果在 `docs/verification/drama-discovery-home-20261204/`，覆盖五屏宽、轮播、搜索分类、预览、键盘及七模块刷新。这些结果不证明真实 Platform、影视生产或跨域部署。

## 本机查看

在两个终端的 `web/` 目录执行以下命令。预览使用合成账号和只读数据，端口仅监听本机，写操作返回明确的预览提示。

```sh
node tools/drama-framework-preview/api.mjs
```

```sh
VITE_API_PROXY_TARGET=http://127.0.0.1:18844 bunx vite --host 127.0.0.1 --port 18843 --strictPort
```

访问 `http://127.0.0.1:18843/drama`。原生 `/projects`、`/assets` 与 `/settings` 的目标入口保留，框架预览的真实验证重点为 `/drama` 下七个模块和公共外壳。
