# OpenBar 艾略特波浪分析引擎 使用指南 / User Guide

## 1. 快速上手 / Quick Start

1. 在 OpenBar 图表顶部点击 **指标 (Indicators)**，搜索 `Elliott Wave` / `波浪` (`EW`) 或 `Auto Fibonacci` / `自动斐波那契` (`AutoFib`) 并添加到图表。
   Click **Indicators**, search for `Elliott Wave` (`EW`) or `Auto Fibonacci` (`AutoFib`), and add to the chart.
2. 主图自动绘制高一级别虚线主浪骨架、当前周期实线子浪、`1-5`/`A-B-C` 浪标、未确认摆动点、波浪防守虚线、自动斐波那契黄金分割区（0.382–0.618）及未来时间轴上的三条条件推演路径（S1/S2/S3）。
3. 右侧面板自动显示多周期串联卡片（`3M -> 1M -> 1W -> 1D -> 4H -> 1H`），支持一键切换灵敏度与检查各周期结构状态。

## 2. 灵敏度预设与参数 / Sensitivity Presets & Settings

| 预设 / Preset | ATR 倍数范围 (`3M..1H`) | 最小拐点间隔 `MinGap` | 适用场景 / Best For |
| :--- | :--- | ---: | :--- |
| **精细 (`Fine`)** | `1.2 .. 1.6` | `1` | 捕捉较早转折与短线子浪结构 / Early pivots & responsive subwaves |
| **标准 (`Standard`)** | `1.4 .. 2.0` | `2` | WaveDesk 默认参数，平衡抗噪与及时性 / Default balanced WaveDesk behavior |
| **宏观 (`Macro`)** | `1.8 .. 2.5` | `2` | 过滤震荡毛刺，专注大级别主波段 / Noise-filtered major swings |
| **自定义 (`Custom`)** | 独立持久化 `settings.json` | 可调 `1..20` | 自定义 ATR 周期、单周期系数与比例 / Custom per-degree factors & ratios |

- **允许 ETF 重叠容差 (`Allow ETF overlap tolerance`)**：默认关闭；开启后仅针对 ETF 允许第 4 浪最多 `3%` 回踩第 1 浪区间，并明确标注为非标准规则扩展。
- **图层开关**：可在指标设置面板中独立控制大一级主浪、当前子浪、未确认拐点、斐波那契、条件走势与防守线显隐及线宽/透明度；右侧方案卡片支持单独隐藏/显示 S1/S2/S3 虚线。

## 3. 历史回放、预判快照与缠波共振 / Replay, Snapshots & Confluence

- **严格零未来函数回放**：进入 OpenBar K 线回放模式或逐步推进时，波浪引擎仅使用截至当前回放根的已收盘历史（子 K 线逐步回放时会屏蔽未走完的当根形成中 K 线）。回放生成的快照完全隔离于内存，绝不污染实盘 `wave_snapshots.json` 持久化存储；回退或退出回放会自动清理并重置。
- **波浪快照 (`Wave Snapshot`)**：冻结记录结构版本 `AlgoVer`、参数哈希 `ConfigHash`、数据修订哈希 `DataRev`、目标推进进度、结构防守突破与历史修正状态（`active` / `target_hit` / `invalidated` / `revised` / `superseded`）。
- **缠论 + 波浪结构共振 (`Chan-Wave Confluence`)**：同时开启 `Chan` 与 `EW` 指标时，右侧面板自动展示基于 10 项只读因果证据的独立结构共振评分（`-100..+100`）与 6 级结论（强烈/温和多空共振、中性观望、结构冲突）。两套理论核心识别完全解耦、互不修改对方结构或交易计划。

## 4. Pine Script 扩展接口 / Pine Script `wave.*`

可在 OpenBar Pine v5/v6 脚本中直接调用 `wave.ready()`、`wave.direction()`、`wave.phase()`、`wave.confirmed()`、`wave.invalidation()`、`wave.target(n)`、`wave.fib(ratio)` 与 `wave.parent_direction()`。详见 [PINE_EXTENSIONS.md](./PINE_EXTENSIONS.md) 与 [examples/](./examples/)。
