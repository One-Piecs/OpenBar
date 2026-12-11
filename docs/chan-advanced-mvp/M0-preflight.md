# M0 — 基线与阻塞记录（2026-12-11）

状态：**PENDING / BLOCKED_INPUT**。此记录不是冻结设计包，也不是 M0 完成证明。禁止开始 M1。

## 固定源码

| 对象 | 固定 SHA | 实际核验 |
|---|---|---|
| OpenBar | `d88d74942de5704be2d5eee567616aea5dd2547e` | release/upstream-v017 与 tag v0.17.0.202612111114 均指向此 SHA |
| feat/chan-advanced-mvp | `d88d74942de5704be2d5eee567616aea5dd2547e` | 原不存在；新建并核验起点；本次仅增加审计文件及分支 CI |
| chan.py (Vespa314/chan.py) | `7d123abd085e00a2949667d5fe6abfe4f6c934d7` | GitHub commit API 成功 |
| trend-workbench (One-Piecs/trend-workbench) | `6c2bcd9d9c6e904dd78e844f3e424880381f78c4` | GitHub commit API 成功 |

OpenBar 根 AGENTS.md 已读取（Go/MyGo、work 模块、双语、离线、工作区卫生等）。本次环境没有用户本地工作区；远端新分支未覆盖任何提交。容器 `git -C /mnt/data status --porcelain` 返回 not a git repository；`git ls-remote https://github.com/One-Piecs/OpenBar.git` 返回 Could not resolve host: github.com，exit 128。Go 本地 1.23.2，冻结 work/go.mod 要求 1.27.3；Node 本地 22.16.0，现有 CI 固定 24。未声称本地清洁或已运行 Go 测试。

## 缺失的强制输入

此前讨论的 `openbar-chan-advanced-mvp-v1.0.zip` 不在当前会话文件清单或挂载目录；按标题及内容搜索可访问项目/Library 未返回该包，基线完整递归 tree（799 项、truncated=false）没有对应设计目录。不能用仓库根 AGENTS.md 或 Elliott Wave 文档代替此实施包。缺 AGENTS.md（包内）、DESIGN.md、ALGORITHM_SPEC.md、DATA_SEMANTICS.md、REFERENCE_PARITY.md、REFERENCE_CONFIG.json、COMPATIBILITY.md、UI_SPEC.md、TASKS.md、ACCEPTANCE.md、BENCHMARK.md、MIGRATION.md。需要用户将原 ZIP 重新附于当前任务；实际 task IDs、G0–G9 定义及 frozen effective profile 均不可推断。无可验证 captured CHAN fixture；现有 SOXS 错误响应不是 CHAN 闭合输入。仓库要求 pstack，当前无可核验安装内容，不宣称执行了该 skill。

## 实际代码初步审查（尚非完整消费者审计）

- work/chanlun/structure.go：Point/Pivot/Leg/Zone/Chart；Leg.Known/Confirmed 已存在。Fractals→Pens→Segments→Zones→Analyze；confirmedLegRuns 与 connectedLegs 约束连续确认笔。不能直接把 Leg.To.Index 当 ConfirmedAt。
- work/chan_structure.go：应用层类型别名及 analyzeChan 委托。work/chan_state.go:99–104 的 updateChanStructure 写入 s.structure、s.divergenceSignals、s.bias；这些 Legacy 写路径不可由 Advanced 覆盖。
- work/chan_runtime.go：syncChanSeries 以既有快照、cell generation、取消上下文、asOf、source/session 和预测缓存组织分析；现有 calibration、higher、forecast、plan 必须保持独立语义。
- work/market_chan.go:23–36,68–82：chanClosedInput、vendor closed prefix 与现有15秒 close grace。work/chan_linked_periods.go:41–87：cutoff、已闭合过滤、hash/old 缓存；不是天然同源/因果证明。
- work/chan_workspace_view.go:9–28：per-cell 四页 navigation；work/chan_state.go:71–74 保存页面。
- tools/chan_reference_compare.mjs：实际 import 固定 trend-workbench chan.ts/center-layers.ts；20 baseline（两种笔模式），有界 witness 搜索，第四参数可提供 1..20 个 captured。work/chanlun/reference_latest_test.go：未设置 CHAN_REFERENCE_FIXTURE 时 Skip；校验20 baseline、方向分数、分型/笔/段/中枢及所有传入样本。现有 CI 需要将此新分支加入四个 reference 条件及 push/平台条件。禁止把无 captured 输入的成功结果当 captured PASS。
- chan.py ChanConfig.py: CChanConfig() 显式覆盖 CBiConfig 默认 bi_fx_check=half/gap_as_kl=true 为 strict/false。实际默认 bi_algo=normal、bi_strict=true、zs_algo=normal、zs_combine=true、zs_combine_mode=zs、one_bi_zs=false、seg_algo=chan、left_seg_method=peak；笔 BSP 默认 divergence_rate=inf、macd_algo=peak、bs_type=1,1p,2,2s,3a,3b、max_bs2_rate=0.9999，且 seg BSP 另覆写 slope 与 bsp1_only_multibi_zs=false。上述是源码默认值，不是冻结 REFERENCE_CONFIG。Math/MACD.py 实际 histogram 为 2*(DIF-DEA)，初始 EMA 使用第一根 close。ZS/ZSList.py 有 normal/over_seg/auto 及 combine；BuySellPoint/BSPointList.py 区分 T1/T1P/T2/T2S/T3A/T3B。尚未完成全部算法差分或实际对象验证，不能写 Advanced 实现。

## 本次 M0 安全部分及复现

- 仅新增开发期审计工具、此记录与 CI 分支白名单及 evidence steps；不改任何生产 Go、版本、tag、正式分支、签名链。保留既有 Linux core/race、Windows 全量、cross-compile、Legacy reference 和 Wave gate。当前不将分支加入 preview 构建条件，M4 才申请候选。
- 使用 pinned checkout 后执行（CI Node 24、Go 1.27.3）：

```sh
node --experimental-strip-types tools/chan_reference_compare.mjs .chan-reference /tmp/chan-reference.json
(cd work && CHAN_REFERENCE_FIXTURE=/tmp/chan-reference.json go test -v -count=1 -run '^TestChanLatestReferenceParity$' ./chanlun)
python3 tools/chan_advanced_default_profile.py .chan-python-reference
```

新增默认参数快照工具只允许固定 SHA 且 tracked checkout 无修改；不执行用户提供的任意配置，也不假装验证了冻结 profile。CI 生成 fixture、分类计数/名称/根数 manifest、默认配置、源码 SHA、消费者 grep 与 SHA256SUMS；输出仍需读取并核验。该工具不是 Advanced Python reference fixture 生成器。对账、profile 实际运行、完整消费者检查、正式 task IDs、所有 G 门禁、M1–M4、性能样本、候选包与实机验收当前均 PENDING。不得将此前 release 或其他 CI 的成功替代本阶段运行结果。

## 下一步

取得原始设计包后，逐文件读取并记录 SHA256、实际任务 ID 与门禁；按精确 REFERENCE_CONFIG 实例化 CChanConfig 并核对 effective profile；读取全消费者与两参考实际实现，构建冻结支持域的 Python oracle/fixture manifest，跑20 baseline + 全 witness/captured、核验所有 M0 条件后方可进入 M1。不得把本次部分审计称作完整 M0。
