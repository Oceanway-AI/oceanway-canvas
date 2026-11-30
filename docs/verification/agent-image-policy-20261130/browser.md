# Chrome 测试站验证

2026-11-30，已部署c261a36ad09f，真实Chrome会话，访问/studio/create。
使用既有登录态，仅操作选择器与刷新；未点击发送、重试、审批或生成。

1. 页面启动出现“正在恢复工作区，同步账号、模型和项目数据”，随后恢复创作页及既有历史。
2. 打开Agent模型选择器，GPT/Claude等系列和具体型号正常显示。
3. 从gpt-6.2-sol选择Claude Fable 5，短暂显示“正在加载模型参数…”，完成后选择器title为Claude Fable 5。
4. 实际DOM图标data-model-logo为Claude.Color；刷新并重新打开助手后，仍为Claude Fable 5。
5. 选择回原gpt-6.2-sol，页面提示“已选择 gpt-6.2-sol”，title和data-model-logo分别为gpt-6.2-sol和OpenAI。
6. 图标按钮保持Logo-only，页面没有“当前模型不能看图”或“平台尚未配置输入限额”提示；本次页内console error列表为空。

现有Chrome旧tab首次连接不可用，另开同浏览器临时验证tab完成上述操作。此结果只证明真实页面读取、选择、Logo和刷新持久化；真实付费视觉推理没有执行，像素及建轮覆盖来自隔离免费夹具。
