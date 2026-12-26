package main

import (
	"context"
	"encoding/json"
	"reflect"
)

func init() {
	mcpTools = append(mcpTools,
		mcpTool{
			Name:        "drawing_tools",
			Description: "Discover every current UI drawing tool, its anchor count and required time/price coordinates, and all persisted style fields. Variable tools accept 2 or more points. Call this before drawing_create.",
			Schema:      mcpObject(map[string]any{}),
			Call: func(ctx context.Context, a *application, raw json.RawMessage) (any, error) {
				return a.apiDrawingTools(ctx)
			},
		},
		mcpTool{
			Name:        "drawing_create",
			Description: "Create and persist any UI drawing on the active chart, with the user's tool defaults and normal UI editing/undo. Call drawing_tools first for the kind, point requirements and style schema. Times are Unix milliseconds; prices must be finite and may be zero or negative. Position points are normalized; anchored VWAP snaps to available chart bars. Optional text/color override style.text/style.color.",
			Schema: mcpObject(map[string]any{
				"kind": map[string]any{"type": "string", "description": "Use a kind returned by drawing_tools; call drawing_tools first"},
				"points": map[string]any{"type": "array", "minItems": 1, "maxItems": maxDrawingPoints,
					"items": mcpObject(map[string]any{
						"time":  map[string]any{"type": "integer", "description": "Unix milliseconds, when this anchor requires time"},
						"price": map[string]any{"type": "number", "description": "Finite price, when this anchor requires price"},
					})},
				"style": drawingStyleSchema(),
				"text":  map[string]any{"type": "string"},
				"color": drawingStyleFieldSchema(reflect.TypeFor[hexColor](), "Color"),
			}, "kind", "points"),
			Call: mcpCreateDrawing,
		},
		mcpTool{
			Name:        "drawing_list",
			Description: "List the active chart's symbol and persisted drawings with IDs, kinds, canonical points and every style field. One with a pane is in that indicator's pane: its prices are the indicator's values, not the market's.",
			Schema:      mcpObject(map[string]any{}),
			Call: func(ctx context.Context, a *application, raw json.RawMessage) (any, error) {
				return a.apiListDrawings(ctx)
			},
		},
	)
}

func mcpCreateDrawing(ctx context.Context, a *application, raw json.RawMessage) (any, error) {
	req, err := decodeDrawingRequest(raw, false)
	if err != nil {
		return nil, err
	}
	return a.apiCreateDrawing(ctx, req, false)
}
