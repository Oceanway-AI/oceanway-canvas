# Studio Agent 图片政策接入

本批沿 WP-STUDIO-026 / FS-STUDIO-001 与 Platform 五字段分阶段合同执行。
用户已撤回100张/200M扩量；9附件、16单次/16整轮观察、32MiB原件/dataURL/最终JSON保持原上限。

## 本地实现

- 前端从授权精确详情读取image_input_policy，不将缺少token能力当成不支持视觉。
  text_capability_revision进入详情缓存身份、GET查询和新轮次请求；未知POST恢复沿冻结版本。
- 后端只从SDK校验后的详情获取policy，清除客户端提交的policy，保存到原轮次和加密执行快照。
  恢复原请求沿原政策；纯文本及缺政策的旧请求不伪造图片授权。
- 图片policy不写入上下文/输出token预算。旧明确图片关闭与更严限制保留。
- 单次工具、整轮观察、原件读取、准备dataURL和最终JSON分别校验，不把16当历史整包张数。
  最终JSON包含历史与工具图像；固定素材原件、归属、凭据过期和摘要验证不变。

## 候选验证

临时 /tmp/studio-image-policy.go.work 仅用于本地消费提供方候选；不是正式SDK交付。
正式发布前必须改为官方tag、GOWORK=off验证并通过工程正常CI。

- 前端4文件16项入口用例、124外层断言通过，含完整面板34项及目录子进程；typecheck/lint通过。
- 隔离PG16，可信政策/缺失/409零授权/原单恢复、媒体目录故障下纯文本入轮、旧重试race通过。
- 真实TLS固定PNG三协议，policy-only和legacy两路径均携带真实像素；外账号、过期、不符摘要拒绝。
- source/dataURL/最终JSON独立边界、17图历史不误裁、旧显式0/小单图限制、Pi白名单/混合工具flush通过。
- 完整handler/platformintegration测试及Agent域测试、vet/build通过。
- 候选依赖组合的完整verify-before-push脚本：13项、0失败、378.4秒；
  前端3275项/75121断言，Chrome E2E76断言，后端app4分片及rest全部通过。
  本机没有golangci-lint，由正式提交的远端CI补验；这批使用GOWORK，不冒充正式SDK验证。
- 独立只读审阅发现更严政策per-inspection=1/run=2下pending聚合误拒第二次工具调用；
  修复后新增同批两次单图成功、第三次拒绝及legacy更严保护的race用例通过（6.903秒）。
- 新入轮只接受服务端可信详情中的有效政策，不能在缺失/无效政策时退回旧正值能力；
  旧加密轮次不含新准入标记时沿原合同恢复，纯文本不受影响。对应race测试通过（15.235秒）。
- 最终请求包含的历史图片每次出现均计入请求体下界，展开JSON前拒绝超限；
  复用canonicalAgentDataURL并在累加前比较剩余预算，避免重复历史图导致过量分配或溢出。
  三协议TestStudioAgentImagePolicyFinalNativeBody专项通过（1.226秒）。

本机PG端口56489、独立socket目录/tmp/studio-policy-pg-20261130；无真实模型调用/收费/历史生成重放。
候选结果不作为已部署平台或官方SDK结果；最终源码、SDK、CI、制品和现场结果在交付时追加。
