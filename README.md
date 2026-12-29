# OceanWay Canvas

Studio、Drama、Commerce 共用本仓的 React 前端、Go API、业务数据库与后台任务。前端按产品选择页面，后端按已登记的 Host 和路径识别站点。项目、画布、任务、素材引用和原生 Pi Agent 由本仓实现。身份、模型、执行授权、资金和长期素材由 OceanWay Platform 提供。

- [工程文档和来源](docs/index.md) · [三站开发环境](docs/runbooks/three-site-runtime.md) · [协作与测试](CONTRIBUTING.md)
- [现行业务规则与交付记录](https://github.com/Oceanway-AI/oceanway-docs/tree/main/content/docs/03_项目/oceanway-canvas) · [系统地图](https://github.com/Oceanway-AI/oceanway-docs/blob/main/architecture/README.md)

## 本地开发

准备 Go 1.25.1、Node、Bun、PostgreSQL、Redis 和私有 Platform SDK 的读取权限。版本依据见 [Go 模块](backend/go.mod)、[前端依赖](web/package.json) 和[质量检查](.github/workflows/quality.yml)。先按 [.env.example](.env.example) 与[三站运行手册](docs/runbooks/three-site-runtime.md) 在后端私密环境注入三组配置及服务连接。使用已登记的 HTTPS 开发入口，产品密钥不得进入浏览器或仓库。

以下命令只用于已获准启动的独立开发环境。确认数据库为空或已核对迁移和备份，共享后端的使用者跳过后端初始化和启动。

```bash
git clone https://github.com/Oceanway-AI/oceanway-canvas.git
cd oceanway-canvas
mkdir -p .local/project-workbench-debug .local/cache
cd backend/agent-runtime/pi
npm ci --omit=dev --ignore-scripts
cd ../..
CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug go run ./cmd/migrate-schema up
CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug go run ./cmd/server
```

从仓根另开终端启动前端。仅设置所需的前端变量，按实际登记替换示例路径。

```bash
cd web
bun install --frozen-lockfile
VITE_APP_PRODUCT=studio VITE_APP_BASE_PATH=/studio/ bun run dev
```

前端代理目标使用 `VITE_API_PROXY_TARGET`，基础路径与后端对应站点的 `PUBLIC_BASE_PATH` 匹配。开发时未设置 `YINGCE_AGENT_URL`，由后端启动 Node。远程模式见 [Agent 服务](yingce-agent/README.md)。

## 验证与交付

需要数据库的测试通过 `CANVAS_TEST_POSTGRES_DSN` 使用独立测试库和隔离 schema。查阅[验证范围](AGENTS.md#运行与验证)选择用例。迁移前按[数据库说明](docs/content/docs/backend/backend-database.mdx)核对实际版本和恢复点，禁止在三站共享库使用旧单站重置命令。

交付按[持续交付说明](.github/CD.md)核对授权、兼容版本、制品摘要和清场回执。保护配置、数据目录和备份，问题报告参见[安全策略](SECURITY.md)。

## 许可证

本项目源自 [Open AI Canvas](https://github.com/ddcat-ai/open-ai-canvas/tree/b05d71d23f4cc81d0df2b6872124593215c6e2e7)，采用 [MIT](LICENSE) 协议，另见 [NOTICE](NOTICE)。项目特定代码的版权归 Open AI Canvas 贡献者所有；第三方组件按各自附带的许可证和版权声明使用。

---

## 贡献者与团队

感谢参与产品设计、开发、测试、内容和社区建设的成员。

<table>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-sikongyue.png" alt="爱笑的毛毛虫" width="72" height="72"><br>
  <strong>爱笑的毛毛虫</strong><br>
  <sub>用户名：sikongyue</sub><br>
  <sub><a href="mailto:315515767@qq.com">315515767@qq.com</a></sub><br>
  <sub><em>正在啃 main 分支，争取下次 merge 的时候变成蝴蝶</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-delve.jpg" alt="delve-s" width="72" height="72"><br>
  <strong>delve-s</strong><br>
  <sub><a href="mailto:3013141136@qq.com">3013141136@qq.com</a></sub><br>
  <sub><em>我亦无他，惟手熟尔</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-CyrusAuyeung.jpg" alt="CyrusAuyeung" width="72" height="72"><br>
  <strong>CyrusAuyeung</strong><br>
  <sub><a href="mailto:cyrusauyeungho@gmail.com">cyrusauyeungho@gmail.com</a></sub><br>
  <sub><em>HKUST(GZ) UG</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-nz.jpg" alt="奶大佬" width="72" height="72"><br>
  <strong>奶大佬</strong><br>
  <sub><a href="mailto:1304634970@qq.com">1304634970@qq.com</a></sub><br>
  <sub><em>人生就是要不断的探索</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-dyh.jpg" alt="dyh" width="72" height="72"><br>
  <strong>dyh</strong><br>
  <sub><a href="mailto:1613203335@qq.com">1613203335@qq.com</a></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-kyori.jpg" alt="kyori" width="72" height="72"><br>
  <strong>kyori</strong><br>
  <sub><a href="mailto:1771634408@qq.com">1771634408@qq.com</a></sub><br>
  <sub><em>励志成为未来最好用的画布仓库的贡献者</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-bowen.jpg" alt="Bowen" width="72" height="72"><br>
  <strong>Bowen</strong><br>
  <sub><a href="mailto:admin@bowen.games">admin@bowen.games</a></sub><br>
  <sub><em>剑走偏峰，雷厉风行。</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-ken.jpg" alt="ken" width="72" height="72"><br>
  <strong>ken</strong><br>
  <sub><a href="mailto:2506802@qq.com">2506802@qq.com</a></sub><br>
  <sub><em>走自己的路</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-fish.png.jpg" alt="fish" width="72" height="72"><br>
  <strong>fish</strong><br>
  <sub><a href="mailto:cihai.sea@gmail.com">cihai.sea@gmail.com</a></sub><br>
  <sub><em>AI 界热于助人的拖油瓶</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-QAyong.jpg" alt="QAyong" width="72" height="72"><br>
  <strong>QAyong</strong><br>
  <sub>ID / B站：QAyong</sub><br>
  <sub><a href="mailto:2110491559@qq.com">2110491559@qq.com</a></sub><br>
  <sub><em>AI 短剧合规，资产确权</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-K37ix.jpg" alt="_K37ix." width="72" height="72"><br>
  <strong>_K37ix.</strong><br>
  <sub><a href="mailto:2773843782@qq.com">2773843782@qq.com</a></sub><br>
  <sub><em>Making things that think</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-rou.jpg" alt="Rou" width="72" height="72"><br>
  <strong>Rou</strong><br>
  <sub><a href="mailto:rou325089@163.com">rou325089@163.com</a></sub><br>
  <sub><em>上善若水</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-vv.jpg" alt="vv" width="72" height="72"><br>
  <strong>vv</strong><br>
  <sub>dy/xhs：荣灵</sub><br>
  <sub><a href="mailto:2838033228@qq.com">2838033228@qq.com</a></sub><br>
  <sub><em>就是水水</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-dominic1556.jpg" alt="Dominic1556" width="72" height="72"><br>
  <strong>Dominic1556</strong><br>
  <sub><a href="mailto:184026530@qq.com">184026530@qq.com</a></sub><br>
  <sub><em>Done is better than perfect</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-yuxi.jpg" alt="宇熙" width="72" height="72"><br>
  <strong>宇熙</strong><br>
  <sub><a href="mailto:53121904@qq.com">53121904@qq.com</a></sub><br>
  <sub><em>年轻的时候不狂，老了拿什么回忆</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-yingzi.png" alt="影子" width="72" height="72"><br>
  <strong>影子</strong><br>
  <sub><a href="mailto:305818148@qq.com">305818148@qq.com</a></sub><br>
  <sub><em>年纪大佬才明白人要顺势而为。</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-ray.jpg" alt="Ray" width="72" height="72"><br>
  <strong>Ray</strong><br>
  <sub><a href="mailto:cnraylee@qq.com">cnraylee@qq.com</a></sub><br>
  <sub><em>AI时代的全栈落地工，欢迎找我聊需求</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-bjsg.jpg" alt="不见山谷" width="72" height="72"><br>
  <strong>不见山谷</strong><br>
  <sub>VV：yu170718</sub><br>
  <sub><a href="mailto:1762202553@qq.com">1762202553@qq.com</a></sub><br>
  <sub><em>空山不见人，但闻人语响</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-yep.jpg" alt="yep" width="72" height="72"><br>
  <strong>yep</strong><br>
  <sub><a href="mailto:1239738103@qq.com">1239738103@qq.com</a></sub><br>
  <sub><em>思考，坚持</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-hamburger.jpg" alt="汉堡爸爸" width="72" height="72"><br>
  <strong>汉堡爸爸</strong><br>
  <sub>VV：jxs62888</sub><br>
  <sub><a href="mailto:309151651@qq.com">309151651@qq.com</a></sub><br>
  <sub><em>没什么大不了</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-daqzia.jpg" alt="daqzia" width="72" height="72"><br>
  <strong>daqzia</strong><br>
  <sub>VV：wangzhiwei-8234</sub><br>
  <sub><a href="mailto:wzwzcb@gmail.com">wzwzcb@gmail.com</a></sub><br>
  <sub><em>NullPointerException</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-xingmeng.jpg" alt="醒梦" width="72" height="72"><br>
  <strong>醒梦</strong><br>
  <sub>VV：love-is-heart-is</sub><br>
  <sub><a href="mailto:1948863412@qq.com">1948863412@qq.com</a></sub><br>
  <sub><em>Always believe that good things will happen</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-morrow.jpg" alt="morrow" width="72" height="72"><br>
  <strong>morrow</strong><br>
  <sub>VV：morrow0127</sub><br>
  <sub><a href="mailto:3201190041@qq.com">3201190041@qq.com</a></sub><br>
  <sub><em>最难不过坚持</em></sub>
</td>
</tr>
<tr>
<td align="center" valign="top" width="33%">
  <img src="assets/user-chunqiu.jpg" alt="春秋" width="72" height="72"><br>
  <strong>春秋</strong><br>
  <sub>Agent 记忆核心贡献者 · VV：A13068788886</sub><br>
  <sub><a href="mailto:558328@qq.com">558328@qq.com</a></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-song.jpg" alt="亿媒网老宋" width="72" height="72"><br>
  <strong>亿媒网老宋</strong><br>
  <sub><a href="https://em8.top">亿媒网 em8.top</a> · <a href="mailto:61731514@qq.com">61731514@qq.com</a></sub><br>
  <sub><em>全国10W+媒体、自媒体，助力企业品牌传播</em></sub>
</td>
<td align="center" valign="top" width="33%">
  <img src="assets/user-Wyatt_K.png" alt="Wyatt_K" width="72" height="72"><br>
  <strong>Wyatt_K</strong><br>
  <sub><em>千里之行，始于足下。</em></sub>
</td>
</tr>
</table>

## 3D 预演台赞助用户

感谢以下用户赞助 3D 预演台的开发。

<table>
<tr>
<td align="center" width="20%"><a href="https://github.com/TripsCoder"><img src="https://github.com/TripsCoder.png?size=128" width="64" height="64" alt="TripsCoder"><br><sub><strong>@TripsCoder</strong></sub></a></td>
<td align="center" width="20%"><a href="https://github.com/sugtex"><img src="https://github.com/sugtex.png?size=128" width="64" height="64" alt="sugtex"><br><sub><strong>@sugtex</strong></sub></a></td>
<td align="center" width="20%"><a href="https://github.com/Leyi813"><img src="https://github.com/Leyi813.png?size=128" width="64" height="64" alt="Leyi813"><br><sub><strong>@Leyi813</strong></sub></a></td>
<td align="center" width="20%"><a href="https://github.com/daoge05178"><img src="https://github.com/daoge05178.png?size=128" width="64" height="64" alt="daoge05178"><br><sub><strong>@daoge05178</strong></sub></a></td>
<td align="center" width="20%"><a href="https://github.com/AetherNo2332"><img src="https://github.com/AetherNo2332.png?size=128" width="64" height="64" alt="AetherNo2332"><br><sub><strong>@AetherNo2332</strong></sub></a></td>
</tr>
</table>

<table>
<tr>
<td align="center" width="20%"><strong>vv</strong><br><sub>2838033228@qq.com</sub></td>
<td align="center" width="20%"><strong>克里斯</strong><br><sub><a href="https://artbox.top">artbox.top</a></sub></td>
<td align="center" width="20%"><strong>宇熙</strong><br><sub>53121904@qq.com</sub></td>
<td align="center" width="20%"><strong>落羽</strong><br><sub>luoyyv66@gmail.com</sub></td>
<td align="center" width="20%"><strong>今夕何在</strong><br><sub>809321478@qq.com</sub></td>
</tr>
<tr>
<td align="center" width="20%"><strong>Alpha-M·Break</strong><br><sub>15739564793@qq.com</sub></td>
<td align="center" width="20%"><strong>不吃鸭梨</strong><br><sub>elio02519@gmail.com</sub></td>
<td align="center" width="20%"><strong>九月</strong><br><sub>563641352@qq.com</sub></td>
<td align="center" width="20%"><strong>A</strong><br><sub>jiaboxuan1205@gmail.com</sub></td>
<td align="center" width="20%"><strong>fochaobaby</strong><br><sub>leoxie.design@gmail.com</sub></td>
</tr>
</table>
