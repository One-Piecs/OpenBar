package lang

func init() {
	for zh, enText := range map[string]string{
		"清理全部缓存":      "Clear all cache",
		"确认清理全部缓存":    "Confirm clear all cache",
		"SQLite 持久缓存": "SQLite persistent cache",
	} {
		en[zh] = enText
	}
}
