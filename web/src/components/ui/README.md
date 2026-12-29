# Celadon UI 组件层

本目录维护 Canvas 组件的实现约定。原始组件分层和无障碍方案见[上游 ADR-0008](https://github.com/ddcat-ai/open-ai-canvas/blob/b05d71d23f4cc81d0df2b6872124593215c6e2e7/docs/adr/0008-ui-component-layer-antd-replacement.md)。

## 分层

| 层         | 目录             | 内容                                                                                   |
| ---------- | ---------------- | -------------------------------------------------------------------------------------- |
| base       | `ui/base/`       | 原语 + 基础件：`buttons/`、`badges/`、`kbd/`、`segmented-control/` 等                  |
| product    | `ui/product/`    | 跨页面模式件：`empty-state/`、`callout/`、`app-modal/`、`app-drawer/`、`settings-row/` |
| aceternity | `ui/aceternity/` | 既有视觉效果组件                                                                       |

## 目录与导出

- 每"族"一目录（`base/badges/`），族内按文件拆变体；族级 `index.ts` 汇总导出（组件 + `XxxVariants` 类型）；**无全局 barrel**。
- 导入一律深路径 `@/components/ui/<layer>/<family>`；组件 `PascalCase`、文件 `kebab-case.tsx`、目录 `kebab-case/`。
- 变体用 cva（`class-variance-authority`）定义并从 `index.ts` 导出类型；`className` 经 `cn` 合并；ref 转发；根元素 `data-slot`。

## 硬性纪律

1. 样式只消费三层 token（`var(--*)` 或经 `@theme` 映射的工具类，如 `bg-surface`、`text-caption`、`text-status-success`）；**禁止裸 `text-[Npx]`/`rounded-[Npx]`/十六进制色值**。字号/行高用注册排版工具类或 token 引用。
2. 明暗自适应由 CSS 变量完成，不读皮肤 ID；持久切换 `aria-pressed` + `data-active`，保留 `:focus-visible`，尊重 `prefers-reduced-motion`。
3. 图标以 lucide 组件引用传入（`icon={Move}`），尺寸/颜色由宿主组件决定，禁止调用方传 icon className 改尺寸。
4. 组件头注释注明：用途、消费 token 组、对标/接管对象（AntD 组件或参考系统组件）、明暗差异要点。

## 进库门槛

新组件必须满足其一：① ≥2 处真实重复（PR 附 grep 证据）；② 隔离明确协议/交互契约。纯透传壳不进库。

## 当前族目录

- `base/kbd/` — Kbd（快捷键提示键帽）
- `base/badges/` — StatusBadge（状态点徽章）
- `base/buttons/` — IconButton / ToolButton（IconButton 含 ghost/default/outline/solid/danger 变体）
- `base/segmented-control/` — SegmentedControl（分段单选，thumb 滑动，泛型 + block/size）
- `base/checkbox/` — Checkbox + CheckboxGroup（原生 input + 自绘 glyph，checked/indeterminate/bare）
- `base/select/` — Select（RAC 单选壳，value/options/allowClear）
- `base/tooltip/` — Tooltip（RAC 浮层，AntD 8 向 placement 映射，title 空不渲染）
- `base/switch/` — Switch（button role=switch + data-state，checkedChildren 文本轨、loading、Form.Item 注入）
- `product/empty-state/` — EmptyState（空态占位）
- `product/callout/` — Callout
- `product/app-modal/` — AppModal（产品弹窗壳，`flush` 去掉 AntD 默认内边距）
- `product/app-drawer/` — AppDrawer（产品侧栏壳）
