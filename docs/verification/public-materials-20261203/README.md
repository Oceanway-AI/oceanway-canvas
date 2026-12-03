# 公开素材接线候选

## 测试运行版分支

本页所在分支为 `codex/public-materials-studio-test-20261203`，
从 ow-test 实际运行 `96d83a6b05843478168b6d156fdfe9eb4f468148`
接入本轮素材代码和正式 rc.12。下方 `33db2f09` 和候选结果属于
主线 PR 分支的历史批次；本测试运行版不包含 PR44/45 的新工作台。
Pi runtime、数据库结构和 schema102 保持运行基线。
`deploy/public-materials-native.Dockerfile` 仅用于 ow-build 纯打包，
先 `web-release`，清场后再 `binary-release`，两次独立租约
避免 Go 与 Web 依赖同时占用缓存。本机专项和实际结果单独接续。

本运行基线本机复验：5 文件 24 个前端素材测试、类型检查、
app/handler 素材专项 PG16 race（5.279s、9.619s）和三个
受影响 Go 包 vet 通过。专项含 `AccountLibraryBrowseAndEdit`
旧票回归：库文件重定向保持只要求有效 expiry，批量访问仍要求
原 refresh 字段。未改旧断言或业务权限。构建结果另见接收回执。

采用 Docs `2d8520dffc9724547ff43d0f422e2e6910af8d98`、
PLAT-04-015 v0.32、PLAT-02-065 v1.26、REV-MEDIA-009，
接续 WP-MEDIA-CAP-001 MATERIAL-CONSUMERS-01。
源码基线为 `33db2f09ad529e2ad0f092b335896dc5ee2f1952`，
保留已合入的漫剧工作台和目录功能。主目录的未提交工作未移动。

本次读取开发、测试及跨项目规则。worktree 的 AGENTS 相对 Docs
链接不可达，doctor 如实报告；改用固定 Docs 绝对路径读取共享技能
2.4.7 和项目入口，未修改主目录 AGENTS 或已安装技能。

## 实现

- 素材列表透传 SDK `public_url`、`public_urls` 和 `delivery_state`。
  素材库预览使用精确派生，下载优先专用 attachment 地址。
- 已采用 Platform Resource 保留其已验证公开原件地址；列表不再
  无条件清空。资源管理、采用和任务读取权限继续由原宿主检查。
- Access 的公开地址独立于旧票的到期和刷新时间。资源访问向
  前端提供 `publicUrl`，缓存可使用同一版本，账号切换仍清理
  业务作用域缓存。旧票保持原到期检查。
- 复制请求使用原件读取用途，下载使用下载用途。分发 pending 的
  素材在选择和服务端新采用时拒绝，不把大原件当缺失缩略图。

## 验证

首次 3 个前端用例为 RED：稳定变体丢失、仍请求旧票、pending
可进入采用。Go 新 helper 用例在实现前编译失败。完成后的范围：

- 5 个前端文件 24 tests 通过，含稳定地址、16 分钟缓存复用、
  pending、原上传恢复、旧素材插入和已有业务采用。
- `bun run typecheck`、所改文件 ESLint、应用生产构建通过。
  构建已有动态/静态重复导入和大 chunk 提示，本轮未扩改。
- Go 新公开地址 helper 的 race 测试通过。
- Unix socket 专属 PostgreSQL 16 临时 cluster 和隔离 Redis，
  `TestStudio(PublicMaterial|Material|Materials|OriginalFile|Readopts|PlaybackAccess)`
  handler 路由专项 race 通过。覆盖公开字段保留、未登录拒绝、
  pending 采用拒绝、原版本绑定、上传丢回执恢复及旧票读取。
  临时 PG 已停止，测试 schema 由 testdb 清理；未连接共享数据库。
- app/handler/assets 的 Go vet 通过。

上述候选阶段 Go 验证使用 Git 忽略的 `.local/public-materials/candidate.mod`，
仅该文件 replace 到 Platform 候选 SDK（公开字段 `25be7938`，
已发行 rc.11 能力保留 `6a0443eb`）。该阶段正式 go.mod/sum 未改变。

## 正式 SDK 固定

正式 `platformclient/v1.0.0-rc.12` 已下载并固定到 `backend/go.mod`
和 `go.sum`，后续验证直接使用这两个文件，不使用临时 modfile。
来源清单为 `contracts/platformclient-source.json`：

- tag 源码：`c6729e209c3699bb42318f7fed4e9c94a62a5da1`。
- 模块校验和：`h1:pwt7dfaeoiH9DIvEmZWP46xjVlNzSXNS4d4N8+cNAMI=`。
- GoMod 校验和：`h1:bNGb+1LnSL/X/hNdSFqXzKE5olaJAhYrJxsEwBSXZZQ=`。
- 合同 manifest SHA-256：
  `c4678b3b08705c5f12af2893f7cca22049f8efcee30ed5701adeae0621cfb875`。
- manifest 提供方：`260290eaeeae9ad6ee8aaf40d934711d810cbb53`。

本仓不使用 vendor，独立构建需要读取正式私有 Go 模块。
正式版本复验与推送前检查结果接续记录，不将候选结果改写为正式验证。

## 运行基线与剩余项

2026-12-03 只读健康核对，ow-test Studio 实际后端为
`96d83a6b05843478168b6d156fdfe9eb4f468148`、schema 102。
后端镜像标签仍为旧版本，实际程序来自该版本只读挂载。
本批未部署、未改云配置、未调用真实生成、未重试旧任务。
真实匿名 CDN、跨日、浏览器全交互及正式 SDK 采用由联合批次完成。
