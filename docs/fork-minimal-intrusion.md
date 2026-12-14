# Fork 最小侵入开发规范（Upstream Sync Minimal-Intrusion Standard）

本仓库为下游 Fork，后续需持续同步上游（`upstream`）新版本。所有 Agent 及开发者在新增 Fork 专属功能或改造上游逻辑时，必须严格遵守**最小侵入原则**，将未来 `git merge` / `rebase` 的冲突面降到最低。

---

## 六条核心准则

### 1. Fork 逻辑独立建文件，不堆进上游文件
- 新功能、外部适配器、独立表单组件、专用工具函数、测试与双语词条，**一律放在独立新文件中**：
  - 应用层逻辑 & UI：`work/<feature>.go`（例如 `work/longbridge_trading.go`）
  - 包内实现：`work/<pkg>/<feature>.go`、`work/<pkg>/<feature>_oauth.go`
  - 英文翻译：`work/lang/en_<feature>.go`（通过 `init()` 增量写入 `en` map）
  - 测试用例：`work/<feature>_test.go`、`work/<pkg>/<feature>_test.go`
- 仅在必须接入上游分发点的位置保留小型钩子，**禁止把完整表单、客户端实现或大片 helper 直接塞进 `trading_view.go` / `real_trading.go` / `types.go` 等上游核心文件**。

### 2. 上游函数内使用 Early-Return 钩子，严禁包裹重缩进
- 在上游函数中增加分支时，优先使用 **1–4 行 `if ... { ...; return }` 早返回** 或单行 helper 调用。
- **严禁**把上游原有的大段 `if/else` 或业务逻辑放进新的 `else { ... }` 分支里导致整块代码多缩进一个 Tab——重缩进会让后续上游合并在几十上百行上同时冲突。

```go
// Good: 顶部 early-return，上游原有代码零缩进改动
if s.Config.Exchange == trading.Longbridge {
	a.tradeLongbridgeConfigForm(t, k)
	return
}
// （上游原有表单代码原封不动）
```

```go
// Bad: 用 if/else 包裹上游代码块，导致几十行全部重缩进
if s.Config.Exchange == trading.Longbridge {
	...
} else {
	// 上游原有代码被额外缩进了一层
}
```

### 3. 上游结构体状态收拢为单个 Fork 字段
- 当需要向上游结构体（如 `tradingState`、`tradePageState`、`application`）追加多个字段或 UI 响应 key 时，在 Fork 文件中定义一个聚合结构体（例如 `longbridgeOAuthUI` / `longbridgeOAuthKey`），只在上游结构体中增加**单个字段**引用它。

```go
// Good: 上游 struct 只增加 1 行字段
type tradingState struct {
	...
	lbOAuth longbridgeOAuthUI
}
```

```go
// Bad: 在上游 struct 中平铺 6~8 个字段与回调钩子
type tradingState struct {
	...
	OAuthLoggingIn bool
	OAuthURL       string
	OAuthErr       string
	oauthCancel    context.CancelFunc
	...
}
```

### 4. 双语词条与测试独立隔离
- 新增中文界面文案的英文翻译统一放到 `work/lang/en_<feature>.go` 的 `init()` 中，不修改 `work/lang/en.go` 或 `work/lang/en_real_trading.go`。
- 注意不要覆盖 `en.go` 中已有的翻译键（新增前可用 `rg` 检查 `work/lang/` 是否已存在同名 key）。

### 5. 利用下层既有行为，不在上游调用点加冗余封装
- 如果被调用方法（如 `Client.AccountLeverages`、`Client.PositionMode`）对当前市场类型已经安全空返回，就不要在上游轮询/调度函数（如 `strategy_runs.go`）外层再套一层 `if ... { ... }` 条件包装。

### 6. 交付前必须审计上游 Diff 体积与纯度
- 每次提交前执行 `git diff --numstat`，逐一核查被修改的上游文件：
  - 每个上游文件的增删行数应明显受控、逻辑内聚在少量单点钩子；
  - 检查是否存在无关空行、import 排序扰动、无意修改的注释或大块缩进变更；
  - 确保只改动确实需要的上游文件（含 `AGENTS.md` 等共享文档时，同样优先以文末追加方式修改）。
