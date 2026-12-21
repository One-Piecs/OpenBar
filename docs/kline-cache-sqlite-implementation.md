# SQLite K 线缓存实施说明

## 修改范围

- `work/kline_sqlite.go` 提供 schema、序列身份、校验、幂等 upsert、范围读取、统计、迁移和删除。
- `work/kline_cache.go` 复用原 JSON wrapper，并把普通 Feed 的 verified 页写入 SQLite。
- `work/market_feed.go`、`work/market_route.go` 和 `work/compare.go` 接入 ChartFeed 的 preview、seed、source epoch 历史页和修订边界。
- `work/app.go`、`work/settings.go`、`work/kline_cache_policy.go` 和缓存管理页负责生命周期、开关、迁移和诊断。

## 依赖

SQLite 使用 `modernc.org/sqlite v1.34.5`。它是 pure-Go 驱动，依赖许可证已通过 `go run tools/licenses.go` 更新。

## JSON 迁移

启动时扫描旧 `data.json`，用内容指纹记录迁移状态。合法数据以 pending 导入，损坏文件记录 skipped，原文件保留。重复启动不会重复写入。
