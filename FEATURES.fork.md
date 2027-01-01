# Fork 新增功能与上游差异基线 (`FEATURES.fork.md`)

本文件按功能域与代码落点维护当前 fork 仓库（`One-Piecs/OpenBar`）相对上游仓库（`margbug01/OpenBar`）的主要功能差异与合并维护要点。完整文件差异以 Git 对比为准。

- 按**版本时间线**记录的发版说明见 [CHANGELOG.fork.md](CHANGELOG.fork.md)。
- 下游 Fork 新增、调整或移除功能时，在同一个变更中更新本文件，无需等到发版。合并上游后，同步核对功能差异并刷新基线。

## 当前基线元数据

| 项目 | 值 |
| :--- | :--- |
| 上游基线 | `margbug01/OpenBar` 的 `v0.20.18`（`fe716b5a`） |
| 当前正式发布分支 | `release/fork` |
| 上一版 Fork | [v0.20.17.202612311800](https://github.com/One-Piecs/OpenBar/releases/tag/v0.20.17.202612311800)（`273ac31d`） |
| 内嵌 Longbridge Hub | `v2.3.7` |
| 最后校准日期 | 2027-01-01 |

合并 v0.20.12 时，桌面外壳保留缠论和波浪停靠面板，配置导出继续隔离长桥凭据，长桥盘前盘后和夜盘报价与上游批量报价分别接入。关键接入见 `work/view.go`、`work/bundle.go` 和 `work/extended.go`。

合并 v0.20.18 时，Android 更新使用 Fork 发布源，桌面发布纳入原生 Windows ARM64；显式新浪行情和 Exness 限速回放接入现有行情链路，保留 Hub 生命周期与分析独立窗口。

合并 v0.20.17 时，自选详情的价格闪烁沿用 Fork 的行情源提示与延长时段报价，指标列表保留页签和增删时的滚动位置。主图 K 线显隐沿用 Fork 的高低点标记布局。

合并 v0.20.16 时，指标批量删除沿用波浪任务清理，Pine 时间参数接入 Fork 原生回测。短历史缓存保留 SQLite 写入，手机竖屏周期栏加入横向滚动。

合并 v0.20.15 时，自选详情接入美股常规时段状态，保留 Fork 行情源提示与盘前、盘后、夜盘成交价。指标弹窗保留新增和删除后的滚动位置，脚本绘图接入上游台阶线和柱状图的对齐规则。

合并 v0.20.14 时保留每标签自选与命名、本地 `HIST` 分钟线、手机横屏灵动岛布局与右上角谷歌账号按钮的上游行为；冲突处保留 Fork 的行情源状态、命名输入、绘图 mapper 的图表显示与缓存接入、Longbridge OAuth 和 iOS 沙盒配置。

回放跨周期保留持仓与多仓位拖拽止盈止损、欧洲交易所、Twelve Data 与 Exness、自选 K 线本地缓存、自选「盘前/后」列、工具菜单品种新闻/财经日历/分享图表、系统钥匙串密钥存储与 Pine 兼容升级来自上游 v0.20.1。Fork 将长桥个股详情资讯独立到 `work/longbridge_news.go` 与上游品种新闻弹窗并存，缠论主图价位避让适配多仓位模拟标牌，Longbridge Hub `ChartFeed` 保留独立 seed/对账路径并支持回放跨周期续接。[上游发布说明](https://github.com/margbug01/OpenBar/releases/tag/v0.20.1)

A 股启用 Longbridge 并选择自动数据源时，报价和支持的不复权 K 线按 Longbridge、通达信、东方财富、腾讯行情的顺序尝试。前复权 K 线跳过通达信。A 股和港股的后复权图表沿用东方财富适配器。显式选择继续固定到对应供应商。主图切源时替换整段历史，SQLite 将通达信数据与其他来源分开保存。新版本的 A 股东方财富备用缓存采用独立口径标识，避开旧版可能混入通达信补数的历史。见 `work/market/longbridge_chart_source.go`、`work/market/longbridge_ashare_quotes.go` 和 `work/kline_sqlite.go`。

本次 Fork 增加 SQLite K 线持久缓存。`work/kline_sqlite.go` 提供 WAL 数据库、来源与口径隔离、verified/pending 状态、覆盖校验、旧 JSON 指纹迁移、统计和清理。普通 Feed、Longbridge ChartFeed seed、source epoch 历史分页及实际 Yahoo fallback provider 共用该持久层。forming bar 仍只在内存中更新；SQLite 关闭或不可用时（含 iOS）Longbridge ChartFeed 改用 `work/chart_cache_json.go` 的 JSON 持久缓存，仍按来源、复权、交易时段和口径隔离，并复用校验与清理策略。缓存管理页显示 SQLite 诊断并提供全部清理确认。指标设置的线条粗细选择状态在点击后立即刷新，与主图样式保持一致（`work/indicator_view.go`）。关键接入位于 `work/kline_cache.go`、`work/market_feed.go`、`work/market_route.go`、`work/kline_cache_view.go`。

隐藏副图指标时释放副图空间；主图图例提供左侧固定按钮的紧凑恢复入口，指标列表也支持恢复原实例，再次显示时恢复原有高度。见 `work/pane.go`、`work/indicator_view.go`、`work/hidden_pane.go`、`work/lang/en_hidden_pane.go` 和 `work/hidden_pane_test.go`。

对象树中的长指标名称可收缩，确保显示、设置与删除按钮留在对话框内。见 `work/objtree.go` 和 `work/objtree_long_indicator_test.go`。

`loadOlder()` 在共享行情源代数与当前图表不一致时不发起历史分页，回调因共享源代数变化被丢弃且未替换图表代数时复位 `older`，避免左下角加载提示卡住。见 `work/app.go` 和 `work/load_older_source_test.go`。

`MA System` 新增「标记显示」开关（默认「候选信号」，可切换「仅实际发单」），并在成交离场 K 线显示 `SL` / `TP` / `Exit` 文字标签。见 `work/indicators/ma_system.pine`、`work/lang/en_ma_system.go` 和 `work/pine/ma_system_test.go`；退出原因由 `work/pine/strategy.go` 中的 OpenBar Pine 扩展提供。

本次 Fork 内置 FibAlgo 开源指标套件（8 个，MPL-2.0 © FibAlgo，脚本位于 `work/indicators/fibalgo_*.pine`，公共库在 `work/indicators/lib/closedbarfib.pine`），指标选择器新增独立「FibAlgo」分类（`work/fibalgo.go` 注册分类与图标、`work/scripts.go` 追加 `shippedScripts` 条目与搜索别名）：

1. `fibalgo_event_stats` 事件统计·上涨概率（Wilson 95% 置信区间、基准概率与冷却去重）
2. `fibalgo_risk_reward` 风险收益护栏（仓位、止损止盈与风控提示）
3. `fibalgo_pdhl_record` 前日/前周高低点（PDH/PDL/PWH/PWL、流动性扫单与有效突破记录）
4. `fibalgo_wyckoff_nine_tests` 威科夫九项测试（吸筹/派发的 SC/BC 与二次测试评分表）
5. `fibalgo_fib_zone` 斐波那契区间（收盘确认的摆动枢轴与回撤区）
6. `fibalgo_measured_move` 等幅测量目标区（AB=CD 扩展区与回调）
7. `fibalgo_killzones` ICT 扫单统计（亚洲/伦敦/纽约交易时段与扫单计数）
8. `fibalgo_cause_effect` 威科夫因果计数（点数图式计数与目标价区间）

脚本内文案为中文，英文翻译集中在 `work/lang/en_fibalgo.go`（约 470 条），通过 `kindDisplayName` 与 `fibalgoLabelText`/`fibalgoBoxText` 仅对 FibAlgo 指标做 `lang.T` 本地化，其他内置指标的标签路径保持原样。翻译由 `tools/fibalgo/translate.py` 配合 `tools/fibalgo/zh_CN.json` 对 Pine 字符串字面量可重复应用，便于后续同步上游 FibAlgo 更新。

为运行该套件，字符串函数采用上游 v0.20.8 的实现，保留 Fork 的 `str.substring` 负偏移兼容。Fork 兼容层提供 `time()`/`time_close()` 的 `bars_back` 参数、`chart.is_standard`（`work/pine/compat_builtins.go`），并修正三处引擎语义（均有回归测试）：数值 `for` 循环默认步长为 +1，`end < start` 的空区间不再自动反向执行，SMC 和 FibAlgo 的反向循环显式使用 `by -1`（`work/pine/compile.go`，`TestForLoopEmptyRangeAndExplicitStep`）；`time(timeframe, ..., timezone)` 的时区参数真正生效，`D/W/M` 分桶按显式时区对齐（`work/pine/builtins.go` 的 `periodOfIn`）；`"0000-0000"` 会话按 TradingView 全天会话处理。时区解析增加 `sync.Map` 缓存（`work/pine/timeformat.go`），消除 killzones 每次更新重复 `LoadLocation("America/New_York")` 的系统调用（该指标冷更新约 172ms 降至约 5ms）。`pine.Env` 新增 `ChartTransformed`（`work/pine/run.go`），由 `work/scripts.go` 按图表是否为 Heikin Ashi/砖形注入，供 `chart.is_standard` 使用。指标全量性能测试预算改为随指标数量线性增长（`work/indicator_test.go`），避免新增脚本导致固定阈值误报。

---

## 一、与上游快速对比命令

在仓库根目录对比当前分支与上游基线。核对已发布版本时，将 `fork_version` 换成对应的 Fork 标签。

```sh
upstream_version=v0.20.13
fork_version=HEAD
git merge-base "$upstream_version" "$fork_version"
git diff --name-status "$upstream_version" "$fork_version" -- ':!licenses/' ':!work/go.sum'
git diff --shortstat "$upstream_version" "$fork_version" -- ':!licenses/' ':!work/go.sum'
git diff --name-status --diff-filter=M "$upstream_version" "$fork_version" -- ':!licenses/' ':!work/go.sum'
```

---

## 二、本分支新增功能清单（按功能域）

### 1. Longbridge Hub 三级行情源与美股夜盘（美股 / A 股 / 港股）

- **三级路由与优先级**：美股、A 股、港股的行情、K 线与实时流按严格优先级选择数据源，高优先级健康时自动停用低优先级（尤其是自动关闭内嵌 Hub 实例，避免同一长桥账号占用重复 WebSocket 长连接）：
  1. **本地服务**：环境变量 `OPENBAR_LONGBRIDGE_HUB_URL`（或默认 `http://127.0.0.1:44130`）+ `OPENBAR_LONGBRIDGE_HUB_TOKEN`（或 `~/.config/longbridge-hub/hub.local.env`）。
  2. **手工配置**：`settings.json` 中的 `HubURL` / `HubToken`。
  3. **内嵌 OAuth Longbridge Hub**：应用内集成 `github.com/One-Piecs/longbridge-hub/v2`（当前 `v2.3.7`），无需单独运行外部守护进程。
  4. **回落原源**：不可用或关闭总开关时自动回落现有数据源（Yahoo / 东方财富 / 腾讯）并定期探测恢复。
- **股票盘口深度**：现有「工具 → 盘口深度」侧栏支持长桥 Hub 的美股、港股和沪深 A 股盘口。打开侧栏后读取 `GET /v1/depth`，再订阅 `/v1/stream` 的 `depth`；断线后重新获取快照。买卖档位按实际返回显示，每侧最多十档。单档盘口也绘制深度图，买卖量极不平衡时保留非零挂单占比。明确标注快照、推送及 Hub 已知的延迟权限。切换标的、关闭面板或停用 Hub 时停止原订阅。见 `work/orderbook_longbridge.go`、`work/market/longbridge_depth.go` 和 `work/orderbook_depth_curve.go`。
- **逐笔成交**：股票盘口侧栏上方显示买卖盘，下方同时显示逐笔成交。两个区域独立滚动，拖动分隔条调整高度，比例记入设置。逐笔成交先读取 `GET /v1/trades`，再订阅 `trades` 推送，保留最近最多 50 笔，展示成交时间、价格、成交量、每笔成交额及所显示的笔数。切换标的或图表标签时，两种订阅一起切换并清除旧数据。见 `work/orderbook_stock_panes.go`、`work/orderbook_trades.go`、`work/market/longbridge_trades.go`、`work/tabs.go`。
- **macOS 桌面通知签名**：签名中的应用标识与 `CFBundleIdentifier` 保持一致。Linux 发布构建使用 `rcodesign`，并在打包前校验主程序签名标识；macOS 本机构建使用系统 `codesign`。见 `work/sign-macos.sh`、`tools/ci-build-platforms.sh` 和 `.github/workflows/release.yml`。
- **主界面行情状态提示**：显示主图已应用的长桥、降级供应商或显式选择的 A 股数据源。切换来源时，即使状态文字相同，提示也随之刷新。来源未确认时显示等待状态。见 `work/market_diagnostic.go`、`work/market_status.go` 和 `work/market_source_tooltip_test.go`。
- **iOS 内嵌 OAuth**：iOS 在 `main` 启动阶段优先采用运行环境明确提供的 HOME，再从 TMPDIR 或系统沙盒补足路径，并清理宿主环境里缺少 `=` 的异常条目；设置、OAuth 凭据与缓存因此使用可写目录，Longbridge SDK 也能正常解析环境配置。Longbridge 授权页在应用内窗口打开，经 `127.0.0.1` 回调完成授权，避免切到 Safari 后应用挂起。iOS 不使用 SQLite K 线缓存，普通行情源与 Longbridge ChartFeed 均使用 JSON 持久缓存。见 `work/home_ios.go`、`work/home_other.go`、`work/env.go`、`work/hub_auth_ios.go`、`work/hub_auth_other.go`、`work/kline_sqlite_ios.go`、`work/chart_cache_json.go` 和 `work/settings_view.go`。
- **iOS Google 登录**：iOS/iPadOS 使用系统 `ASWebAuthenticationSession` 打开 Google OAuth 授权页，并通过插件清单链接 `AuthenticationServices`；按登录会话处理回调，兼容等价回调 URI 格式并校验 OAuth state。过期与重复回调不会影响当前登录，明确失败时提示重试。分别提示换令牌和读取账号时的连接中断，读取账号中断自动重试一次。Google 请求在「跟随系统」时使用 iOS 原生网络栈，有手动代理时仍使用 OpenBar 的代理。见 `work/googleauth_ios.go`、`work/googleauth_ios.m`、`work/googleauth_other.go`、`work/iosauth/` 和 `work/sync_google.go`。
- **手机图表价格轴**：价格轴按钮在默认显示模式下可直接触摸，支持切换固定与自动缩放。横屏周期栏随当前图表周期更新。见 `work/view.go`、`work/phone.go`。
- **iOS 覆盖安装持久化**：Longbridge OAuth 凭据存于 `Library/Application Support/OpenBar/longbridge`。SDK 通过相对软链读取，容器路径变化后仍可解析。软链迁移失败时继续使用 SDK 的有效会话。登录和应用进入后台时备份可读取的凭据，启动缺失时恢复。JSON K 线缓存存于同一应用支持目录下的 `cache`，并迁移旧索引和数据。启动诊断记录文件状态及缓存占用。见 `work/ios_storage.go`、`work/ios_longbridge_backup.go`。
- **切换 Hub 开关后全量换源**：确认设置时若 Longbridge Hub 开关发生变化，先停止美股、A 股、港股图表原有的共享行情源，再重新加载所有标签页的相关图表。同周期的多个图表或未显示的标签页不会再沿用旧开关下的数据源。见 `work/hub_route.go`（`dropHubFeeds`）与 `work/hub_toggle_test.go`。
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

### 2. 个股详情、财务分析与长桥资讯流

- **个股详情**：美股、港股和 A 股详情展示关键统计、EPS、股利、年度与季度财务报表、区间表现、季节性及分析师评级，并在数据可用时展示期权和社区信息。优先使用 Hub `/v1/stock-detail`，兼容旧 Hub 的 `/v1/static` 与 `/v1/calc-indexes`。
- **资讯按需加载**：切换至「资讯」后调用 Hub `/v1/news`；行情页可展示缓存资讯摘要。报价变化时仅更新分析师目标价涨跌幅，保留财务页签的点击状态。
- **缓存、刷新与降级提示**：支持 3 分钟本地缓存（`newsFreshTTL`）、手动刷新按钮（`refresh=1`），并在连接旧版 Hub 返回 `404` 时展示友好的升级提示（不中断其余 Hub 行情路由）。
- **语言联动与链接本地化**：自动按界面语言请求资讯。打开外链时将长桥 `.cn` 域名归一为 `.com`，并匹配语言路径。
- **快讯空标题回退与发布时间排序**：针对长桥快讯 `title` 为空、正文位于 `description` 的情况，按 `Title` -> 折叠空白后的 `Description` -> `URL` 顺序展示标题（悬停显示摘要 tooltip），并在加载时按 `PublishedAt` 稳定倒序排列（最新在前，缺失或非正时间戳置后）。
- **详情区布局优化**：详情可滚动，顶部展示行情摘要。
- **关键文件**：`work/longbridge_news.go`、`work/longbridge_news_test.go`、`work/stock_detail.go`、`work/stock_detail_test.go`
- **涉及的上游文件**：`work/app.go`、`work/main.go`、`work/market/longbridge.go`、`work/watchlist.go`、`work/lang/en.go`

### 3. 缠论结构指标、走势预判与冻结交易方案

- **「缠论结构」趋势指标（`chan_pine`）**：
  - 与上游 Pine 指标 `chan` 并存。旧 Fork 配置会一次性迁移到 `chan_pine`。
  - 实现 K 线包含处理、顶底分型、新笔/老笔切换、线段、两级中枢（编号 + ZG/ZD，窄图自动降级仅显编号）及类三买卖候选。
  - 严格只基于已收盘 K 线计算（回放仅消费当前进度内数据），在砖形图等非原始时间轴图表下自动隐藏结构线避免错位。
- **多维度走势预判引擎**：
  - 集成结构多空倾向因子评估（`chan_assessment.go`）、中枢突破检测（`chan_breakout.go`）、Wilder ADX14/DI + ATR14 市场体制识别（`chan_regime.go`）、大周期独立已收盘共振评估（`chan_confluence.go`）、历史同因子样本分布校准（`chan_calibration.go`）及动态方向预判（`chan_forecast.go`）。
  - 针对 `BTCUSDT` / `ETHUSDT` 增加币安现货 1 分钟突破资金流验证（`work/market/spot_flow.go`）。
- **冻结方案快照与持久化**：
  - 按已收盘 K 线生成并冻结预判快照（`chanForecastSnapshot`）及交易计划（`chanPlan`），后续仅由新收盘 K 线推进触发/止损/止盈与归档状态，每个方向保留最近 `20` 条历史记录；若历史 K 线修正或断档则明确标记失效。实盘计划持久化，回放计划在内存中独立计算。
  - 连续回放时，计划按当前进度内的收盘 K 线接续更新，完整历史重算在后台执行（`work/chan_replay_plan.go`）。
- **图表控制、价位标注与独立面板**：
  - 图表右上角提供「价位」标注开关、缠论「预判 | 计划」及「做多 | 做空」快捷切换。
  - 缠论价位面板可独立停靠在右侧或底部，包含总览、结构、跟踪和研究。预判及计划价位锚定生成 K 线，状态标签与右侧价签对齐，空间不足时避让图表控件。与其他 Pine 指标重叠时并排错开，VPVR 按配置宽度绘制。
  - 缠论价位面板与波浪面板可分别移到独立窗口，跟随最近使用的图表窗口及其活动图表。应用重开后恢复独立窗口；放回主窗口或关闭后重新打开时沿用原来的右侧或底部停靠位置。窗口接入见 `work/analysis_window.go` 与 `work/windows.go`。
  - 行情刷新保留图表按钮，缠论及波浪面板在按钮按住期间延后重建控件。
  - WebSocket 断开后，长桥 Hub 权威 K 线仍由 HTTP/权威轮询补偿写入；合并到新鲜且连续的最新 K 线（含当前正在形成的分钟）时，`clearStaleReconnect`（`work/chan_runtime.go`，经 `work/app.go` 的 `addBars` 挂接）清除残留的「重连中」闩锁，恢复 `chanDataFresh` 与缠论预判面板，避免 1m 周期长期误显示「数据待更新 · 历史K线断档」；存在恢复锚点/完整性异常、错误、加载中或最后 K 线陈旧时保持暂停。回归测试：`work/chan_reconnect_recovery_test.go`。
- **新增文件**：
  - 核心实现（13 个）：`work/chan_assessment.go`、`work/chan_breakout.go`、`work/chan_calibration.go`、`work/chan_confluence.go`、`work/chan_detail_view.go`、`work/chan_draw.go`、`work/chan_forecast.go`、`work/chan_forecast_snapshot.go`、`work/chan_plan.go`、`work/chan_plan_draw.go`、`work/chan_plan_store.go`、`work/chan_regime.go`、`work/chan_structure.go`
  - 资金流辅模块（2 个）：`work/market/spot_flow.go`、`work/market/spot_flow_test.go`
  - 缠论专项测试（8 个）：`work/chan_assessment_test.go`、`work/chan_charttypes_test.go`、`work/chan_confluence_test.go`、`work/chan_forecast_snapshot_test.go`、`work/chan_forecast_test.go`、`work/chan_plan_test.go`、`work/chan_structure_test.go`、`work/chan_vpvr_layout_test.go`
- **涉及的上游文件**：`work/app.go`、`work/cell.go`、`work/indicator.go`、`work/pane.go`、`work/view.go`、`work/vpvr.go`、`work/watchlist.go`、`work/replay_trade.go`、`work/lang/en.go`

### 4. 波浪工作台与 Longbridge 模拟盘

- **波浪工作台**：Wave / AutoFib 结构分析提供独立停靠面板，涵盖总览、结构、推演和跟踪，并展示历史覆盖与受限状态。主要入口为 `work/wave_dock.go` 和 `work/wave_workspace_view.go`。
- **Longbridge 模拟盘**：通过交易所 API 接入美股、港股、A 股的手工交易及 Pine 做多策略。支持独立 OAuth 和 API Key 登录，模拟盘模式拦截 `us_` 美区账户凭据。行情 Hub 和交易账户分别配置。主要入口为 `work/longbridge_trading.go` 和 `work/trading/longbridge.go`。

### 5. 触控板双指捏合缩放（主图与日内分时弹窗）

- **主图表与价格轴**：上游已支持随指针捏合缩放。Fork 兼容主图手动价格轴、副图及回放选点边界（`work/view.go`）。
- **日线日内分时弹窗**：`intradayPinch` 累计捏合量，按步调整展示天数（`work/intraday.go`）。

### 6. 跨平台体验与局部稳定性补丁（上游若已修复可收敛）

- **双均线金叉、死叉告警**：添加双均线交叉策略后，可分别选择金叉、死叉作为告警条件，支持仅一次或每次触发。只在 K 线收盘确认后触发，保留原有条件顺序与自定义消息。见 `work/indicators/strat_ma_cross.pine`、`work/alerts_target_message.go` 和 `work/ema_cross_alert_test.go`。
- **均线交易系统 V1.0**：统一指标、告警与回测策略，支持五种均线预设、自定义周期、趋势启动和回踩信号，以及策略仓位和 ATR 保护。同图显示候选信号与模拟成交，状态面板支持切换行情状态及回测统计并可调整位置；旧回测实例保留兼容。见 `work/indicators/ma_system.pine` 和 `work/indicators/strat_ma_system.pine`。
- **主力真吸货 ACCUM PRO OB 1.0.4**：内置量价特征指标与回测脚本，包含评分、多周期过滤、信号和脚本告警。见 `work/indicators/accum_pro.pine`。
- **高低点标签避让稳定性**：左上角指标图例尺寸变化时，高低点价格标签在动态层重新定位，避免 `45.65` 等标签在缓存图层与图例避让之间闪烁（`work/draw.go`、`work/indicator_view.go`、`work/highlow_test.go`）。
- **窄屏工具栏与回放控制栏紧凑适配**：调小顶部对比按钮边距与窄屏回放控件字号/内边距，适配 Linux/英文界面下 960px 宽度的显示边界（`work/topbar.go`、`work/replay.go`、`work/replay_steps.go`、`work/replay_trade.go`）。
- **标签移动到新窗口**：主窗口按图表实例更新，在后继标签复用原索引和布局时也会卸载旧图表，避免跨窗口重复挂载。嵌套切换期间收到的窗口焦点会在结束时同步到前台窗口，分离窗口的首次周期点击不会落到原窗口。见 `work/view.go`、`work/windows.go` 和 `work/tab_window_ownership_test.go`、`work/windows_test.go`。
- **应用生命周期与外链**：在 `main.go` 注册 `mygo.App.OnQuit(func() { a.close() })` 优雅关闭 Hub 资源，并注入 `mygo.Shell.OpenExternal`（`work/main.go`）。

### 7. Fork 发布流水线、更新源与第三方许可证

- **独立发布标识与更新通道**：`work/mygo.json` 切换到 `One-Piecs/OpenBar` 仓库、独立 Ed25519 更新公钥、`CHANGELOG.fork.md` 更新日志，以及四段版本号 `<upstream>.<YYYYMMDDHHMM>`；`work/update.go` 中的「关于 / Release 页面」指向 fork 仓库。
- **自动化发布脚本与 CI**：
  - GitHub Release 标题与对应 tag 完全一致。
  - Fork 正式版统一从 `release/fork` 打版本标签并发布。功能和修复先汇入该分支，`main` 用于同步上游。
  - `tools/release.sh` 在发版预检和打标签前校验当前分支，生成四段版本号并同步推送分支和标签。开发分支可用 `--build-only` 生成本地产物。`tools/release.go` 的发布命令仅用于上游流程。
  - `.github/workflows/release.yml` 校验手动发布分支和标签的提交归属，并构建签名 macOS（`darwin/arm64`、`darwin/amd64`）及 Windows（`windows/amd64`）产物、校验更新清单。
- **第三方许可证收集**：`tools/licenses.go` 对缺失独立许可证文件的 `github.com/longbridge/*` 子模块复用 `openapi-go` 许可证，并同步 `licenses/` 打包资源。
- **文档同步**：`README.md` 与 `README.zh-CN.md` 补充 Longbridge Hub、美股夜盘与缠论结构说明；`.github/PULL_REQUEST_TEMPLATE.md` 仅 1 处行尾空白差异。

### 8. 双语国际化同步

- 新增 Fork 词条优先放入 `work/lang/en_<feature>.go`，合并时复用上游已有词条。执行 `go test ./lang` 和 `TestEnglishShowsNoChinese` 验证。

### 9. FibAlgo 指标套件与 Pine v6 兼容补齐

- **8 个内置指标 + 独立分类**：事件统计、风险收益护栏、PDH/PDL/PWH/PWL 记录、威科夫九项测试、斐波那契区间、等幅测量、ICT 时段扫单、威科夫因果计数；脚本与公共库为新增独立文件（`work/indicators/fibalgo_*.pine`、`work/indicators/lib/`），分类注册与本地化集中在 `work/fibalgo.go`、`work/lang/en_fibalgo.go`，翻译可由 `tools/fibalgo/translate.py` 重复生成。
- **最小挂接上游文件**：`work/scripts.go`（`shippedScripts` 追加 8 行 + 搜索别名 + 注入 `ChartTransformed`）、`work/script_draw.go`（图元文本本地化路由一行）、`work/indicator_view.go`/`alerts.go`/`strategy_view.go`/`workspace.go`/`objtree.go`/`hidden_pane.go`（指标显示名统一走 `kindDisplayName`）、`work/ma_system_translation.go`（FibAlgo 表格文本走 `lang.T`）。
- **Pine 引擎修复**：数值 `for` 空区间语义、`time()` 时区参数与按显式时区分桶、`"0000-0000"` 全天会话、时区解析缓存、`Env.ChartTransformed`；新增兼容函数独立放在 `work/pine/compat_builtins.go`，不改动上游函数表主体。详见基线叙述与 `docs/pine-compatibility.md`（由 `work/pine/compat_doc_test.go` 校验）。

---

## 三、修改的上游文件与合并冲突对照表

下表列出重点合并接入点。完整的上游文件差异可用第一节中的 `--diff-filter=M` 命令查询。

### A. 永久 Fork 独立配置（合并时一律保留本分支定义）

| 文件 | 改动内容与作用 | 合并上游处理建议 |
| :--- | :--- | :--- |
| `work/mygo.json` | `One-Piecs/OpenBar` 更新仓库、公钥、四段版本号、`../CHANGELOG.fork.md` | 保留 Fork 的 `updates`、四段版本号和 macOS 的 `signCommand` |
| `work/update.go` | GitHub 主页与 Release 页 URL 改为 `One-Piecs/OpenBar` | 保留 Fork URL；合并上游更新器逻辑改动 |
| `.github/workflows/release.yml`、`tools/release.sh`、`tools/release.go` | Fork 发布分支校验、签名构建与清单校验 | 保留 `release/fork` 发布约束并同步上游构建依赖 |
| `tools/licenses.go` | `github.com/longbridge/*` 许可证回退查找逻辑 | 保留补丁并确认每次改 `work/go.mod` 后重跑 `go run tools/licenses.go` |
| `work/go.mod` / `work/go.sum` | 引入 `github.com/One-Piecs/longbridge-hub/v2 v2.3.7` 及长桥 SDK/依赖 | 合并上游新依赖后执行 `go mod tidy` 与 `go run tools/licenses.go` |
| `licenses/README.txt` | 第三方许可证汇总清单 | 无需手改，由 `go run tools/licenses.go` 重新生成 |
| `README.md` / `README.zh-CN.md` | 补充 Longbridge Hub 数据源、夜盘与缠论说明 | 吸收上游新特性文档段落，保留 Fork 功能段落 |
| `.github/PULL_REQUEST_TEMPLATE.md` | 仅移除 `- ` 末尾 1 个空格 | 若合并冲突直接采用上游即可 |

### B. 核心功能挂接点（合并上游时需小心合并并重点回归）

| 文件 | 归属功能域 | 改动摘要 |
| :--- | :--- | :--- |
| `work/alerts.go` | Hub/行情与告警 | 趋势线警报兼容 Fork 收盘确认逻辑；自动包含当前活跃图表标的。即时刷新告警方向、频率，并在切换策略条件时保留自定义消息。多条件警报的每个指标使用独立序列，Wave 脚本仍注入 Full 环境 |
| `work/indicators/strat_ma_cross.pine` | 双均线交叉告警 | 保留金叉、死叉条件的顺序与收盘确认 |
| `work/orderbook.go`、`work/market/depth.go`、`work/settings.go`、`work/tabs.go` | 长桥股票盘口 | 复用盘口绘制和累计量计算，保存上下分栏比例，与当前图表及图表标签切换同步 |
| `work/market_feed.go` | Hub + K线 | 保留来源隔离与权威数据路径；普通行情兼容上游部分历史数据及重连补数 |
| `work/app.go` | Hub + 资讯 + 缠论 | Hub 配置同步、数据源路由优先、关闭清理、`news` 状态、实时扩展行情同步、图元联动 |
| `work/bundle.go` | Hub | 配置同步隔离（`machineOwn` 排除 Hub 字段）、替换前取消 Hub 检测/OAuth |
| `work/cell.go` | 缠论 | 图表单元状态（`chanShort`、`chanShowPlan`、`chanForecastPick`/`Gen`） |
| `work/charttypes.go` | Hub/夜盘 | `heikinAshiBars`、`renkoBars` 保留 `Session` 字段 |
| `work/dayopen.go` | Hub/基准 | `change` 增加 `q.Open > 0 && q.Last > 0` 有效判断 |
| `work/draw.go` | Hub/夜盘 | 支持指标在 K 线上下分层，并保留实时预览时间映射；启用显式 `Session` 分段时调用 `drawSessionBands`。上游副图最大化时跳过主图绘制，保留权威与临时行情的分离及动态高低点标签 |
| `work/extended.go` | Hub/夜盘 | 新增 `SessionOvernight` 夜盘颜色/文案，扩展时段优先走 `feedOf` |
| `work/indicator.go` | 缠论 | 注册 Fork 指标 `chan_pine`，`series` 按需挂载结构、预判、计划及校准缓存 |
| `work/lang/en.go` | 双语 | 全量新增功能的英文翻译词条 |
| `work/main.go` | Hub + 资讯 | 注册 `OnQuit` 关闭资源，注入 `openExternal` |
| `work/market/binance.go` | Hub/夜盘 | `Ticker` 增加可选 `Ext` / `ExtKnown` 实时扩展时段报价字段 |
| `work/market/exchange.go` | Hub/夜盘 | `joinBar` 合柱时处理跨时段 `Session` |
| `work/market/market.go` | Hub/夜盘 | `Bar` 结构体增加 `Session` 字段 |
| `work/market/yahoo.go` | Hub/夜盘 | 导出 `SessionOvernight`、美股 23/5 时间辅助函数并在 `groupBars` 复用 `joinBar` |
| `work/pane.go`、`work/chan_chart_controls.go`、`work/chan_plan_draw.go` | 主图与缠论 | 绘图使用 `chartSeriesFor` 保留 Fork 行情预览，使用 `indShown` 统一处理上游周期可见性与缠论标注、避让 |
| `work/settings.go` | Hub/夜盘 | `StocksETH` 默认 `true`；新增 `HubOff`/`URL`/`Token`/`EmbeddedOff`/`Region` |
| `work/settings_view.go` | Hub | 「设置 › 数据源」Hub 配置项、OAuth 授权按钮与账户权限卡片；`closeSettings` 在 Hub 开关变化时调用 `dropHubFeeds` 并重载所有标签页的相关图表 |
| `work/view.go` | 缠论 + 捏合 + 基准 | 接入缠论图表按钮、独立分析面板及捏合处理；主窗口图表区按首个图表实例识别标签变更 |
| `work/vpvr.go` | 缠论 | 保留可见 K 线取样和柱宽上限，复用上游固定范围成交量分布的绘制逻辑 |
| `work/watchlist.go` | 资讯 + 缠论 | 详情滚动区域及行情、资讯页签，接入独立个股详情内容 |
| `work/wave/calendar.go` | Hub/夜盘 + 波浪 | 美股 23/5（`2026-12-06` 起 `20:00–21:00 ET` 休市、`21:00–04:00 ET` 夜盘）日历收盘与未来时段适配 |
| `work/scripts.go`、`work/script_draw.go`、`work/indicator_view.go`、`work/alerts.go`、`work/strategy_view.go`、`work/workspace.go`、`work/objtree.go`、`work/hidden_pane.go`、`work/ma_system_translation.go` | FibAlgo 套件 | `shippedScripts` 追加 8 个 FibAlgo 条目与 `ChartTransformed` 注入；显示名/图元文本经 `kindDisplayName` 与 `fibalgo*Text` 路由（仅 `fibalgo_` 前缀生效，其他指标原样返回）。合并上游相邻改动时保留这些小钩子 |
| `work/pine/compile.go`、`work/pine/builtins.go`、`work/pine/run.go`、`work/pine/timeformat.go` | FibAlgo + Pine 兼容 | `for` 循环步长语义、`time()` 时区与 `periodOfIn` 分桶、`Env.ChartTransformed`、时区 `sync.Map` 缓存；`bars_back` 和 `chart.is_standard` 集中在 `work/pine/compat_builtins.go`，字符串函数使用上游注册并保留负下标兼容 |

### C. 可随上游修复收敛的局部补丁与配套测试

- **局部体验与稳定性补丁示例**：
  - `work/paper.go`（满仓反向平仓按 `Pos.Qty` 下单）
  - `work/replay.go` / `work/replay_steps.go` / `work/replay_trade.go` / `work/paper_chart.go`（窄屏间距 + 步进保留 `Session` + 缠论价位避让多仓位模拟标牌 `paperOverlayRegions`）
  - `work/topbar.go`（对比按钮紧凑边距）
  - `work/intraday.go`（日内弹窗双指捏合缩放天数）
- **配套回归测试示例**：
  - `work/agent_api_test.go`、`work/custom_test.go`、`work/extended_test.go`、`work/indicator_view_test.go`、`work/intraday_test.go`、`work/listed_app_test.go`、`work/market/yahoo_test.go`、`work/pane_test.go`、`work/paper_test.go`、`work/replay_steps_test.go`、`work/search_test.go`、`work/settings_test.go`、`work/toolbar_test.go`、`work/view_test.go`、`work/watchlist_test.go`、`work/yahoo_test.go`

---

## 四、后续维护与同步上游操作规范

1. **下游 Fork 新增、调整或移除功能时**：
   - 优先将独立逻辑放进新增的 `work/*_...go` / `work/market/*_...go` 文件，减少对上游共有文件的侵入。
   - 在同一个变更中更新「二、本分支新增功能清单」的功能行为和关键文件。上游接入点发生变化时，同步维护第三节的合并冲突说明。
   - 在 [CHANGELOG.fork.md](CHANGELOG.fork.md) 的 `## 未发布` 小节描述新功能交付时的行为。已发布功能的用户可见修复单独记录。
2. **从 `upstream/main` 同步合并后**：
   - 先以本次合并的上游标签为基线核对文件差异；对「C 类可收敛补丁」确认上游是否已合并解决，避免重复补丁或回归。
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

## 历史冻结记录

### 2026-12-10 CHAN/WAVE 架构冻结补充

该次冻结的发布线为 `release/upstream-v017`，上游共同祖先为 `892bbe062c1274bc5d735a041c7a58cdbb030ace`（v0.17.0）。本次冻结候选 `a2ff018` 已通过自动化及用户实机验收；内嵌 Hub 为 v2.3.6。

- 新增独立 `work/chanlun/`、`work/analysis/`、`work/confluence/`，保留 `work/wave/`、`work/pine/`、`work/market/` 原有算法源码。
- CHAN 状态按需分配，统一结构及交易计划类型，统一 Replay 代际；图表绘制、配置、持久化、行情时钟与异步调度仍由应用层适配。
- 以后合并上游时优先保持这些包的单向依赖和现有轻量接入点；通过 `TestEngineImportBoundaries`、现有行情/WAVE/Pine 门禁和重构基准验证。
- 具体变更、性能实测、人工验收与局限见 [CHAN/WAVE 冻结验收](docs/chan-wave-refactor-acceptance.md)。

### 2026-12-10 CHAN 功能冻结与发布前核验

冻结源码 `500e6233f1c243da3ea2ce9d4a99c4ffdc687a68`，正式发布基线 `f007a136`（v0.17.0.202612102050），21个提交，74个文件，+3817/-120（包含测试、工具、翻译及文档）。本次冻结的上游共同祖先仍为 `892bbe0`；核验时上游 main 已前进至 `cb0160d`（13个新增提交），不纳入已验收版本。

- CHAN 新增功能集中于 `work/chan*`、`work/chanlun/`；独立停靠由 `work/analysis_dock.go` 与既有 CHAN/WAVE 面板适配。工具菜单复用原有开关，未增加通用菜单框架。
- 原有通用接入文件 app.go、view.go、layout.go、settings.go、analysis_replay.go、topbar.go 合计 +22/-10。market_chan.go +3/-3 是分析适配；`work/market/`、`work/wave/`、`work/pine/`、Go 依赖清单无变化。
- 后续上游同步应单独评估 app.go、view.go、settings.go、lang/en.go 等重合文件以及 Bitget、新交易界面及指标拖拽对冻结行为的影响；不得把本次实机通过直接继承给未验收的上游合并。
- 兼容与数据限制、Linux 微基准、实机确认范围、发布门禁见 [CHAN 功能冻结验收](docs/chan-signals-acceptance.md)。
