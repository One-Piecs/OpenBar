# SQLite K 线缓存设计

基线是 `release/fork` 的 `v0.20.1.202612200244`。数据库位于现有配置目录的 `market-data.sqlite3`，测试使用临时目录。

## 调用链

图表打开后沿用 `preferredMarketFeed`、`ChartSeedWithStatus`、`StreamChart`、reconcile 和历史翻页。普通 Feed 由 `cachedBarFeed` 读写 SQLite。ChartFeed 通过 source-aware bridge 读取 seed preview，并在正式 seed、修订和固定来源历史页完成后写入 SQLite。

## 数据身份

每个序列由 provider、market、symbol、interval、adjustment、session 和 schema version 唯一确定。Longbridge Hub、Yahoo、Eastmoney 及 secondary provider 使用独立 provider 名称。未知来源不会写入 verified 序列。

## 状态与覆盖

forming bar 保留在内存。旧 JSON 迁移和 Hub pending seed 使用 pending 状态。正式 fresh seed、固定来源历史页和确认修订使用 verified 或 corrected 状态。只有 verified 行可满足历史缓存命中。

## 故障处理

数据库使用 WAL、单连接、有限 busy timeout 和批量事务。打开、写入或关闭失败时记录诊断并继续原有网络路径。缓存命中不会改变 source epoch、endpoint scope、实时健康状态或策略安全门禁。
