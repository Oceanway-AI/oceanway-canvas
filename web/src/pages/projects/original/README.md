# 原 Drama 制作界面

来源：`Oceanway-AI/oceanway-drama`，固定提交 `4bb164504bdd7e0870814852b5ad34fb148ecc4a`，`apps/web/components/`。用户于 2026-12-08 要求直接迁移原 UI。

| 原组件 | 当前使用位置 | 接入差异 |
| --- | --- | --- |
| `post-workflow.tsx`、`project-workflow-v3.tsx` | `production-workspace.tsx`、`../detail.tsx` | 保留分步页头和全屏工作区；路由与编辑离开守卫由现有宿主持有，新增的 OAC 工具收在制作工具菜单 |
| `episode-overview.tsx` | `episode-overview.tsx`、`../project-overview.tsx` | 迁移列表工具栏、卡片、封面和操作结构；使用 `DramaSummary`、Resource ID、真实资产就绪状态与原报价动作 |
| `post-outline.tsx` | `../studio/project-script.tsx` | 恢复原目录、文档、工具栏和页脚结构；保留按 ID 读取原文/分镜及保存守卫 |
| `assets-view.tsx` | `../studio/asset-workspace.tsx`、`episode-asset-preparation.tsx` | 原资产卡片和工具栏同时承载全剧资产及本集缺失资产；已有资产详情、造型编辑和采用动作保持 |
| `video-console-layout.tsx`、`video-console.tsx` | `video-console-layout.tsx`、`../studio/segment-dialog.tsx`、`episode-assets.tsx`、`segment-filmstrip.tsx` | 直接迁移拖动分栏组件及素材/提示词/监视器/片段序列结构；传入原 OAC 编辑器、版本和生成预览，不恢复旧 API |

同名 CSS 从固定原仓直接复制，仅把顶层 HTML 产品作用域换为 `.drama-original-workspace` 并格式化。`migration.css` 只负责嵌入当前 React Router、Ant Design 控件及既有 Resource 组件的布局接线；首页和制作区以外页面不受这些样式影响。

没有引入旧 Drama 的身份、业务库、任务、结算或媒体供应商代码。正式资产就绪门禁、`media.release` 按集/全剧范围、报价、预算和显式执行继续使用当前实现；打开页面和预览不会生成媒体。

2026-12-09设置反馈修订：完整设置回归OAC工作区页面，制作/画布使用同项目双视图控件，工具菜单使用图标列表。选择性复用 `ddcat-ai/open-ai-canvas` 的 `e60a4ebc` 媒体重试（`drama_media_retry.go`）的次数、退避、原作业和revision保护，接入当前Platform原预算/回执；不迁入整套批产弹窗、免确认开关、并发分池或保真导入。初始化配置改动通过 `settings-impact.ts` 说明相应重做范围，保存不触发生成。
