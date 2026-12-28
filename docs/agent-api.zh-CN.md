# 大模型接口参考

OpenBar 的 HTTP API 和 MCP 服务共用一份工具注册表。MCP `tools/list` 中的每个工具都能通过 HTTP 调用。

在**设置 > 本地接口**启用本地 API。默认端口是 `19836`。

## 统一工具接口

| HTTP 接口 | 结果 |
| --- | --- |
| `GET /api/tools` | 与 MCP `tools/list` 相同的工具名、描述和参数 Schema |
| `POST /api/tools/{name}` | 指定工具的执行结果 |

请求体直接传工具的参数对象，并设置 `Content-Type: application/json`。MCP 在 `tools/call.arguments` 中传相同对象。HTTP 直接返回结果，MCP 将结果包装为内容和结构化内容。

工具目录说明当前可调用的工具及其参数。新增注册工具会同时出现在两种入口。

```http
POST /api/tools/pine_read
Content-Type: application/json
Authorization: Bearer YOUR_LOCAL_API_KEY

{"name":"我的指标"}
```

## 能力目录

| 能力 | 工具 |
| --- | --- |
| 图表状态与行情 | `chart_state`、`chart_bars`、`history_bars` |
| 图表目录与设置 | `chart_list`、`chart_update` |
| 截图与 CSV | `chart_snapshot`、`chart_export` |
| 行情分析 | `footprint`、`gex_report`、`derivatives`、`liquidations`、`liquidation_levels` |
| Pine 脚本 | `pine_read`、`pine_write` |
| 绘图 | 见[绘图接口参考](agent-drawing.zh-CN.md) |
| 价格警报 | `alert_create` |
| 笔记 | `notes_list`、`notes_create` |

图表接口作用于主窗口的当前标签页。`chart_list` 返回其中已打开的图表及其指标实例，包含布局暂时隐藏的图表。图表编号是该窗口中的索引，切换布局或标签页后应重新查询。绘图请求可以直接指定目标图表。

## Pine 脚本

| MCP 工具 | HTTP 别名接口 | 行为 |
| --- | --- | --- |
| `pine_read` | `GET /api/pine?name=NAME` | 读取一个脚本及源码；省略 `name` 则列出脚本 |
| `pine_write` | `POST /api/pine` | 编译并保存脚本，或仅编译检查 |

也可以通过 `/api/tools/{name}` 调用这两个工具。

`name` 是文件名去掉 `.pine`。返回的 `title` 是 `indicator()` 或 `strategy()` 声明的标题。

两种入口的 Pine 工具都要求 `Authorization: Bearer YOUR_LOCAL_API_KEY`，包括 `/api/pine` 和 `/api/tools/pine_read`、`/api/tools/pine_write`。密钥在设置页复制的 MCP 连接命令里。HTTP 请求没有带对密钥时返回 `401`。其他工具不需要密钥。

保存还要求在 OpenBar 设置中启用**允许 AI 修改脚本**并确认；读取和 `check_only` 无需开启该开关。

```json
{
	"name": "我的指标",
	"source": "//@version=6\nindicator(\"我的指标\", overlay=true)\nplot(close)\n",
	"check_only": true
}
```

`check_only: true` 只编译，不保存。编译失败会返回源码位置，并保留原文件。保存成功会将旧版本保存在脚本目录的 `backup` 文件夹，同时更新使用该脚本的图表。

两种入口都会保留实盘交易、对外信号和编辑器占用脚本时的修改限制。

## 截图与 CSV

`chart_snapshot` 返回 `{ "mimeType": "image/png", "data": "BASE64" }`。MCP 还返回图像内容块。

原有 `GET /api/snapshot.png` 返回 PNG 文件，`GET /api/export.csv` 返回 CSV 文件。统一工具接口以结构化结果返回这些内容。

## 原有 HTTP 路径

图表状态、行情、历史、图表设置、绘图、警报、笔记、PNG 和 CSV 的原有路径继续可用，其业务实现与统一工具接口共用。

## 错误

无效参数会在保存修改前失败。HTTP 返回错误状态和 JSON 错误文字；MCP 通过工具结果报告错误。HTTP 工具名不存在时返回 `404`。

历史查询部分成功时，HTTP 返回 `400`，结果仍保留已取得的 `bars`、分页信息和结构化 `error`；MCP 返回相同数据，并标记 `isError: true`。

请求体最多 1 MiB，Pine 源码最多 256 KiB。本地 API 只监听回环地址。
