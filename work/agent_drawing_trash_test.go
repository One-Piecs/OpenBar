package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func agentTrashList(t *testing.T, a *application, base, transport string, want int) apiDrawingList {
	t.Helper()
	var list apiDrawingList
	if err := drawingOperationCall(t, base, transport, "drawing_list", `{}`, &list); err != "" {
		t.Fatal(err)
	}
	if list.Total != want || len(list.Drawings) != want {
		t.Fatalf("API drawings: total=%d count=%d, want %d", list.Total, len(list.Drawings), want)
	}
	data, err := os.ReadFile(a.file)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	disk := saved.Drawings[list.Symbol]
	if len(disk) != want {
		t.Fatalf("disk drawings=%d, want %d", len(disk), want)
	}
	for i, d := range list.Drawings {
		if disk[i].ID != d.ID || disk[i].Kind != d.Kind || disk[i].Locked != (d.Style["locked"] == true) || len(disk[i].Pts) != len(d.Points) {
			t.Fatalf("API/disk drawing %d differs", d.ID)
		}
		for j, p := range d.Points {
			if p.Time == nil || p.Price == nil || disk[i].Pts[j] != (point{T: *p.Time, P: *p.Price}) {
				t.Fatalf("API/disk drawing %d point %d differs", d.ID, j)
			}
		}
	}
	return list
}

func TestAgentDrawingTrash(t *testing.T) {
	for _, transport := range []string{"HTTP", "MCP"} {
		t.Run(transport, func(t *testing.T) {
			for _, scenario := range []struct {
				name      string
				count     int
				locked    bool
				menuFirst bool
			}{
				{name: "Unlocked24", count: 24},
				{name: "Locked21", count: 21, locked: true},
				{name: "OpenMenu", count: 2, menuFirst: true},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					a, tt, onMain, base := drawingTestApp(t)
					failed := false
					clickMenu := func(label string) {
						t.Helper()
						if err := tt.Click(label); err != nil {
							failed = true
							t.Errorf("click %q: %v", label, err)
						}
						tt.Frame()
						tt.Frame()
					}
					assertText := func(label string) {
						t.Helper()
						if !tt.HasExactText(label) {
							failed = true
							t.Errorf("trash menu missing %q", label)
						}
					}
					var raw string
					onMain(func() {
						m := a.mapper()
						points := make([]map[string]any, 3)
						for i := range points {
							p := m.snap(250+float32(i)*65, 220+float32(i%2)*45, magnet{})
							points[i] = map[string]any{"time": p.T, "price": p.P}
						}
						request := map[string]any{"kind": "path", "points": points}
						if scenario.locked {
							request["style"] = map[string]any{"locked": true}
						}
						data, _ := json.Marshal(request)
						raw = string(data)
						if scenario.menuFirst {
							clickMenu(lang.T("删除画线或指标"))
							assertText(lang.F("删除画线（%d）", 0))
						}
					})
					if failed {
						return
					}
					for i := 0; i < scenario.count; i++ {
						var created apiDrawingResult
						if err := drawingOperationCall(t, base, transport, "drawing_create", raw, &created); err != "" {
							t.Fatal(err)
						}
						if !created.OK || created.Kind != "path" || (created.Drawing.Style["locked"] == true) != scenario.locked {
							t.Fatalf("created path %d: %+v", i, created)
						}
					}
					before := agentTrashList(t, a, base, transport, scenario.count)
					onMain(func() {
						tt.Frame()
						tt.Frame()
						if !scenario.menuFirst {
							clickMenu(lang.T("删除画线或指标"))
						}
						if scenario.locked {
							label := lang.F("删除画线（%d 可删除，%d 已锁定）", 0, 21)
							hint := lang.T("勾选下方选项可删除锁定画线")
							assertText(label)
							assertText(lang.F("删除画线（%d 可删除，%d 已锁定）和指标（%d）", 0, 21, 0))
							assertText(hint)
							if failed {
								return
							}
							if tt.Checked(lang.T("总是删除锁定的画线")) {
								t.Error("ClearLocked is enabled by default")
							}
							shot(t, tt, "agent-trash-locked-"+transport)
							for _, disabled := range []string{label, hint} {
								if tt.HasExactText(disabled) {
									_ = tt.Click(disabled)
									tt.Frame()
									assertText(label)
								}
							}
						}
					})
					if failed {
						return
					}
					if scenario.locked {
						agentTrashList(t, a, base, transport, 21)
						onMain(func() { clickMenu(lang.T("总是删除锁定的画线")) })
						agentTrashList(t, a, base, transport, 21)
						onMain(func() {
							clickMenu(lang.T("删除画线或指标"))
							if !tt.Checked(lang.T("总是删除锁定的画线")) {
								t.Error("ClearLocked menu choice is not checked")
							}
						})
					}
					onMain(func() {
						label := lang.F("删除画线（%d）", scenario.count)
						assertText(label)
						if !failed {
							clickMenu(label)
						}
					})
					if failed {
						return
					}
					agentTrashList(t, a, base, transport, 0)
					onMain(func() { press(tt, ui.Cmd, ui.KeyZ) })
					after := agentTrashList(t, a, base, transport, scenario.count)
					if !reflect.DeepEqual(before.Drawings, after.Drawings) {
						t.Fatal("UI undo did not restore original API drawings")
					}
				})
			}
		})
	}
}
