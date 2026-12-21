# SQLite K 线缓存测试报告

## 已执行

- `go test ./... -run 'TestSQLiteKlineStore|TestKlineCache|TestHistory|TestStartupCache|TestKlineCacheSettings|TestKlineCacheManager' -count=1`
- `go mod tidy`
- `go run tools/licenses.go`
- `go test -run '^$' -bench BenchmarkSQLiteKlineStoreReadLatest -benchtime=3x -count=1`

定向缓存回归通过 83 项。基线全量测试曾记录 818 项通过、5 项环境失败和 1 项跳过。环境失败来自 IPv6 `httptest` 端口绑定以及一个受限网络环境下的超时测试。

SQLite 10,000 根序列的 300 根尾部读取 benchmark 在 Apple M5 上测得 `1,558,458 ns/op`，样本为 3 次运行。该结果只描述 SQLite 读取路径，未构成 JSON 对比结论。

## 覆盖内容

存储层覆盖重开读回、来源隔离、verified/pending 状态、非法 OHLC 原子拒绝和范围查询。现有缓存测试覆盖 preview、修订、清理、策略宽限和历史页行为。ChartFeed 接入沿用现有 Hub source epoch、endpoint scope 和 fresh seed 测试。

## 待执行

完整 `go test ./...`、race、vet、三平台构建和 1 万及 10 万根 K 线 benchmark 需要在允许 IPv6 httptest 和完整模块缓存的环境执行。当前结果不包含真实 Longbridge 账号联调。
