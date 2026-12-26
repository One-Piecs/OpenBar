# Drawing API reference

The local HTTP API and MCP server expose the drawing tools registered in the OpenBar UI. Adding a UI drawing tool also adds that tool to the API catalog and creation endpoint.

Enable the local API in **Settings > Local API**. The default address is `http://127.0.0.1:19836`. The settings page provides the MCP connection command.

## Operations

| MCP tool | HTTP endpoint | Result |
| --- | --- | --- |
| `drawing_tools` | `GET /api/drawing/tools` | Current tools, point counts, anchor requirements, and `styleSchema` |
| `drawing_create` | `POST /api/drawing` | The created drawing and its ID |
| `drawing_list` | `GET /api/drawing` | Drawings saved for the active chart's symbol. One with a `pane` (`rsi`) is in that indicator's pane, its prices the indicator's values; new ones go on the candles |

Creation applies to the active chart. The resulting drawing uses normal chart rendering, persistence, editing, and undo. Switching intervals preserves its timestamp anchors.

The temporary measure ruler leaves no saved drawing and is not a drawing kind.

## Creation request

Send HTTP requests with `Content-Type: application/json`. MCP `drawing_create` accepts the same canonical request fields.

```json
{
	"kind": "trend",
	"points": [
		{"time": 1798243200000, "price": 80000},
		{"time": 1798329600000, "price": 82500}
	],
	"style": {
		"color": "#FF9800",
		"width": 2,
		"style": 1,
		"text": "Resistance",
		"extR": true
	}
}
```

| Field | Meaning |
| --- | --- |
| `kind` | A tool kind returned by `drawing_tools` |
| `points` | Anchors in the order given by the tool catalog |
| `points[].time` | K-line open time in Unix milliseconds |
| `points[].price` | A finite price |
| `style` | Optional drawing settings described by `styleSchema` |

Fixed-point tools require exactly their registered point count. Brush and path accept multiple points. The catalog provides each tool's minimum count and each anchor's required coordinates.

A request accepts at most 10,000 anchors and 1 MiB of JSON. Omitted optional coordinates use the last displayed bar's time and close price.

Horizontal lines require a price. Vertical lines and anchored VWAP require a time. Most other anchors require both. Long and short positions use entry, target, stop, and right-boundary anchors, in that order.

## Styles

`styleSchema` comes from the persisted drawing structure. It includes the UI's colors, line width, line style, text, fill, extensions, Fibonacci levels, position sizing, visibility, and lock settings. Drawing identity and anchors are set outside `style`.

Omitted settings retain the tool's saved defaults. Explicit `false` and zero values are applied.

| Setting | Values |
| --- | --- |
| `color`, `fill`, `textColor` | Hex color strings |
| `style` | `0` solid, `1` dashed, `2` dotted |
| Three-state settings such as `back`, `mid`, and `labels` | `0` tool default, `1` on, `2` off |
| `levels` | Array of `{ "v": number, "c": hex color, "off": boolean }` |

Query the catalog for the full current schema. New persisted style fields are exposed through that schema.

## Legacy HTTP requests

The existing `hline`, `text`, and `trend` requests remain supported:

```json
{"kind":"hline","price":82500,"color":"#FF9800","text":"Resistance"}
```

```json
{"kind":"trend","price":79000,"price2":83000}
```

Legacy requests accept `time` and `time2`. Omitted timestamps keep the previous default behavior. Use `points` for other drawing tools.

Do not combine `points` with the legacy `price`, `price2`, `time`, or `time2` fields.

## Errors

Unknown tool kinds, invalid point counts, missing required coordinates, and invalid style values fail before any drawing is saved. HTTP returns an error response. MCP returns `isError: true` with the error text.

Creation is temporarily unavailable while a drawing's settings dialog is being edited. The error asks you to close that dialog first. The ordinary application settings dialog does not block drawing creation.
