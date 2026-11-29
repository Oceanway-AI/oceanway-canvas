# Agent 模型切换与图片能力诊断

2026-11-29，本地分支 codex/studio-agent-model-feedback-20261129，
基线 Studio main 8369ba1f；按 WP-STUDIO-026 / SF-AGENT-UI-04 缺陷修复接续。
任务为本地修复与免费验证，不修改平台目录配置，不发模型生成请求。

## 根因

1. Agent setModel 原先清空 restoredModel，写入 config.textModel。
   Platform 身份下 useEffectiveConfig 每次用 withAccountModelDefaults 重写
   textModel 为平台默认值，Agent 因此读不到本次手选值。
   不依赖有无图片。此前面板夹具没有打开 platformIdentity，漏掉该路径。
2. 测试站登录态只读目录及详情：gpt-6.2-sol、claude-fable-5、
   gemini-2.5-flash-thinking、gemini-3-flash-preview 的原始 Platform wire
   content 均没有 text_capability，Studio 投影 maxImages/maxImageBytes 为0。
   Gemini 的多模态展示标签仍存在，但不能作为可执行图片输入的授权或数量上限。
   rc.8 Model.TextCapability() 读取 content.text_capability，并非顶层同名字段。
   该字段在透传原始wire中也缺失，当前证据不支持“SDK丢字段”结论。

## 修复

- 手选型号保留为当前对话明确选择，优先于账号默认值；仍写入原会话缓存。
  原默认控件、其他生产模式、未知提交原请求冻结和账号清理不变。
- 目录详情校验期间Logo显示加载指示，失败保留原选择与错误；成功后关闭弹层。
- 切换成功提示准确型号；运行中提示下一轮生效，不重启当前任务。
  同品牌型号可以共用Logo，完整title和成功提示用于确认实际型号。
- 图片能力区分摘要读取中、平台未发布、已声明不支持；
  不再要求Studio用户去旧模型能力设置开启。
  不依据GPT/Gemini名称、标签或本地缺省值扩大图片能力。

## 验证与边界

新增平台身份面板用例先失败：期望chosen-text，实际default-text。
修复后完成/运行中两状态通过，选择值、会话保存和续轮请求型号一致；
运行中原订阅保留，切换本身0提交。完整面板34项通过（214断言）。
选择器新增等待/成功/失败测试，保留目录版本与账号隔离用例。
图片能力新增缺失声明/摘要/支持/明确不支持用例；系列Logo已有映射测试继续通过。
专项4文件15项入口测试（含面板34项及目录子进程）通过，typecheck/lint通过。

真实Chrome、本地实际 /studio/create 路由，合成Platform身份、默认GPT和两项候选；
仅页面HTTP adapter提供免费夹具并拒绝生成写入。原生点击GPT→Claude→Gemini：
title从GPT fixture依次变为Claude fixture、Gemini fixture，
data-model-logo从OpenAI变为Claude.Color、Gemini.Color，
成功提示同步、弹层收起，没有回到默认。业务写请求0。
浏览器Role选择器查Gemini组未匹配，沿最新AX元素点击完成；
原页面出现头像卸载AbortError及AntD弃用提示，不称无控制台警告。
验证标签和Vite进程已关闭。不是生产登录/真实推理或图像识别验收。

平台尚未发布的图片能力没有在本轮补写，需提供方按真实供给发布
content.text_capability（context_window_tokens、max_output_tokens、
max_images、max_image_bytes）后，经Studio详情投影及免费输入校验复验。
纯文本切换修复可独立交付。未合并main、未部署test/生产，未重试历史任务。
