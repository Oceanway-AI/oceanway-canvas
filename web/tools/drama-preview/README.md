# 原生短剧 UI 本机预览

此开发入口直接导入 `src/pages/projects` 的真实 React 页面，使用隔离 HTTP 示例数据，独立于正式应用、鉴权和发布入口。

## 启动

准备 `Oceanway-AI/oceanway-drama` 源码。视觉验收使用的来源提交为 `73f7d7ecaf770a9680e874d6e997943bc139e8c9`。默认目录结构为同级的 `oceanway-canvas/` 和 `oceanway-drama/`；来源仓库在其他位置时，显式设置 `DRAMA_DONOR_ROOT`。

在 Canvas 的 `web/` 执行：

```powershell
bun install --frozen-lockfile
# 同级目录可省略这一行；否则替换成实际的来源仓库绝对路径。
$env:DRAMA_DONOR_ROOT = (Resolve-Path '../../oceanway-drama').Path
bun run vite --config tools/drama-preview/vite.config.ts
```

macOS / Linux 的环境变量写法：

```sh
DRAMA_DONOR_ROOT=/absolute/path/to/oceanway-drama bun run vite --config tools/drama-preview/vite.config.ts
```

打开 <http://127.0.0.1:18802/projects/drama-preview>；单集工作台为 <http://127.0.0.1:18802/projects/drama-preview/e/ep-1?segment=0>。服务仅监听 loopback，18802 被占用时明确报错，不自动换端口。

## 示例媒体与数据

来源仓库需包含以下已跟踪文件：

- `apps/web/public/source/creation/home-b-drama-ep-dseRk7I5.mp4`
- `tools/drama-camera/post-assets/frame-1.jpg` 至 `frame-4.jpg`

这些素材是既有银龙视频及真实帧，用于 UI 展示，不是本轮新生成结果。示例包含两集，每集三个视频片段，每片段两个镜头。

支持的提示词、资产匹配、设置、角色和镜头编辑保存在 Canvas 根目录的 `.local/drama-preview/state.json`。该文件不进入 Git。需要重置自己的一次性示例时，先停服务并将此文件改名备份，再重启；共享预览中保留用户已有编辑。

模型生成、任务放行、付费调用、上传、新建项目和未支持操作均返回明确的 409 预览错误。此入口不代理真实后端，也不建立真实用户会话。

## 接手边界

正式 Studio 的 short-drama gate 仍关闭。启用实际模块需要接续原生 API 注册及真实身份、任务和素材联验；预览成功不代表 PostgreSQL、Redis、Platform 或原生 worker 已验证。

本轮改动与验收见 [交付记录](../../../docs/verification/drama-ui-20261130/README.md) 和 [视觉对照](../../../design-qa.md)。
