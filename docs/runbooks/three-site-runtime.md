# 三站共用后端的开发运行

`cmd/server` 只创建一份 Repository、Service、画布服务、Redis 协调器与后台 worker。三个前端入口使用同一业务库和同一套 API。不要按站点再启动三个连接此库的 API/worker，也不要恢复已退役的复制库 writer。

三组配置分别使用 `STUDIO_`、`DRAMA_`、`COMMERCE_` 前缀，均需设置：

| 后缀 | 含义 |
| --- | --- |
| `PUBLIC_ORIGIN` | 该站已登记的完整 HTTPS origin |
| `PUBLIC_BASE_PATH` | 该站路径；根站为空，子路径没有末尾斜线 |
| `PLATFORM_ORIGIN` | 服务端访问 Platform 的地址 |
| `PLATFORM_BROWSER_ORIGIN` | 可选，浏览器访问 Platform 的 HTTPS origin |
| `PLATFORM_PRODUCT_KEY` | 此站完整产品凭据 `key_id.secret`；只在后端私密环境中注入，导出 JSON 中的裸 `secret` 不可直接使用 |
| `PLATFORM_SESSION_HOSTS` | 三站真实 Host；明确列出，不信任转发头 |
| `PLATFORM_ALLOWED_ORIGINS` | 三站真实 HTTPS origin；明确列出 |

产品标识固定为 `studio`、`drama`、`commerce`，不存在前端可选的产品凭据。三组配置均须允许实际跨站编辑时使用的 Host/Origin。依然需要显式配置 `DATABASE_URL`、`REDIS_URL`、`CANVAS_BACKEND_DATA_DIR`、`CANVAS_CORS_ORIGINS`，保留当前 Platform 的正式用户身份和资金规则。

本地 HTTPS 开发入口可采用：

```text
STUDIO_PUBLIC_ORIGIN=https://test.oceanway.tech
STUDIO_PUBLIC_BASE_PATH=/dev/studio/studio-zao
DRAMA_PUBLIC_ORIGIN=https://test.oceanway.tech
DRAMA_PUBLIC_BASE_PATH=/dev/drama/drama-zao-local
COMMERCE_PUBLIC_ORIGIN=https://test.oceanway.tech
COMMERCE_PUBLIC_BASE_PATH=/dev/commerce/commerce-zao
```

对应三组 `PLATFORM_SESSION_HOSTS=test.oceanway.tech`、`PLATFORM_ALLOWED_ORIGINS=https://test.oceanway.tech`。以上是本批实际登记的开发路径；其他成员使用自己的正式登记，不复用本人的产品秘密。不要把未登记的 localhost 端口当作登录入口。当前运行及恢复位置见[联合开发回执](../verification/three-site-development-20261207/joint-acceptance.md)。

代理把三个 `<base>/api/...` 路径转到同一个后端端口，并保留完整路径、Host、Origin、Cookie。后端根据配置中的 public host 与路径前缀选择站点，在进程内去除前缀后交给同一 Gin `/api` 路由。不使用 `X-Forwarded-Host` 或浏览器自报 product 选择身份。`GET <base>/api/sites` 返回 `{studio,drama,commerce}` 三个可信完整入口地址。

前端分别以对应 `VITE_APP_PRODUCT` 和 `VITE_APP_BASE_PATH` 启动/构建，其 API base 为 `<base>/api`。业务项目的 `HomeSite` 决定模型、执行与任务归属，换站编辑保持原 Project/Canvas ID。型号目录请求可带 `canvas_id`，服务器从已鉴权的画布和项目关系选择产品；创建任务会再次从数据库核验。

任务在 `Task.PlatformProduct` 与加密执行信封中保存原产品。重启后轮询、归档及释放仍选择原客户端，原 Platform request/receipt 和幂等命令保持不变。素材原件仍按用户及固定版本唯一，上传、授权和原绑定分别保存所属产品；跨站引用不会复制原件或借用 Studio 凭据。

本次采用新开发库/schema110，不为旧三库 peer、handoff ticket 或 iframe 建兼容链。旧单产品 `reset-studio` 维护命令不用于三站共享库；需要清空含 Platform 引用的库时仍须先按实际产品释放原外部绑定和授权，不能仅删除本地记录。

开发验证只覆盖当前改动：三站请求路由、共同项目/画布、原产品任务恢复。无全量 CI、全仓测试、付费模型调用或远端发布。现 SDK `v1.0.0-rc.12` 的个人视频最终账单确认仅开放 Studio，Drama/Commerce 此分支明确返回 `product_final_bill_unavailable`；不借 Studio 产品绕过提供方限制。
