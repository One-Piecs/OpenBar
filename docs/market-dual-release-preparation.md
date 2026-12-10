# 双发布准备记录（未发布）

- 客户端冻结基线：e81475c48280eaaa8bb7ec1261e8edb531ff51dd，CI #299 / run 48506469856。
- 实盘外置 Hub：cc17cb804ab267cf01a5832a19f397659f1d744e。
- Hub 正式候选源码：13afbf9742d290a00b5d29eb698d2d5bc439705e，候选构建分支 release/market-freeze-v2.3.6。
- 当前内嵌依赖仍为 8a4159e。预检工作流在临时 CI 工作区从确切 Hub 提交生成模块文件、许可证和依赖差异，不修改仓库 go.mod 或发布分支。

## 放行顺序

1. 确认最新客户端与现用 Hub 的后台恢复、断线恢复、重开图表和已闭合 OHLCV 检查结果。无需重复正常行情抓包。未确认即不得把实盘验收写作通过。
2. 核对 Hub 正式源码候选五平台包及 SHA256；由发布操作明确生成 v2.3.6 标签，标签必须指向上述生产源码，而非包含候选工作流的提交。先 draft、上传校验再发布；不可覆盖旧标签。
3. 在 OpenBar 准备分支执行：
   ```sh
   cd work
   go get github.com/One-Piecs/longbridge-hub/v2@v2.3.6
   go mod tidy
   go mod verify
   cd ..
   go run tools/licenses.go
   ```
   审查 go.mod、go.sum、licenses 变更，确认没有意外依赖升级；不得直接使用预检的 pseudo-version 补丁作为正式标签升级。
4. 在冻结候选上提交上述变更与版本说明；保持原完整 CI（Windows、Linux、跨编译、Wave/Race/行情门禁）。单独核验内嵌模式，确保相同 Hub 代码及 UnifiedUSSessions；真实账户授权及运行结果不能由编译替代。
5. 以 release/upstream-v017 的既有签名工作流发布；推送包含 [upstream-release] 的提交前确认所有门禁与变更说明。不启用 macOS Runner，不改写已发布标签。

准备分支仅用于依赖预检和文档；不会触发正式发布，不更改应用版本、不改行情算法。最终发布时再更新版本号并重跑完整 CI。

## 2026-12-10 release execution

- User confirmed no issues with the latest externally tested candidate; detailed closed-bar reconciliation and a separate real-account embedded-Hub run remain unrecorded.
- Hub v2.3.6 published from 13afbf9742d290a00b5d29eb698d2d5bc439705e. Release run 48515666360 passed; tag and Latest verified.
- OpenBar official module upgrade run 48515824596 passed, including integration, race and both cross-builds. The actual generated dependency files and license inventory were committed in 615258f1be2553c55e30830719a63d9117ac434c. No other dependency version changed.
- Release branch is a strict ancestor of the prepared candidate; advance without force. The existing release workflow runs reusable CI and signed packaging before publication. No market algorithm change in this release-trigger commit.
