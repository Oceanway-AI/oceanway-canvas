# Canvas 工程文档

产品范围、跨站规则及交付进度见 [OceanWay Docs 的 Studio 入口](https://github.com/Oceanway-AI/oceanway-docs/tree/main/content/docs/03_项目/oceanway-canvas)。从[系统地图](https://github.com/Oceanway-AI/oceanway-docs/blob/main/architecture/README.md)区分三站同核与独立产品，按 [AGENTS](../AGENTS.md) 查当前条款及实际接线。

## 开发与运行

- [本地启动](../README.md) · [并行协作和验证](../CONTRIBUTING.md) · [三站运行](runbooks/three-site-runtime.md) · [交付边界](../.github/CD.md)
- [代码地图](content/docs/backend/code-map.mdx) · [HTTP API](content/docs/backend/http-api.mdx) · [数据库与迁移](content/docs/backend/backend-database.mdx) · [画布 operations](content/docs/backend/canvas-operations-sync.mdx)
- [任务与运行时](content/docs/backend/task-runtime-stability.mdx) · [Pi 服务](../yingce-agent/README.md) · [提示词维护](../backend/internal/prompts/AGENTS.md) · [电商知识包](content/docs/backend/ecommerce-agent.mdx)
- [姿势资源许可与导入](content/docs/canvas/pose-library.mdx) · [Live2D 许可与文件格式](content/docs/backend/canvas-agent-appearance.mdx) · [组件约定](../web/src/components/ui/README.md)
- [验证证据](verification/) 按原批次及提交复核。历史快照的路径和文件摘要只适用于对应版本，不能据此恢复旧服务或重发任务。

## 短剧外壳定向验证

在 `web/` 按改动选择 `bun test test/drama-product-framework.test.tsx test/studio-release-surface.test.ts test/workspace-route-loading.test.ts test/drama-workspace-route.test.ts`。获准预览后使用[合成账号只读夹具](../web/tools/drama-framework-preview/api.mjs)，仅在本机核对 `/drama` 路由、深链及导航归属。端口和代理见[原预览步骤](https://github.com/Oceanway-AI/oceanway-canvas/blob/2e07f26628dde23cc268f61e1c4dbf28117cf52d/docs/development/drama-product-framework.md#L63)，[首次外壳验收记录](https://github.com/Oceanway-AI/oceanway-docs/blob/main/content/docs/04_跨项目/03_交付/WP-SUITE-001/过程记录/PROC-SUITE-003_Drama原UI外围框架20261204.mdx)对应当时的本地分支。持有该提交时可用 `git show 0cd4bb8634c36215b5b7924317229788d822aede:docs/verification/drama-outer-framework-20261204/README.md` 复查。

## 来源与历史

[Open AI Canvas 导入基线](https://github.com/ddcat-ai/open-ai-canvas/tree/b05d71d23f4cc81d0df2b6872124593215c6e2e7)与本仓共享提交 `b05d71d23f4cc81d0df2b6872124593215c6e2e7`。后续按实际提交核对选取的补丁。保留 [MIT](../LICENSE)、[NOTICE](../NOTICE) 和各组件的独立声明。上游编辑器与组件决定可按源码注释中的 ADR 编号查[固定版本原文](https://github.com/ddcat-ai/open-ai-canvas/tree/b05d71d23f4cc81d0df2b6872124593215c6e2e7/docs/adr)。

[清理前的工程文档](https://github.com/Oceanway-AI/oceanway-canvas/tree/2e07f26628dde23cc268f61e1c4dbf28117cf52d/docs)保留首发改造、阶段计划、旧版接口与验证清单的完整上下文。可在本仓使用 `git show 2e07f26628dde23cc268f61e1c4dbf28117cf52d:<原路径>` 复核。原始说明仅用于溯源，实施与验收使用当前能力条款及实际候选。

- [Studio 首发验证记录](../deploy/studio/README.md)及[原实施计划](https://github.com/Oceanway-AI/oceanway-canvas/tree/2e07f26628dde23cc268f61e1c4dbf28117cf52d/docs/plans)用于追溯早期实现和验收，当前身份及执行规则查 `studio.platform`。
- [Agent 恢复批次清单](verification/agent-recovery-20261117/source-files.json)中的待测清单对应[当时文件](https://github.com/Oceanway-AI/oceanway-canvas/blob/fabc114b63b2d6f944a23fb9ef51af0ad547087b/docs/content/docs/progress/pending-test.mdx)。
- [清理前最后一版待测清单](https://github.com/Oceanway-AI/oceanway-canvas/blob/2e07f26628dde23cc268f61e1c4dbf28117cf52d/docs/content/docs/progress/pending-test.mdx)还含后续视频费用、播放及素材专项。接手先核对条款、代码和原批次证据。未决项不视作通过，旧清单不授予全量 CI 或发布权限。
