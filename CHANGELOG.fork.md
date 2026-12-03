# 分支更新记录（Fork 独立变更）

本文件专门记录当前 fork 仓库（相对上游 `margbug01/OpenBar`）的独立功能改动；上游的 [CHANGELOG.md](CHANGELOG.md) 保持与上游仓库一致，便于后续同步合并。

## 0.12.11.202612040016 (基于上游 v0.12.11)

- **同步上游 main 至 v0.12.11**：合并 Pine 自定义类型与方法、`linefill` 通道填充、Command / Ctrl 临时切换磁吸，以及 Windows 更新附带文件自动隐藏；保留本 Fork 的 Longbridge Hub 三层行情路由、内嵌 OAuth、缠论结构与计划持久化、触控板缩放和独立发布配置。下次发布按 `0.12.11.<YYYYMMDDHHMM>` 生成版本号。

## 0.12.0.202612032357 (基于上游 v0.12.0)

- **内置 OAuth 认证的 Longbridge Hub 网关**：直接集成 `github.com/One-Piecs/longbridge-hub/v2/hub`，无需部署外部 `longbridge-hub` 服务即可在应用内通过 Longbridge OAuth 2.0 登录拉取美股/港股/A 股行情，并在「设置 › 数据源」支持启用开关、区域节点选择与一键登录/退出。连接严格遵循三层优先级：**本地服务 > 手工配置服务地址和令牌 > OAuth 登录内嵌服务**（均不可用或关闭总开关时继续回落 Yahoo / 东方财富 / 腾讯）；当高优先级服务生效时自动关闭内嵌实例以避免重复占用长桥连接

## 0.12.0.202612032240 (基于上游 v0.12.0)

- **图表支持触控板双指缩放**：在 K 线主图区域（围绕指针位置缩放时间轴与 K 线间距，并同步时间轴联动）、主图与附图价格坐标轴（围绕指针垂直缩放价格区间）以及分时图弹窗（双指张合增减展示天数）接入触控板捏合缩放手势（`ui.InputZoom`）
- **GitHub Actions 发布流水线切换至 Linux Runner（`ubuntu-latest`）并保留本地构建发布**：避免 `macos-latest` arm64 runner 资源紧张导致的长时间排队，云端在 `ubuntu-latest` 上直接交叉构建 `darwin/arm64` 与 `windows/amd64` 双平台产物及 Ed25519 更新清单与增量包（macOS 压缩发布包调整为 `OpenBar-v<版本>-macos-arm64.zip`，保留 `.tar.gz`、`install.sh` 与应用内自动更新）；同时新增纯本地打包脚本 [tools/build-local.sh](tools/build-local.sh)，并在 [tools/release.sh](tools/release.sh) 中保留 `--local` / `--build-only` / `--publish` 本地构建与发版方式（macOS 本机运行可生成原生 `.dmg`）

## 0.12.0.202612032142 (基于上游 v0.12.0)

- **数据源面板支持查询 Longbridge Hub 支持行情**：在「设置 › 数据源」接入 `/v1/meta` 查询，进入面板或点击「测试并查询行情」后展示当前已支持的市场级别（美股 / 美股夜盘 / 港股 / A 股 / 新加坡等）以及已开通行情包、描述与有效期

## 0.12.0.202612032118 (基于上游 v0.12.0)

- **数据源面板支持 Longbridge Hub 说明与配置**：在「设置 › 数据源」新增 Longbridge Hub 说明，支持手动开关「优先使用 Longbridge Hub」、配置服务地址与访问令牌、并一键测试连接；配置持久化在 `settings.json` 中并优先于环境变量和本地 env 文件，确认修改后自动重连受影响的美股/A 股/港股图表与自选行情

## 0.12.0.202612032055 (基于上游 v0.12.0)

- **GitHub Actions 云端发布流水线**：新增 [.github/workflows/release.yml](.github/workflows/release.yml)，推送 `v*.*.*.*` 标签后自动在云端运行 `go test ./...`、构建并签名 macOS（`darwin/arm64`）与 Windows（`windows/amd64`）双平台产物及更新清单并发布 GitHub Release；本地 [tools/release.sh](tools/release.sh) 改为仅计算时间戳版本号、更新记录并打标签推送，不再本地编包

## 0.12.0.202612032013 (基于上游 v0.12.0)

- **本地 Longbridge Hub 行情源**：美股、A 股与港股的报价、K 线和实时订阅优先使用本机 `127.0.0.1:44130` 的 Longbridge Hub，失败自动回落现有数据源（美股回落 Yahoo Finance，A 股与港股回落东方财富 / 腾讯）并定期重试；默认从 `~/.config/longbridge-hub/hub.local.env` 或 `hub.env` 读取认证令牌，支持通过 `OPENBAR_LONGBRIDGE_HUB_URL` 与 `OPENBAR_LONGBRIDGE_HUB_TOKEN` 覆盖，盘口/搜索与价格精度继续复用现有源
- **缠论结构指标与美股分时段背景**：新增「缠论结构」主图指标（支持新笔 / 老笔切换），绘制分型、笔、线段、笔中枢、线段中枢与类三买卖候选，中枢标注编号及上沿 ZG / 下沿 ZD（空间不足时仅显示编号），虚线表示仍在发展中的结构；美股日内图依据 Longbridge Hub 时段标记自动渲染盘前淡蓝、盘中图表底色、盘后淡金、夜盘淡紫背景（适配亮色与暗色主题）
- **缠论后续走势预判与多空交易计划**：拆分为两条独立计算路径。后续走势预判基于已收盘结构与实时价格计算入场区间、止损、两档止盈及 Wilder ADX14 / ATR14 市场状态（中性态仅显示参考支撑与阻力）；多空交易计划支持未触发 / 已触发 / 已失效 / 目标已到状态推进、滚动窗口恢复及跨应用重启持久化（保存在 `settings.json` 同目录的 `chan_plans.json` 中，按 `标的|周期|新旧笔|ETH/RTH` 分键，保留最近最多 64 根含 `Session` 的已收盘 K 线做重叠校验，发生历史修正或检查点滑出窗口自动重算，K 线回放完全隔离，支持 128 条 LRU 淘汰与 `.tmp` 原子写盘）
- **图表交互开关与右侧详情卡片化**：图表右上角与右侧商品详情面板支持切换「预判 / 计划」和「做多 / 做空」，新增主图价位标注开关（「价位」按钮及指标设置「显示预判价位」），切换栏自动避让常用工具栏；右侧商品详情重构为卡片布局，补充多空结构倾向、四项因子分值、最近线段中枢、历史相似样本结果与综合判断（MACD、相对成交量含美/A/港/韩/日股 `TSE:` 日内同槽位对比、加密货币更大周期及币安 `BTCUSDT`/`ETHUSDT` 现货中枢突破主动买卖占比），并放宽详情面板顶部拖拽高度上限（不再限制为 320px）
