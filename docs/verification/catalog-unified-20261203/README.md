# Studio 模型目录统一读取验证

本批基线为主线 `f9cac51bbe50cd75450c758e9824b11cb9177134`，分支 `codex/studio-catalog-unified-20261203`。复用 WP-STUDIO-023、WP-PLAT-018 与 WP-MEDIA-CAP-001，沿 PLAT-02-088 v2.1 的完整目录、默认、新建/恢复和静默交互规则实施。已读工程 AGENTS、oceanway-devops 开发与交付步骤、现行 Docs 及 React 性能技能。

## 本批实现

个人工作区统一启用产品媒体快照。部署前必须完成提供方表单投影和正式产品身份读取验证。文本目录与图片/视频目录独立准备、发布、失败和重试。文本完整摘要携带提供方明确的 `text_capability_complete` 后才可宣布文本就绪，缺少声明时在原错误入口重试。摘要保持原状态，Agent 建轮继续读取并冻结服务端精确详情。

同一域的并发读取合并。热更新保留当前完整表单，候选版本完成后原子应用。当前域临时不可读时保留草稿与编辑控件，隐藏现价并阻止新提交。403 清除失权域，401 清除两域，旧身份和版本的迟到响应无法写回。前台恢复及重新联网先核验身份和工作区，再静默读取。已发媒体命令继续按原 ID 查询，报价等待期间失权也不能发出首次生成 POST。

选择器和创作工具栏正常加载提示不再新增可见文本行。明确错误使用原按钮图标位置提示，打开菜单可查看原因和重试。临时未核验的目录行在原状态位置显示暂不可用。Agent 新对话回到账号默认，原对话保留明确手选，无默认时保持未选。

公共选择器固定 `@oceanway/model-picker` 0.1.7，归档 SHA-256 为 `a712780d49a4e165d234b1e89309256baa7d5bee6b94633a28a1af0866948918`。沿公共 `price-ranges` 读取 `price.display_items`，保留十进制和规格条件；Wan 单价 150、100、120 积分/秒均有回归。公共包保持打开菜单的现有排序，下次打开采用新序。

## 实际验证

| 范围 | 结果 |
| --- | --- |
| Web 全量 | `bun run test` 3296 项通过，0 失败，486 文件，75146 断言。子进程用例不重复累加。 |
| 个人完整目录入口 | 实际 `applyUserSession`、HTTP client、Zustand store、ModelPicker 与 AuthSessionHydrator 的隔离浏览器环境覆盖慢文本末页、媒体故障、全量原子更新、未完整文本声明、失权、跨账号迟到、原媒体命令恢复、报价竞态、文本点击零详情、focus/online 更新。 |
| Agent 面板 | 原真实面板夹具 35 项通过，包含新增对话默认、目录失败阻止新发送并保留草稿。 |
| 后端 HTTP | 独立 PostgreSQL 16 与每测试独立 Redis，`go test -race ./internal/handler -run 'TestStudioWorkspaceEntryResolvesBeforePersonalData\|TestStudioPersonalPickerUsesOnlyAuthenticatedProduct' -count=1 -v`，2 项顶层和 10 项工作区子例通过，0 skip。临时 PG 已停止。 |
| 静态与制品 | 类型检查、ESLint、改动文件 Prettier、`git diff --check` 和生产构建通过。构建保留既有动态/静态导入混用及大 chunk 提示。 |

早期失败包括旧 store 精确结构断言缺新增域字段、DOM 夹具未先进入目标系列、Agent wrapper 写死旧子例数和比较不存在的发送模式。已修正对应断言、交互及类型，原行为预期保持。最终完整 Web 及专项通过。

本批为本地源码与验证。真实双端提供方组合、测试站静态制品、移动端布局及 100 次冷/热 P95 由联合验收登记。现网旧提供方未发文本完整声明时，不能作为新版文本端到端成功证据。未发起收费生成、提交远端、部署或历史失败重试。
