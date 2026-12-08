# 原生短剧工作台 UI 对照验收

> 2026-12-08：PR #44 的业务源码按用户要求撤回；以下为原固定提交的历史视觉验收，不代表当前 main。见 [回退记录](docs/verification/revert-pr44-20261208/README.md)。

2026-12-01 · Product Design · FS-STUDIO-002 v1.4 / WP-STUDIO-021 v1.4

final result: passed

## 当前 v1.4：补齐原版交互与整套 UI

用户指出分集卡片悬停展开、资产分类展示、生成工具条遗漏，确认“能做到和原来一样的尽量一样，canvas原生功能的就可以用类似ui做好”。旧通过结论重新打开，本节是补齐后的当前结论，后文只作历史。范围为真实 React 页面与隔离 HTTP 夹具的视觉和已执行交互，不含真实模型/后端/生产验收。

来源视觉：Drama `73f7d7ecaf770a9680e874d6e997943bc139e8c9`，本机 `/creative/drama/video?projectId=film-fixture&episodeId=ep-1`、`/creative/drama/steps/3?projectId=film-fixture`、`/creative/drama/home-b`。目标：Canvas 固定源码提交 `727fdf878b5572091c3fdccd1479ef0bdbc7d101`，`/projects`、`/projects/new`、`/projects/drama-preview`、`/projects/drama-preview/e/ep-1`。不重置用户state.json。

全部证据位于 `docs/verification/drama-ui-20261130/screenshots/`。工作台来源 `source-console-current.jpg`、实现 `all-target-console-final.jpg` 均为1098×955、深色、第一集第一片段、资产展开、播放器暂停。分集来源 `hover-source.jpg`、实现 `all-target-hover-final.jpg` 均为932×955、第一集悬停展开；首页来源 `all-source-home.jpg`、实现 `all-target-home-final.jpg` 为932px宽，组合统一裁取首屏955px。CSS与截图像素1:1，无缩放、补绘或重置示例内容。来源媒体是占位图、目标是既有真实视频帧，资产/镜头/文字数量不同；来源有独立壳导航和示例账号，目标保留Canvas壳边界。

全图 `all-compare-console.jpg`、`all-compare-hover.jpg`、`all-compare-home.jpg`；局部 `all-focus-assets.jpg`、`all-focus-toolbar.jpg`、`all-focus-preview.jpg`、`all-focus-timeline.jpg`。均将两边放在同一张图内打开审查。悬停面板初次比较发现932px仍为半宽，修单列断点及表面色后重拍重拼；首页比较发现导入结构仍偏离，补原版导入标题行、图标/文案、白色上传按钮并重新比较。

| 级别与位置 | 已修正差异 | 复验依据 |
| --- | --- | --- |
| P1 分集卡 | 漏掉双箭头hover展开、当集剧本/资产、大图预览；补标题铅笔与成片直达 | `all-compare-hover.jpg`；hover进入/离开、第二集资产范围、Esc还焦、改名Esc取消实测 |
| P1 资产栏 | 原简化列表丢失分类/缩略图/控件；还原分类标题与计数、紫色细边、搜索/范围/列表网格、分类折叠和hover编辑/移除 | `all-focus-assets.jpg`；筛选/空态/清空、详情及图片预览实测 |
| P1 提示词及生成 | 工具条、编辑圆角、放大、复制与AI按钮不同；调整20px编辑面、参数胶囊、渐变AI和白色生成按钮 | `all-focus-toolbar.jpg`；放大/Esc保留草稿与@，复制取当前草稿+原生引用说明 |
| P2 剧本/历史 | 模态抽屉挡底层；改可拖动、resize、折叠的剧本参考浮窗；历史保留原TakeList补空态 | 浮窗中可点击下一片段；移动/恢复/关闭、版本历史空态已验 |
| P2 播放与分栏 | 原生浏览器控制条与固定布局；复刻独立播放控制、连续播放、可拖动三栏及时间线 | `all-focus-preview.jpg`、`all-focus-timeline.jpg`；实际播放/暂停/进度/静音/全屏回退/连续切段及鼠标键盘调尺寸 |
| P2 原生页/弹层 | 造型音色横排挤压，成片横版宽度误用竖版，分镜卡密度高，弹层旧蓝灰底 | `all-target-look-form-after.jpg`、`all-target-final-empty.jpg`、`all-target-storyboards.jpg`、`all-target-asset-picker-after.jpg`、`all-target-model-picker.jpg` |
| P1 创建响应布局 | 932px章节仍占列导致设置串列，页脚覆盖内容；390px风格grid溢出 | `all-target-create-desktop.jpg`、`all-target-create-mobile.jpg`、`all-target-create-mobile-actions.jpg`；真实DOM宽度和滚动可达已验 |
| P2 首页 | 外层旧底色、导入结构不同、重复上传入口 | `all-compare-home.jpg`，保留原生上传/粘贴；手机版页面宽390px |

五项保真表面：

| 表面 | 当前结论 |
| --- | --- |
| 字体 | 两边中文系统字体回退；资产标题/操作12–14px、提示词14px保持可读。修手机片段标题两行，字段说明不挤碎。Canvas模型和数据文案长度不同，不作逐像素文本等同比较。 |
| 间距与布局 | 按原版三栏、轻标题、悬停面板和底部片段条组织。资产栏230/300px、预览240/277px可调整；片段缩略图160×90，提示词20px圆角。Canvas独有分镜/成片入口保留单顶栏，不叠加rail。 |
| 颜色与token | 中性深灰底、深灰面板，hover预览#24282e，引用#ae57f2，AI为来源紫橙渐变、主要视频命令白色。颜色作用域仅drama，模型弹层恢复可读文字；浅色沿语义token。 |
| 图片 | 全部沿原生资源URL、poster和既有媒体；按比例contain或真实缩略图显示，未替换成仿图。原版fixture占位图不作为应复制的资产。首页使用项目已有图标库，无自绘插图。 |
| 文案 | 保留创作操作，原生模型、画幅、时长、状态来自原数据。无暂停墙/阶段锁/内部实施横幅；参考设置按需展开，真实错误不伪装成功。 |

TC-DU-15 v1.0覆盖悬停与键盘、资产筛选/折叠/网格、添加弹层、剧本非模态浮窗、提示词放大、播放器、连续播放、分栏和时间线调尺寸、设置/创建/分镜/成片。复制当前草稿及切集重置连续播放为源码核对；新建与导出没有提交，造型/音色表单只打开检查。实际资源视频14.608696秒，浏览器不支持原生全屏时页面全屏可用并已退出。1098深浅、932常规、390×844移动检查通过；手机工作台生成/播放、新建提交区域滚动可达。最后正常视口恢复为932px，warn/error读取为空，见 `logs/browser-console-interactions.json`。

可接受差异：来源的导演级/专业级再次生成、多轨编辑、费用估算、作品广场和账户壳不移入；Canvas模型兼容/视频段时长沿原生规则，匹配素材使用显式命令而非假开关；原生创建/设置/分镜/成片采用相同视觉系统。其真实后端行为没有在夹具上冒充通过。

当前没有待处理的P0/P1/P2视觉或已执行交互问题；完整屏幕阅读器、真实任务历史/生成/上传、PG/Redis及生产集成未覆盖。最终工程检查由本批次交付记录单独报告，不与设计QA混为全业务通过。

- [x] 修改原生页面，生成与资产数据协议保持。
- [x] 全图及局部组合对照并修正发现项。
- [x] 桌面/手机、深浅色与新增交互有真实浏览器证据。
- [x] 保留用户本机编辑，交付正常视口与可打开预览。

## 历史 v1.3 结论

本轮根据用户标出的顶部导航、整个视频工作台及“按原参考、不要自己加太多层级”重新审查。旧通过结论已重新打开。重新捕获并并排比较四页，修正下列问题后复查通过。用户随后回复“可以了，你给我上传到 GitHub 吧”，确认本轮 UI 并授权上传功能分支。

本结论限于本机真实 React 页面、示例数据的视觉适配与已执行交互。真实身份、后端任务及模型生成未联验，正式 short-drama 门禁保持关闭。用户 UI 确认与实际服务启用分别记录。

## 历史 v1.3 比较与修复

来源仍是用户指定的 Drama 本地真实页面，源码 HEAD `73f7d7ecaf770a9680e874d6e997943bc139e8c9`。实现是 Canvas 原生 React 页面与隔离 HTTP 夹具。此次未更改原生后端、应用注册入口、生成协议、数据结构或资产匹配算法。

来源截图为 `audit-01-source-script.jpg`、`audit-02-source-assets.jpg`、`audit-03-source-overview.jpg`、`audit-04-source-console.jpg`；修复后实现对应 `audit-01-script-after.jpg`、`audit-02-assets-after.jpg`、`audit-03-overview-after.jpg`、`audit-04-console-after.jpg`。全部位于 `docs/verification/drama-ui-20261130/screenshots/`，每张 1098 × 955 像素、CSS 1098 × 955、密度 1。为取得完整渲染区使用 fullPage 截图，没有拉伸或补绘。临时 `audit-04-console-revision1.jpg` 是 932 × 955，不作为同尺寸对比基线。

状态为深色、剧本第 1 集且原文/参数收起；资产角色分类且详情关闭；总览两集；视频第 1 段且资产展开。来源 fixture 的资产为占位媒体、剧本多一条缺少 outline-refresh 接口的错误；实现使用来源既有 MP4 的真实帧，原生字段、资产数量、提示词、状态和时长与来源不完全相同。只比较布局、呈现和操作组织，不复制来源错误、占位图和二次分镜生成流程。

| 发现 | 修改 | 后验依据 |
| --- | --- | --- |
| P1：顶部导航继承旧外框、背景、padding 与拉伸高度 | 显式重置容器，单条选中下划线，计数去胶囊 | 四页 `audit-compare-*.jpg` 与 `audit-focus-navigation.jpg` |
| P1：视频工作台重复两条顶栏，剧本另套四个视图标签 | 单集视频合并顶栏；剧本只保留进入视频工作台按钮 | `audit-compare-console.jpg`、`audit-compare-script.jpg`；旧状态为 `audit-04-console-before.jpg` |
| P2：提示词重复标题/状态、镜头区套在编辑区下方 | 单一编辑底面、52 px 引用缩略图条，镜头脚本和生成详情按需打开 | `audit-focus-prompt.jpg`，实际打开镜头并进入编辑、详情关闭后不再闪换标题 |
| P2：资产栏层层卡片、重复已选用状态 | 轻缩略图列表，选中说明隐藏，排序/音色/上传仍在更多参考设置 | `audit-focus-assets.jpg`，展开/收起已验 |
| P2：横版视频被 flex 拉成大黑框 | 独立居中舞台，内部保留实际 aspect-ratio | `audit-focus-preview.jpg`，16:9 图像未拉伸 |
| P2：资产默认打开第一项详情、剧本文字偏密 | 默认网格，按需开关详情；正文扩大，220 px rail，默认收起原文和参数 | `audit-compare-assets.jpg`、`audit-asset-details.jpg`、`audit-compare-script.jpg` |
| P2：总览搜索独占一行、顶部统计重复 | 搜索移标题行，保留原著入口，摘要单行，封面84×150 | `audit-compare-overview.jpg`、`audit-focus-episode-card.jpg` |

以上全图与五张局部对照均把来源和实现放在同一张图内打开审查，未以单独看截图替代比较。第二轮组合图发现剧本仍有重复标签，去除后重新捕获并更新 `audit-compare-script.jpg` 与导航局部；当前没有剩余可执行的 P0/P1/P2 视觉问题。

| 必查表面 | 当前结果 |
| --- | --- |
| 字体 | 沿用现有中文系统字体；标题和正文层次接近来源。剧本正文15–16px、行高2，编辑正文保持原始内容；无裁切或异常字重。 |
| 间距与层级 | 单顶栏和三栏工作区，面板8px圆角；去二重导航、面板内套框和默认详情。原生剧本按镜头显示，与来源整段文章有内容组织差异。 |
| 颜色 | 统一为中性深灰底、面板与输入三个层次，清除蓝灰资产卡壳；主操作蓝、选中细线、警告和成功保持原语义。浅色仍沿原生 token。 |
| 图片 | 采用既有真实资源，资产缩略图保持比例裁切；视频按16:9显示。来源占位媒体不是目标资产；未绘制仿图或伪造媒体。 |
| 文案 | 去重复状态和内部实现说明；仅保留操作、保存状态和实际生成状态。模型/生成/引用仍来自原组件。 |

允许的适配差异：原生总览含提示词状态、镜头/片段数、摘要，卡片比来源略高；视频采用浏览器原生播放控件；片段条显示标题/状态而非来源的多轨剪辑操作。原生分镜与成片能力保留为单顶栏入口，不增加额外工作流。P3仅剩用户偏好的密度/颜色微调，未自行扩展风格。

TC-DU-14 v1.0 实际交互：资产详情开关、搜索空态与清除、角色/场景切换；分集搜索和进入创作；上一/下一片段；镜头脚本抽屉进入编辑并关闭；生成详情；更多参考设置开关；匹配资产弹窗；剧本原文对照、剧情参数开关。未重复执行生成、删除或修改用户文本。已有14项算法专项沿原范围保留，本轮布局调整未改算法。

响应证据：`audit-console-wide-dark.jpg`、`audit-console-wide-light.jpg` 为1440×1000；`audit-console-mobile.jpg`、`audit-console-mobile-preview.jpg`、`audit-script-mobile.jpg` 为390×844 CSS，页面宽390；`audit-script-tablet.jpg` 为820×900，页面宽820，正文宽820。窄屏可滚动到预览和版本记录，移动顶栏标签可在自身容器内横滑。恢复默认932×955后全部顶栏和生成操作可见，截图 `audit-console-delivery.jpg`；临时视口设置已清除。

工程验证：最终 `bun run build` 包含TypeScript通过，Vite14.44秒；`bun run lint`通过；刷新后浏览器warn/error读取为空（`logs/browser-console-audit.json`）。保留原有构建大包及动态导入提醒。未测真实后端与生成，不把这些检查称为全业务验收。

## 历史 v1.2 比较基线

- 视觉来源：用户指定的 `Oceanway-AI/oceanway-drama` 工作台，HEAD `73f7d7ecaf770a9680e874d6e997943bc139e8c9`。
- 来源路由：`http://127.0.0.1:18801/creative/drama/steps/3?projectId=film-fixture` 和 `/creative/drama/video?projectId=film-fixture&episodeId=ep-1`。来源截图是该项目本机 camera fixture，不能视为线上账号/服务验证。
- 实现路由：`http://127.0.0.1:18802/projects/drama-preview` 和 `/projects/drama-preview/e/ep-1?segment=0`。
- 视觉事实目录：`docs/verification/drama-ui-20261130/screenshots/`。来源 `source-overview.jpg`、`source-console.jpg`；实现 `implementation-overview-final.jpg`、`implementation-console-final.jpg`。
- 来源和实现均为 1440 × 1000 CSS px，截图 1440 × 1000 像素，等效密度 1:1；未缩放源图。全页组合图 2880 × 1032，额外 32 px 仅用于标签。
- 状态：深色、2 集总览；单集工作台第 1 片段、资产栏展开、视频停在开头。已按用户追加要求移除全局暂停、审阅和等待放行提示；视频过期仍以可操作状态呈现，参考说明保留，缺少生成条件在点击时说明。两边示例文字、资产数量、时长和状态不完全相同，不据此作逐像素相等判断。
- 场景资产使用来源项目已有银龙 MP4 的真实帧；来源 camera fixture 的占位预览不当作应复制的最终图片。

## 历史 v1.2 比较证据

已把来源与实现拼在同一图中打开审查，未以单独看图替代比较。

| 比较 | 证据 | 范围 |
| --- | --- | --- |
| 分集全图 | [compare-overview-final.jpg](docs/verification/drama-ui-20261130/screenshots/compare-overview-final.jpg) | 双列卡片、顶部导航、状态与留白 |
| 工作台全图 | [compare-console-final.jpg](docs/verification/drama-ui-20261130/screenshots/compare-console-final.jpg) | 资产 / 编辑 / 预览三栏及片段条 |
| 分集卡片 | [focus-episode-card.jpg](docs/verification/drama-ui-20261130/screenshots/focus-episode-card.jpg) | 同比例裁切，标题、摘要、进度、封面和入口 |
| 提示词与操作 | [focus-prompt-toolbar.jpg](docs/verification/drama-ui-20261130/screenshots/focus-prompt-toolbar.jpg) | 正文、引用、模型控件和生成按钮 |
| 资产栏 | [focus-assets.jpg](docs/verification/drama-ui-20261130/screenshots/focus-assets.jpg) | 图片、分类、卡片和高级入口 |
| 片段条 | [focus-timeline.jpg](docs/verification/drama-ui-20261130/screenshots/focus-timeline.jpg) | 缩略图、选中态、时长和生成状态 |

## 五类保真检查

| 表面 | 观察与结论 |
| --- | --- |
| 字体与排版 | 原生系统字体栈含 SF Pro Text、PingFang SC、Microsoft YaHei；中文系统回退与来源视觉相容。标题 16 px / 600、正文与次级信息分层；未使用装饰字体。来源文字较少，原生引用与错误信息更多，保持正常换行。封面编号的样式已限制为非图片容器，避免影响图片。 |
| 间距与布局 | 深色双列分集卡片、三栏工作区、底部片段条沿用来源组织。卡片含原生摘要与状态，较来源高；项目导航和单集视图切换保留，暂停条已移除。主生成工具条独立于正文滚动，桌面可见。 |
| 颜色与 token | 作用域内深色底 `#101014`、面板 `#1b1b20`、输入区 `#242429`、浅蓝进度 `#82bdff`；主按钮沿用原生主题蓝色，警告/成功保留语义色。浅色使用原生 token。圆角按页面 item/panel/card token 管理。 |
| 图片与图标 | 真实视频帧、原生资源图片与视频组件；未生成仿图、CSS 绘图或定制 SVG 替代资产。图标沿用项目现有库。已加载封面与容器同为 106 × 178 px；图片保持比例并裁切，视频保留原始画幅。无成片的第 2 集展示编号与状态，属真实空态。 |
| 文案与内容 | 使用“分集创作 / 本段资产 / 视频提示词 / 本集片段”等创作语言；移除请求、调度、校验口径、原生实现和开发提示横幅。模型只显示易读名称，资产显示“已选用”；没有加入来源的导演级/专业级二次分镜流程。示例数据与真实生成未接通在交接中说明，未连接操作仍明确失败。 |

## 发现、修复与复查历史

| 轮次 | 发现与级别 | 修复 | 复查证据 |
| --- | --- | --- | --- |
| 初轮 | P2：总览头部过高，工作台主要操作低于首屏；资产栏过密，片段缩略图缺失 | 压缩标题区，正文和工具条分开滚动；参考设置折叠；使用原生 MediaThumb | `compare-overview-initial.jpg`、`compare-console-initial.jpg` 与最终全图 |
| 第二轮 | P2：窄屏 root 的 min-content 宽度导致 390 px 视口横溢；标题和警告挤压；窄屏预览不可达 | root 使用 `minmax(0, 1fr)`；标题和 tabs 换行；警告文本换行；工作区纵向滚动 | `console-mobile-final.jpg`，主要区域宽不超过 364 px，卡片 352 px；可滚动到编辑、生成和预览 |
| 第三轮 | P2：视频初始画面空黑、示例姓名和媒体内容不符 | console 启用原生资源 poster；示例资产统一为银龙、风暴云天、雾海、古殿 | `implementation-console-final.jpg`、`source-assets.jpg`；实际视频播放验证 |
| 第四轮 | P3：封面编号的 margin 误作用于图片 shell，顶部多出 12 px；早期截图拍在图片加载前 | CSS 排除 `.cached-resource-image-shell`，等待图片实际加载后重拍 | `focus-episode-card.jpg`；DOM 图片与容器矩形一致 |
| 第五轮 | P1：用户明确不要暂停/审阅墙和阶段锁定；旧流程提示与整页 busy 影响自由操作 | 去掉全局提示、样片确认和草稿强制跳转；后台启停收进更多；生成不锁编辑，新建或显式生成使用原生 auto 审阅模式 | 全图和四类局部对照重拍；TC-DU-12 验证 paused 数据仍可导航与编辑 |
| 最终轮 | P2：用户要求不显示内部话语，原页面仍有请求、调度、校验和开发模型标识 | 清理工作台、参考卡、设置、技能说明和生成记录文案；去掉开发横幅；操作名称改为创作语言 | 最终全图、局部、浅色和窄屏截图；`settings-copy-final.jpg`、`asset-match-copy-final.jpg`；工作台和设置的内部文案查找为空 |

该轮曾记录没有剩余 P0/P1/P2；用户随后指出导航和整体层级问题，不能继续沿用这一笼统结论。当前结论仅以上方 v1.3 新证据为准。

## 已执行交互与其他状态

- 分集搜索空态/恢复、状态筛选、分集进入、片段切换；原生提示词编辑后失焦保存和刷新恢复。
- 全剧资产匹配、部分匹配及重复执行：已保存项不重复写入；参考编号、原生标签、上传参考身份由专项测试覆盖。
- 制作并发设置 4 折叠、保存、刷新保留；资产声音设置保存；粘贴正文后原生章节解析。
- 错误模板变量使高级区域自动展开，用户折叠后摘要仍显示错误；修正后消失。
- 紧凑参考栏展开恢复原上传、音频、排序等设置。
- 视频实际播放到 14.5281 秒，媒体时长 14.608696 秒、960 × 540、readyState 4；这是来源已有视频，非新生成。
- 预览生成操作明确返回 409，界面显示错误；没有真实任务提交。
- 示例生产状态仍为 paused 时，剧本镜头、资产和提示词可编辑；未完成剧集可进入成片视图查看真实空态。显式生成不弹样片确认，旧 sample 设置转换为 auto，mediaMode 保持 manual；预览仍明确返回 409。
- 提示词生成期间不禁用编辑，并保留本地未保存草稿；异步生成回填与同时编辑的竞态仅完成源码检查，本机未模拟真实生成响应。
- 1440 × 1000 深/浅色、1024 × 850、390 × 844 响应检查。窄屏 screenshot 为 390 × 843 像素（截图边界取整），未作比例拉伸；最终停留第 1 集第 1 片段且滚动至预览，用于可达性验证，不与桌面顶部作像素比较。
- 最终刷新后筛选 2026-11-30T14:46:29.668Z 后 warn/error 返回空数组，见 `logs/browser-console-final.json`。多文件编辑中的 HMR 瞬时错误属于早期记录，最终构建和刷新通过；不能把历史整段 console 称为始终无误。
- TC-DU-13：浏览器复查工作台、资产匹配弹窗、更多菜单、制作设置、模型名称及深浅/窄屏状态；内部提示词查找为空，390 px 页面宽 390 px，预览宽 364 px。任务详情的内部参数隐藏为源码检查，本机夹具没有真实任务记录可逐项展开。
- 未执行屏幕阅读器完整审计、真实后端上传/生成/重试/发布、PostgreSQL/Redis 集成。

## 历史 v1.2 交接检查

- [x] 修改真实页面与复用原生组件；生产路由、门禁和后端没有差异。
- [x] 最终构建含 TypeScript 通过；lint 通过；14 项专项测试通过。
- [x] 打开同视口全图及四类局部对照，检查五类保真表面。
- [x] 记录示例数据、真实生成未接通及 Docs 检查失败的边界。
- [x] 本机服务保留；交接时恢复正常浏览器视口。
