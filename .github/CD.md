# Studio、Drama 和 Commerce 共享交付

[交付声明](../deploy/delivery.json) 只定位服务、制品和环境目标。四个单元的测试目标均为 `ow-test2`。`studio-web` 和 `studio-api` 的生产目标为 `ow1`。`suite-drama` 和 `suite-commerce` 未登记生产主机，保持 `null`，不得沿用 Studio 或独立产品的目标。用 `python3 -B .github/check_delivery.py` 离线核对。声明、CI 和合并均不授予发布权限。

1. CI 仅用 GitHub 托管执行器，检查附件不得直接晋级。CD 只经 `ow-test2`。核对完整提交、通过的检查、锁文件和本轮授权。发布前回读实际主机、服务身份、入口和运行版本，任一不符时停止。标准流程无需单独的适配器验收、签批文件或演练密钥。
2. 经 `~/.local/bin/ow-build` 使用固定工具链与基础镜像摘要隔离构建 `linux/amd64` 制品，核对清单、归档摘要和同任务清场回执。失败、取消或断线也要核实清场。分别核对 studio-web 静态包和 studio-api、suite-drama、suite-commerce 的后端版本。
3. 共享测试按本轮团队授权执行，仅将测试通过的同一制品按摘要晋级。生产发布、迁移、切换和回退各按执行人、动作、目标和版本单独核实明确授权。按环境锁定共享部署单元，复核当前版本、数据库、备份、在途任务及兼容回退组合。按 [三站手册](../docs/runbooks/three-site-runtime.md) 核对三个前缀、身份和同一 API，保持单组 worker，禁止重复启动消费者。
4. 记录操作号、前后版本、健康检查与业务结果。中断先按原号核对真实状态，结果未知时禁止重发。回退只用已验证兼容的版本，并复查健康和原入口。

原流程源码可在 `d6b3db34674ba21c8500b9fea898b98bfd64de4a` 的 .github/workflows 查阅。历史标签不可用来绕过现行入口。恢复失败时保留运行和兼容回退版本，记录故障及未决状态。
