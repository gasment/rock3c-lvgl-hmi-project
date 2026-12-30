package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestObjectMatrixBinding(t *testing.T) {
	g := testGateway(t)
	readme, err := os.ReadFile("editor/dynamic_buttonmatrix/README.md")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(readme), "```yaml")
	cfg := strings.Split(parts[len(parts)-1], "```")[0] + `
tap_action:
  action: set_css_variable
  variable: --object-key
  value: '[[[ const b=trigger.button; return [b.from?.key,b.to.key,b.key,b.id,b.item.ip].join("/"); ]]]'
`
	cfg = strings.NewReplacer("  layout_item: {text: device", "  text4: '[[[ return key + item.ip; ]]]'\n  layout_item: {text4: note, text: device", "84px 1fr", "84px 1fr 80px", "device hostname", "device hostname note", "device ip", "device ip note").Replace(cfg)
	const id = "sensor.offline_count"
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "devices", UID: "devices", Type: "dynamic_buttonmatrix", YAML: cfg}}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var restored binding.Document
	if err = json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	engine, err := binding.Compile(restored, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func(v any) binding.Snapshot {
		return binding.Snapshot{States: map[string]binding.Entity{id: {State: "2", Available: true, Attributes: object{"offline_device": v}}}}.WithCollections()
	}
	evaluate := func(s binding.Snapshot, visible int) map[string]any {
		t.Helper()
		values := map[string]any{}
		count := 0
		for _, r := range engine.Evaluate(s, id) {
			a := doc.Bindings[r.ID-1].Target
			if r.Error != "" {
				t.Fatalf("%+v %s", a, r.Error)
			}
			if a.Item == "" {
				continue
			}
			if err := p.Scene.ValidateMatrixValue(a.Widget, a.Item, a.Property, r.Value); err != nil {
				t.Fatal(err)
			}
			if a.Property == "hidden" && r.Value == false {
				count++
			}
			values[a.Item+"/"+a.Property] = r.Value
		}
		if count != visible {
			t.Fatalf("%d visible, want %d", count, visible)
		}
		return values
	}
	first := snapshot(object{"设备10": object{"hostname": "风扇", "ip": "ip10"}, "设备2": object{"hostname": "机柜", "ip": "ip2"}})
	got := evaluate(first, 2)
	if got["0/text"] != "设备2" || got["0/text2"] != "机柜" || got["1/text3"] != "ip10" || got["1/text4"] != "设备10ip10" || got["2/text4"] != " " || got["2/text"] != " " {
		t.Fatal(got)
	}
	rev := p.lists.capture(first, []string{id}, true)
	if rev == 0 || p.lists.capture(first, []string{id}, false) != 0 {
		t.Fatal(rev)
	}
	if p.lists.history[rev%8].rows["devices"] != first.Collection(id, "entity.attributes.offline_device") {
		t.Fatal("render and action did not share index")
	}
	next := snapshot(map[string]any{"设备1": map[string]any{"hostname": "AP"}})
	got = evaluate(next, 1)
	if got["0/text3"] != "--" || got["1/hidden"] != true || got["1/text2"] != " " || got["1/text4"] != " " {
		t.Fatal(got)
	}
	if p.lists.capture(next, []string{id}, false) == 0 {
		t.Fatal("missing update")
	}
	done := make(chan error, 1)
	g.automation.mu.Lock()
	err = g.triggerGestureLocked(g.automation.device, p, "devices", "tap", 2, 1, "", &matrixGesture{Revision: rev, Previous: 1}, nil, func(err error) { done <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil || g.automationValues["--object-key"] != "设备2/设备10/设备10/1/ip10" {
		t.Fatal(err, g.automationValues)
	}
	for _, v := range []any{nil, object{}, []any{}, "not a collection", false} {
		evaluate(snapshot(v), 0)
	}
	rows := map[string]any{}
	for i := 66; i > 0; i-- {
		rows[fmt.Sprint("设备", i)] = object{"ip": "test"}
	}
	got = evaluate(snapshot(rows), 64)
	if got["63/text"] != "设备64" {
		t.Fatal(got["63/text"])
	}
	array := snapshot([]any{object{"hostname": "host", "ip": "address"}})
	got = evaluate(array, 1)
	if got["0/text"] != "0" || got["0/text2"] != "host" {
		t.Fatal(got)
	}
	rev = p.lists.capture(array, []string{id}, false)
	b, err := p.matrixEvent("devices", 1, &matrixGesture{Revision: rev})
	if err != nil || b.Key != 0 || b.To.Key != 0 {
		t.Fatal(err, b)
	}
}
