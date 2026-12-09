package lang

func init() {
	en["保存长桥设置失败"] = "Could not save Longbridge settings"
	en["长桥设置已保存，重新打开 OpenBar 后生效"] = "Longbridge settings saved. Reopen OpenBar to apply."
	en["长桥行情引擎已集成到 OpenBar，无需独立服务。"] = "Longbridge market data is built into OpenBar; no separate service is needed."
	en["历史缓存"] = "History cache"
	en["允许在本机保留已授权的历史行情"] = "Allow authorized historical market data to be retained on this device"
	en["当前版本复用已有 V3 OAuth 授权。修改配置后重新打开应用生效；未授权不回退。"] = "This version uses existing V3 OAuth authorization. Reopen the app after changing settings; no fallback when unauthorized."
	en["重新打开 OpenBar 后启用内嵌长桥行情引擎。"] = "Reopen OpenBar to enable its built-in Longbridge engine."
	en["长桥本机配置无效，请检查设置"] = "Invalid local Longbridge configuration. Check settings."
	en["长桥数据目录不可用"] = "Longbridge data directory unavailable"
	en["长桥行情引擎启动失败，请检查授权及是否有其他 Hub 正在运行"] = "Longbridge engine could not start. Check authorization and whether another Hub is running."
	en["尚未允许历史行情保留，可在设置中选择"] = "Historical data retention is not yet enabled. You can allow it in settings."
	en["授权将在浏览器完成，无需输入 Client ID。重新授权会建立独立缓存配置，历史保留需要重新确认。"] = "Authorize in your browser; no Client ID entry is needed. Reauthorization creates a separate cache profile and requires renewed retention consent."
	en["正在等待长桥授权"] = "Waiting for Longbridge authorization"
	en["长桥授权已取消，重新打开 OpenBar 恢复之前的配置"] = "Authorization cancelled. Reopen OpenBar to restore the previous configuration."
	en["长桥授权失败，请重试或重新打开 OpenBar"] = "Longbridge authorization failed. Retry or reopen OpenBar."
	en["长桥授权已保存，重新打开 OpenBar 后生效"] = "Longbridge authorization saved. Reopen OpenBar to apply."
	en["授权将在浏览器完成。同账户重新授权保留原历史缓存；切换账户使用独立缓存。"] = "Authorize in your browser. Reauthorizing the same member retains history; a different member uses its own cache."
	en["旧历史缓存尚未验证账户归属，请重新授权；旧数据保留但暂不读取"] = "The previous cache has no verified member binding. Authorize again; the old data is retained but not opened."
}
