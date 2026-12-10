# Fork 新增功能与上游差异基线 (`FEATURES.fork.md`)

本文件按功能域与代码落点维护当前 fork 仓库（`One-Piecs/OpenBar`）相对上游仓库（`margbug01/OpenBar`）的全部新增功能、改动的上游文件及后续合并冲突处理策略。

- 按**版本时间线**记录的发版说明见 [CHANGELOG.fork.md](CHANGELOG.fork.md)。
- 以后每次新增/调整 Fork 功能，或合并上游分支后，均应同步更新本文件；单独使用 `FEATURES.fork.md` 文件名（而非改动上游 `README` / `CHANGELOG.md` 的大段篇幅）可避免与上游合并时产生文档冲突。

## 2026-12-10 CHAN/WAVE 架构冻结补充

当前发布线为 `release/upstream-v017`，上游共同祖先为 `892bbe062c1274bc5d735a041c7a58cdbb030ace`（v0.17.0）。本次冻结候选 `a2ff018` 已通过自动化及用户实机验收；内嵌 Hub 为 v2.3.6。下方原有元数据为 2026-12-06 的历史记录，不代表当前发布线。

- 新增独立 `work/chanlun/`、`work/analysis/`、`work/confluence/`，保留 `work/wave/`、`work/pine/`、`work/market/` 原有算法源码。
- CHAN 状态按需分配，统一结构及交易计划类型，统一 Replay 代际；图表绘制、配置、持久化、行情时钟与异步调度仍由应用层适配。
- 以后合并上游时优先保持这些包的单向依赖和现有轻量接入点；通过 `TestEngineImportBoundaries`、现有行情/WAVE/Pine 门禁和重构基准验证。
- 具体变更、性能实测、人工验收与局限见 [CHAN/WAVE 冻结验收](docs/chan-wave-refactor-acceptance.md)。

## 2026-12-10 CHAN 功能冻结与发布前核验

冻结源码 `500e6233f1c243da3ea2ce9d4a99c4ffdc687a68`，正式发布基线 `f007a136`（v0.17.0.202612102050），21个提交，74个文件，+3817/-120（包含测试、工具、翻译及文档）。本次冻结的上游共同祖先仍为 `892bbe0`；核验时上游 main 已前进至 `cb0160d`（13个新增提交），不纳入已验收版本。

- CHAN 新增功能集中于 `work/chan*`、`work/chanlun/`；独立停靠由 `work/analysis_dock.go` 与既有 CHAN/WAVE 面板适配。工具菜单复用原有开关，未增加通用菜单框架。
- 原有通用接入文件 app.go、view.go、layout.go、settings.go、analysis_replay.go、topbar.go 合计 +22/-10。market_chan.go +3/-3 是分析适配；`work/market/`、`work/wave/`、`work/pine/`、Go 依赖清单无变化。
- 后续上游同步应单独评估 app.go、view.go、settings.go、lang/en.go 等重合文件以及 Bitget、新交易界面及指标拖拽对冻结行为的影响；不得把本次实机通过直接继承给未验收的上游合并。
- 兼容与数据限制、Linux 微基准、实机确认范围、发布门禁见 [CHAN 功能冻结验收](docs/chan-signals-acceptance.md)。

## 当前基线元数据

| 项目 | 值 |
| :--- | :--- |
| 上游仓库与参考分支 | `upstream/main`（`margbug01/OpenBar`） |
| 共同祖先基线（Merge Base） | `2c8d67b`（`v0.13.0`） |
| 当前 Fork 分支与版本 | `feat/chan-chart-overlay`，`v0.13.0.202612062050`（`ee9d9ae`） |
| 差异规模（不含 `licenses/`、`go.sum`） | 共 `84` 个文件（`35` 个新增 + `49` 个修改，`+13,077 / -335`） |
| 第三方许可证同步 | `licenses/` 下新增 `22` 个许可证文件、更新 `licenses/README.txt` |
| 最后校准日期 | `2026-12-06` |

---

## 一、与上游快速对比命令

在仓库根目录运行以下命令，可随时校验本文件与真实代码差异是否漂移：

```sh
git fetch upstream
git merge-base upstream/main HEAD
git diff --name-status upstream/main..HEAD -- ':!licenses/' ':!work/go.sum'
git diff --stat upstream/main..HEAD -- ':!licenses/' ':!work/go.sum'
# 仅列出修改了上游已有文件的集合（合并上游时的潜在冲突面）
git diff --name-status --diff-filter=M upstream/main..HEAD -- ':!licenses/' ':!work/go.sum'
```

---

## 二、本分支新增功能清单（按功能域）

### 1. Longbridge Hub 三级行情源与美股夜盘（美股 / A 股 / 港股）

- **三级路由与优先级**：美股、A 股、港股的行情、K 线与实时流按严格优先级选择数据源，高优先级健康时自动停用低优先级（尤其是自动关闭内嵌 Hub 实例，避免同一长桥账号占用重复 WebSocket 长连接）：
  1. **本地服务**：环境变量 `OPENBAR_LONGBRIDGE_HUB_URL`（或默认 `http://127.0.0.1:44130`）+ `OPENBAR_LONGBRIDGE_HUB_TOKEN`（或 `~/.config/longbridge-hub/hub.local.env`）。
  2. **手工配置**：`settings.json` 中的 `HubURL` / `HubToken`。
  3. **内嵌 OAuth Longbridge Hub**：应用内集成 `github.com/One-Piecs/longbridge-hub/v2`（当前 `v2.2.1`），无需单独运行外部守护进程。
  4. **回落原源**：不可用或关闭总开关时自动回落现有数据源（Yahoo / 东方财富 / 腾讯）并定期探测恢复。
- **「设置 › 数据源」面板扩展**：支持 Longbridge Hub 总开关（`HubOff`）、手工地址与 Token、内嵌开关（`HubEmbeddedOff`）与上游区域选择（Global / CN，`HubRegion`）、一键 OAuth 2.0 网页授权/退出登录、连通性测试及实时市场权限/行情包展示卡片。
- **美股扩展时段与夜盘**：
  - 默认启用美股延长时段（`StocksETH: true`），RTH 盘前/盘后/夜盘参考价与详情优先走 Longbridge Hub（Yahoo 回落无夜盘），并在实时报价推送时同步更新详情区扩展时段价格。
  - 支持美股 23/5 交易制度（纽约时间 `2026-12-06 20:00` 切换）：之前日期维持 `20:00–4:00` 夜盘，之后日期将每日 `20:00–21:00` 设为维护休市暂停（仅过滤该时段 `V=0` 零成交平盘占位柱，保留 Blue Ocean 实盘成交柱与多小时跨时段有效柱），夜盘运行 `21:00–4:00`，图上以淡紫区分夜盘、橙色区分盘前、蓝色区分盘后。
  - 新增 `hubStream` 美股夜盘实时行情桥接（结合实时 `quote` 推送与权威 `/v1/kline` 对账）及当前打开非自选标的自动订阅实时行情，解决 Hub 隔离夜盘 K 线合成期间图表、顶栏现价与详情停滞的问题；波浪日历模块（`work/wave/calendar.go`）同步按 `2026-12-06 20:00 ET` 分界处理休市校验与未来时段预测。
  - `Bar.Session` 标记透传至 Heikin-Ashi、砖形图与小周期步进回放，保证衍生图型和回放形成中 K 线时段一致。
- **涨跌幅基准与配置同步隔离**：
  - 上市标的仅在 `Open > 0 && Last > 0` 时展示涨跌幅，统一顶部现价与涨跌幅计算口径。
  - 配置导入/导出/目录同步（`machineOwn`）自动排除 `HubOff`、`HubURL`、`HubToken`、`HubEmbeddedOff`、`HubRegion`，切换或导入配置时中止进行中的 Hub 探测与 OAuth 流程。
- **新增文件**：
  - `work/market/longbridge.go`、`work/market/longbridge_embedded.go`、`work/market/longbridge_resolver.go`、`work/market/longbridge_test.go`
  - `work/session_draw.go`、`work/session_draw_test.go`
- **涉及的上游文件**：`work/alerts.go`、`work/app.go`、`work/bundle.go`、`work/charttypes.go`、`work/dayopen.go`、`work/draw.go`、`work/extended.go`、`work/main.go`、`work/market/binance.go`、`work/market/exchange.go`、`work/market/market.go`、`work/market/yahoo.go`、`work/replay_steps.go`、`work/settings.go`、`work/settings_view.go`、`work/view.go`、`work/wave/calendar.go`

### 2. 个股详情「行情 | 资讯」与长桥资讯流

- **详情主 Tab 与延迟加载**：当启用 Longbridge Hub 且标的受支持时，右侧商品详情显示下划线主 Tab「行情 | 资讯」；默认停留在「行情」零请求，切换至「资讯」后按需调用 Hub `/v1/news`。
- **缓存、刷新与降级提示**：支持 3 分钟本地缓存（`newsFreshTTL`）、手动刷新按钮（`refresh=1`），并在连接旧版 Hub 返回 `404` 时展示友好的升级提示（不中断其余 Hub 行情路由）。
- **语言联动与链接本地化**：自动按当前界面语言（中文 / 英文）请求 `zh-CN` 或 `en` 资讯流，并在点击跳转外链前重写 `longbridge.cn` / `longbridge.com` / `longportapp.cn` / `longportapp.com` 的语言路径前缀，避免英文环境/中文环境错位打开。
- **快讯空标题回退与发布时间排序**：针对长桥快讯 `title` 为空、正文位于 `description` 的情况，按 `Title` -> 折叠空白后的 `Description` -> `URL` 顺序展示标题（悬停显示摘要 tooltip），并在加载时按 `PublishedAt` 稳定倒序排列（最新在前，缺失或非正时间戳置后）。
- **详情区布局优化**：详情内容支持 `ui.Scroll` 滚动（放宽 `detailMaxH` 上限至 `4000`），将「昨收 / 成交量」摘要卡片置顶于缠论卡片上方。
- **新增文件**：`work/news.go`、`work/news_test.go`
- **涉及的上游文件**：`work/app.go`、`work/main.go`、`work/market/longbridge.go`、`work/watchlist.go`、`work/lang/en.go`

### 3. 缠论结构指标、走势预判与冻结交易方案

- **「缠论结构」趋势指标（`chanIndicator`）**：
  - 实现 K 线包含处理、顶底分型、新笔/老笔切换、线段、两级中枢（编号 + ZG/ZD，窄图自动降级仅显编号）及类三买卖候选。
  - 严格只基于已收盘 K 线计算（回放仅消费当前进度内数据），在砖形图等非原始时间轴图表下自动隐藏结构线避免错位。
- **多维度走势预判引擎**：
  - 集成结构多空倾向因子评估（`chan_assessment.go`）、中枢突破检测（`chan_breakout.go`）、Wilder ADX14/DI + ATR14 市场体制识别（`chan_regime.go`）、大周期独立已收盘共振评估（`chan_confluence.go`）、历史同因子样本分布校准（`chan_calibration.go`）及动态方向预判（`chan_forecast.go`）。
  - 针对 `BTCUSDT` / `ETHUSDT` 增加币安现货 1 分钟突破资金流验证（`work/market/spot_flow.go`）。
- **冻结方案快照与持久化**：
  - 按已收盘 K 线生成并冻结预判快照（`chanForecastSnapshot`）及交易计划（`chanPlan`），后续仅由新收盘 K 线推进触发/止损/止盈与归档状态，每个方向保留最近 `20` 条历史记录；若历史 K 线修正或断档则明确标记失效。回放与实盘计划相互隔离并持久化。
- **图上内联控制与右栏自动避让**：
  - 图表右上角提供「价位」标注开关、缠论「预判 | 计划」及「做多 | 做空」快捷切换。
  - 右侧详情将缠论卡片收敛为「行情」页内的次级「预判 | 计划」切换，右侧图上价位卡片自动检测 VPVR 与模拟交易/回放持仓标牌边界，并在窄图时适当压缩 VPVR 或上下/向左错位避让。
- **新增文件**：
  - 核心实现（13 个）：`work/chan_assessment.go`、`work/chan_breakout.go`、`work/chan_calibration.go`、`work/chan_confluence.go`、`work/chan_detail_view.go`、`work/chan_draw.go`、`work/chan_forecast.go`、`work/chan_forecast_snapshot.go`、`work/chan_plan.go`、`work/chan_plan_draw.go`、`work/chan_plan_store.go`、`work/chan_regime.go`、`work/chan_structure.go`
  - 资金流辅模块（2 个）：`work/market/spot_flow.go`、`work/market/spot_flow_test.go`
  - 缠论专项测试（8 个）：`work/chan_assessment_test.go`、`work/chan_charttypes_test.go`、`work/chan_confluence_test.go`、`work/chan_forecast_snapshot_test.go`、`work/chan_forecast_test.go`、`work/chan_plan_test.go`、`work/chan_structure_test.go`、`work/chan_vpvr_layout_test.go`
- **涉及的上游文件**：`work/app.go`、`work/cell.go`、`work/indicator.go`、`work/pane.go`、`work/view.go`、`work/vpvr.go`、`work/watchlist.go`、`work/replay_trade.go`、`work/lang/en.go`

### 4. 触控板双指捏合缩放（主图 & 日内分时弹窗）

- **主图表与价格轴**：在 `chartInput` 中接入 `ui.InputZoom` 事件（经 `validZoomScale` 校验缩放因子），支持双指捏合缩放 K 线间距及手动坐标模式下缩放价格轴（`work/view.go`）。
- **日线日内分时弹窗**：在 `intradayWheel` 中接入 `ui.InputZoom`，按 `intradayPinchStep = 0.15` 累计对数缩放幅度，实现双指张开/捏合增减展示天数（`work/intraday.go`）。

### 5. 跨平台体验与局部稳定性补丁（上游若已修复可收敛）

- **模拟交易满仓反向平仓挂单**：在 `paperAccount.place` 中当下单方向与持仓相反时直接使用持仓数量 `a.Pos.Qty`，避免 x86_64/Linux 下剩余可用资金浮点舍入为 0 导致限价/触发平仓单被拒（`work/paper.go`、`work/paper_test.go`）。
- **窄屏工具栏与回放控制栏紧凑适配**：调小顶部对比按钮边距与窄屏回放控件字号/内边距，适配 Linux/英文界面下 960px 宽度的显示边界（`work/topbar.go`、`work/replay.go`、`work/replay_steps.go`、`work/replay_trade.go`）。
- **应用生命周期与外链**：在 `main.go` 注册 `mygo.App.OnQuit(func() { a.close() })` 优雅关闭 Hub 资源，并注入 `mygo.Shell.OpenExternal`（`work/main.go`）。

### 6. Fork 发布流水线、更新源与第三方许可证

- **独立发布标识与更新通道**：`work/mygo.json` 切换到 `One-Piecs/OpenBar` 仓库、独立 Ed25519 更新公钥、`CHANGELOG.fork.md` 更新日志，以及四段版本号 `<upstream>.<YYYYMMDDHHMM>`；`work/update.go` 中的「关于 / Release 页面」指向 fork 仓库。
- **自动化发布脚本与 CI**：
  - 新增 `tools/release.sh`（默认写入四段版本号、校验 `CHANGELOG.fork.md`、打 `v*.*.*.*` tag 并推送触发 GitHub Actions；也支持 `--local` / `--build-only`）、`tools/build-local.sh`、`tools/ci-build-platforms.sh`（独立工作目录并行编译 MyGo 目标）。
  - 改写 `.github/workflows/release.yml`：支持 `v*.*.*.*` tag 触发、单 runner 安装工具链并并行构建签名 macOS（`darwin/arm64`）与 Windows（`windows/amd64`）产物、校验更新清单及自动发布。
- **第三方许可证收集**：`tools/licenses.go` 对缺失独立许可证文件的 `github.com/longbridge/*` 子模块复用 `openapi-go` 许可证，并同步 `licenses/` 打包资源。
- **文档同步**：`README.md` 与 `README.zh-CN.md` 补充 Longbridge Hub、美股夜盘与缠论结构说明；`.github/PULL_REQUEST_TEMPLATE.md` 仅 1 处行尾空白差异。

### 7. 双语国际化同步

- **`work/lang/en.go`**：同步补充 Longbridge Hub 设置、市场行情包、资讯与错误信息、缠论指标/预判/方案/结构标签的完整英文翻译，保证 `go test ./lang` 与 `TestEnglishShowsNoChinese` 全绿。

---

## 三、修改的上游文件与合并冲突对照表

以下列出相对 `upstream/main`（`2c8d67b`）所有被修改的 `49` 个上游文件，便于合并上游时快速决策：

### A. 永久 Fork 独立配置（合并时一律保留本分支定义）

| 文件 | 改动内容与作用 | 合并上游处理建议 |
| :--- | :--- | :--- |
| `work/mygo.json` | `One-Piecs/OpenBar` 更新仓库、公钥、四段版本号、`../CHANGELOG.fork.md` | 保留 Fork 的 `updates` 与当前版本号结构；仅参考上游新增资产或配置项 |
| `work/update.go` | GitHub 主页与 Release 页 URL 改为 `One-Piecs/OpenBar` | 保留 Fork URL；合并上游更新器逻辑改动 |
| `.github/workflows/release.yml` | Fork 自动发布 workflow（`v*.*.*.*`、签名构建与清单校验） | 保留 Fork workflow；关注上游新增依赖/构建步骤 |
| `tools/licenses.go` | `github.com/longbridge/*` 许可证回退查找逻辑 | 保留补丁并确认每次改 `work/go.mod` 后重跑 `go run tools/licenses.go` |
| `work/go.mod` / `work/go.sum` | 引入 `github.com/One-Piecs/longbridge-hub/v2 v2.2.1` 及长桥 SDK/依赖 | 合并上游新依赖后执行 `go mod tidy` 与 `go run tools/licenses.go` |
| `licenses/README.txt` | 第三方许可证汇总清单（`25` 个模块） | 无需手改，由 `go run tools/licenses.go` 重新生成 |
| `README.md` / `README.zh-CN.md` | 补充 Longbridge Hub 数据源、夜盘与缠论说明 | 吸收上游新特性文档段落，保留 Fork 功能段落 |
| `.github/PULL_REQUEST_TEMPLATE.md` | 仅移除 `- ` 末尾 1 个空格 | 若合并冲突直接采用上游即可 |

### B. 核心功能挂接点（合并上游时需小心合并并重点回归）

| 文件 | 归属功能域 | 改动摘要 |
| :--- | :--- | :--- |
| `work/alerts.go` | Hub/行情 | `quotedSymbols` 自动包含当前活跃图表标的 |
| `work/app.go` | Hub + 资讯 + 缠论 | Hub 配置同步、数据源路由优先、关闭清理、`news` 状态、实时扩展行情同步、图元联动 |
| `work/bundle.go` | Hub | 配置同步隔离（`machineOwn` 排除 Hub 字段）、替换前取消 Hub 检测/OAuth |
| `work/cell.go` | 缠论 | 图表单元状态（`chanShort`、`chanShowPlan`、`chanForecastPick`/`Gen`） |
| `work/charttypes.go` | Hub/夜盘 | `heikinAshiBars`、`renkoBars` 保留 `Session` 字段 |
| `work/dayopen.go` | Hub/基准 | `change` 增加 `q.Open > 0 && q.Last > 0` 有效判断 |
| `work/draw.go` | Hub/夜盘 | 启用显式 `Session` 分段时调用 `drawSessionBands` |
| `work/extended.go` | Hub/夜盘 | 新增 `SessionOvernight` 夜盘颜色/文案，扩展时段优先走 `feedOf` |
| `work/indicator.go` | 缠论 | 注册 `chanIndicator`，`series` 挂载结构/预判/计划/校准缓存 |
| `work/lang/en.go` | 双语 | 全量新增功能的英文翻译词条 |
| `work/main.go` | Hub + 资讯 | 注册 `OnQuit` 关闭资源，注入 `openExternal` |
| `work/market/binance.go` | Hub/夜盘 | `Ticker` 增加可选 `Ext` / `ExtKnown` 实时扩展时段报价字段 |
| `work/market/exchange.go` | Hub/夜盘 | `joinBar` 合柱时处理跨时段 `Session` |
| `work/market/market.go` | Hub/夜盘 | `Bar` 结构体增加 `Session` 字段 |
| `work/market/yahoo.go` | Hub/夜盘 | 导出 `SessionOvernight`、美股 23/5 时间辅助函数并在 `groupBars` 复用 `joinBar` |
| `work/pane.go` | 缠论 | 叠加层范围、数据新鲜度及预判/计划绘制入口 |
| `work/settings.go` | Hub/夜盘 | `StocksETH` 默认 `true`；新增 `HubOff`/`URL`/`Token`/`EmbeddedOff`/`Region` |
| `work/settings_view.go` | Hub | 「设置 › 数据源」Hub 配置项、OAuth 授权按钮与账户权限卡片 |
| `work/view.go` | 缠论 + 捏合 + 基准 | 放宽 `detailMaxH`、现价涨跌幅口径、23/5 ETH 文案、缠论浮层开关、`InputZoom` 捏合缩放 |
| `work/vpvr.go` | 缠论 | 绘制 VPVR 时调用 `chanVPVRWidth` 自动避让缠论价位卡片 |
| `work/watchlist.go` | 资讯 + 缠论 | 详情滚动区域、行情/资讯 Tab 切换、统计摘要置顶及缠论详情卡片入口 |
| `work/wave/calendar.go` | Hub/夜盘 + 波浪 | 美股 23/5（`2026-12-06` 起 `20:00–21:00 ET` 休市、`21:00–04:00 ET` 夜盘）日历收盘与未来时段适配 |

### C. 可随上游修复收敛的局部补丁与配套测试

- **局部体验与稳定性补丁（`6` 个文件，同步上游时先看上游是否已有等价修复）**：
  - `work/paper.go`（满仓反向平仓按 `Pos.Qty` 下单）
  - `work/replay.go` / `work/replay_steps.go` / `work/replay_trade.go`（窄屏间距 + 步进保留 `Session` + 持仓标牌尺寸信息用于避让）
  - `work/topbar.go`（对比按钮紧凑边距）
  - `work/intraday.go`（日内弹窗双指捏合缩放天数）
- **配套修改的上游测试文件（`16` 个文件）**：
  - `work/agent_api_test.go`、`work/custom_test.go`、`work/extended_test.go`、`work/indicator_view_test.go`、`work/intraday_test.go`、`work/listed_app_test.go`、`work/market/yahoo_test.go`、`work/pane_test.go`、`work/paper_test.go`、`work/replay_steps_test.go`、`work/search_test.go`、`work/settings_test.go`、`work/toolbar_test.go`、`work/view_test.go`、`work/watchlist_test.go`、`work/yahoo_test.go`

---

## 四、后续维护与同步上游操作规范

1. **在本分支新增/修改功能时**：
   - 优先将独立逻辑放进新增的 `work/*_...go` / `work/market/*_...go` 文件，减少对上游共有文件的侵入。
   - 在本文档「二、本分支新增功能清单」对应章节补充行为与文件清单；若触及新的上游已有文件，同步登记到「三、修改的上游文件与合并冲突对照表」。
   - 同时在 [CHANGELOG.fork.md](CHANGELOG.fork.md) 顶部 `## 未发布` 下追加面向最终用户的更新要点。
2. **从 `upstream/main` 同步合并后**：
   - 先运行第一章中的对比命令核对所有变更文件；对「C 类可收敛补丁」确认上游是否已合并解决，避免重复补丁或回归。
   - 对「A 类永久配置」和「B 类核心挂接点」逐项核对冲突解决结果，确保长桥 Hub 路由、夜盘、资讯 Tab 与缠论功能完整保留。
   - 在 `work/` 执行全套离线验证后，刷新本文档顶部的基线元数据（Merge Base、版本号、文件计数与日期）：
     ```sh
     cd work
     go test -count=1 ./...
     go test -race ./pine ./lang ./market ./signalbot
     go vet ./...
     GOOS=windows GOARCH=amd64 go vet ./...
     ```
   - 若改动了 `work/go.mod`，务必在仓库根目录运行 `go run tools/licenses.go` 并确认 `TestLicensesHaveEveryModule` 通过。
