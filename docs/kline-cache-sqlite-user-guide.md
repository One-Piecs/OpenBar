# SQLite K 线缓存使用说明

macOS 默认路径是 `~/Library/Application Support/OpenBar/market-data.sqlite3`。Windows 和 Linux 使用 Go 的平台配置目录与 OpenBar 子目录。

设置中的“SQLite 持久缓存”开关控制数据库路径。关闭后使用原有 JSON 或网络逻辑。缓存管理页可以刷新诊断并按标的清理缓存。旧 JSON 文件会保留，首次启动会自动尝试导入。

页面中的 SQLite 行显示序列数、K 线数、verified 数量、pending 数量和数据库文件大小。数据库错误会显示在同一页面，应用会继续使用网络行情。
