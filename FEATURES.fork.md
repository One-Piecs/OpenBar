# OpenBar + Longbridge 独立差异基线

- 上游：margbug01/OpenBar v0.18.0 / afabee73b60787915746eddb77e7ee5f14c2eb95。
- 来源：One-Piecs/OpenBar v0.17.0.202612111114 / d88d74942de5704be2d5eee567616aea5dd2547e。
- 工作分支：refactor/longbridge-only-v0171；独立维护分支：longbridge。
- 内嵌 Hub：github.com/One-Piecs/longbridge-hub/v2 v2.3.6。

## 保留

| 功能域 | 代码边界 |
|---|---|
| 美股、港股、A 股优先路由及原生回落 | work/market/longbridge*.go, market_route.go, app.go |
| 权威 OHLCV、历史分页、同源恢复、完整性及重连 | work/market/, market_feed.go, market_reconcile.go, market_source.go |
| OAuth、本机凭据隔离、权限卡片 | settings.go, settings_view.go, bundle.go, main.go |
| 视觉投影、扩展时段、对比图及诊断 | market_chart_display.go, market_sync.go, draw.go, pane.go, extended.go |
| 分时映射和上游兼容 | intraday_period.go, longbridge_intraday_test.go |

## 不迁移

旧 Fork 自研 Chan/Wave、分析工作台、Pine 扩展及资讯 Tab。上游原生 Chan/Pine 保留。旧分支与标签保持不变。

## 验证与发布

Linux/Windows 市场回归、Linux race、Windows 全量应用测试、双平台交叉编译、候选包及用户实机验收均须针对新提交验证。候选包仅通过 Actions artifacts 分发，不上传自动更新清单；正式签名 release 默认草稿。旧版用户升级前备份设置；旧分析指标可能不再可用。

上游 CHANGELOG.md 保持原样，历史 Fork 发布记录见 CHANGELOG.fork.md。旧版功能文档及验收记录可从旧发布标签查阅。

## 已确认专项验收（v0.17.1 基线，v0.17.3 须复验）

- 冻结源码：`90b3f546b630f90068c73da99e42e5316df75161`。
- [CI #48742163371](https://github.com/One-Piecs/OpenBar/actions/runs/48742163371)：五项作业全部通过，双平台候选包已生成。
- 用户确认：常规交易时段主价格、夜盘价格及独立涨跌幅、昨收计算基准、实时蜡烛流畅刷新四项均通过。
- v0.17.2/0.17.3 上游 UI 同步属于新运行时代码，不能继承 v0.17.1 实机验收；签名构建仍要求发布提交对应的完整 CI。其余市场与周期没有追加实机验收结论。

## v0.17.3 发布授权

- 源码 09364dee0d88cddbda8b724b09302967031251cc：[完整 CI #48773633417](https://github.com/One-Piecs/OpenBar/actions/runs/48773633417) 全部通过。
- 用户明确要求发布，尚未提交 v0.17.3 新增实机验收结果；不宣称新版实机全通过。
- 发布仅在 longbridge 上执行，推送明确的一次性请求文件触发签名工作流；须验证请求是已核对源码的单一子提交、仅含发布控制文件与记录，且请求提交的完整 CI 通过后才构建并上传。main 不接受任何 Fork 修改。

## v0.18.0 迁移状态

保留模式 UI 与 Longbridge 行情集成尚在迁移。工作分支 refactor/longbridge-v0180；longbridge 保持已签名 v0.17.3 发布基线，未完成整体验证不推进。

### v0.18.0 Windows 上游对照（dd61741）

- [CI #48812083613](https://github.com/One-Piecs/OpenBar/actions/runs/48812083613) 的市场双平台、Linux race、应用集成及交叉编译均成功；此前四项 Longbridge 应用回归（夜盘详情、Hub 设置、Quote/Vendor 离屏蜡烛）成功。
- Windows 全量仍失败：`TestChartCanvasCrosshair`（1x 额外一次静态重绘、2x frame 0 像素差异）、`TestChartCanvasSyncedCells`（同步十字线像素差异）、`TestRenderGradientQuads`（base 3 pixel (4,21) channel 0 差 -4）。纯上游 `afabee73b60787915746eddb77e7ee5f14c2eb95` 在同一 job 复现相同失败及断言；诊断步骤的 continue-on-error 仅允许继续收集 Fork 结果，不代表上游测试通过。
- 保留完整 Windows 测试门禁，不将这三项标记为成功。额外加入强制 retained layer 的 Quote/Vendor 离屏绘制测试，独立投递聚合数据，验证实际静态图层重绘并保留像素和权威 OHLCV 断言。尚待 CI 验证，不宣称已修复上游渲染缺陷。

### v0.18.0 渲染修复候选

- CI #48813374216：新增强制 retained layer 的 Quote/Vendor 实时蜡烛测试未报错；原上游三项渲染断言仍失败。此轮将随图例尺寸变化的高低点标签移到动态层（不再作为静态缓存键）；缓存层使用显式不透明背景，透明背景走直接绘制，避免离屏背景不同导致字形混合差异。渐变批处理在陡边、跨基线或非整设备像素接缝回退到原路径，保留规则几何的批处理及原像素误差阈值。属于待验证的渲染修复，复杂渐变可能损失部分上游性能收益；未关闭保留模式，也未豁免失败测试。新增规则几何测试保证真正执行优化路径。
