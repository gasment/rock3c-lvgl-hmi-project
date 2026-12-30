package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestCapacityDraftMatchesSavedMatrix(t *testing.T) {
	g := testGateway(t)
	d := editor.Document{Version: 4, Children: []editor.Element{
		{ID: "cap", UID: "abc", Type: "dynamic_buttonmatrix", YAML: "entity: sensor.ap\nitems_path: entity.attributes.devices\ncapacity: 5\ncommon_row:\n  text: '[[[ return key; ]]]'\nempty_text: '[[[ return entity?.state; ]]]'"},
		{ID: "card", UID: "def", Type: "blank", YAML: "width: 100\nheight: 80"},
	}}
	var session editSession
	var prev *draftCapacity
	for i := 0; i < 3; i++ {
		switch i {
		case 1:
			d.Children[1].YAML += "\nshow_container: {entity: panel.backlight, equals: on}"
		case 2:
			d.Children = d.Children[1:]
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: raw}
		if err = g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		frame, err := session.build(t.Context(), g, d)
		if err != nil || frame == nil {
			t.Fatal(err)
		}
		full := capacityReport(p.Scene.Stats)
		full.styles(p.Styles)
		got := session.capacity
		if !reflect.DeepEqual(full, got) || got.Usage["bytes"][0] != len(p.Scene.Blob) || got.Usage["dynamic"] != [2]int{len(p.Scene.IDs), scene.MaxDynamicRoutes} {
			t.Fatalf("step %d: draft %+v vs scene %+v", i, got, full)
		}
		var n int
		for _, v := range got.Widgets {
			n += v.Dynamic
		}
		if n != len(p.Scene.IDs) {
			t.Fatal("incomplete counts")
		}
		if _, ok := got.Widgets["cap:empty"]; ok {
			t.Fatal("internal label in rank")
		}
		if prev != nil {
			patch := got.delta(prev).(object)["patch"].(map[string]any)
			if len(patch) != 1 {
				t.Fatal(patch)
			}
			if i == 1 && patch["card"] == nil {
				t.Fatal(patch)
			}
			if val, ok := patch["cap"]; i == 2 && (!ok || val != nil) {
				t.Fatal(patch)
			}
		}
		prev = got
	}
}
