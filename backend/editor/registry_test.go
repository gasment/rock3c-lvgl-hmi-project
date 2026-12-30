package editor

import (
	"encoding/json"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/blank"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestCatalogIsolation(t *testing.T) {
	cat := Catalog()
	d := blank.Definition()
	if cat[0].Type != d.Type || cat[0].Root.Width != 320 || cat[0].Nested.Width != 140 {
		t.Fatal(cat)
	}
	cat[0].Root.Style["border-radius"] = "0"
	cat[0].Type = "unknown"
	if got := Catalog()[0]; got.Type != d.Type || got.Root.Style["border-radius"] != "12px" {
		t.Fatal("catalog leaked mutable state")
	}
}

func TestInvalidRegistration(t *testing.T) {
	for name, mutate := range map[string]func(*widget.Definition){
		"duplicate":         func(d *widget.Definition) { d.Type = "blank" },
		"reserved":          func(d *widget.Definition) { d.Type = "component" },
		"unsupported":       func(d *widget.Definition) { d.Widget = "view" },
		"children":          func(d *widget.Definition) { d.Widget = "label" },
		"unsupported field": func(d *widget.Definition) { d.Fields = []widget.Field{{Property: "text", Label: "内容"}} },
		"visibility bypass": func(d *widget.Definition) { d.Fields = []widget.Field{{Property: "visible", Label: "显示"}} },
		"duplicate field": func(d *widget.Definition) {
			f := widget.Field{Property: "disabled", Label: "禁用"}
			d.Fields = []widget.Field{f, f}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := blank.Definition()
			d.Type = "example"
			mutate(&d)
			defer func() {
				if recover() == nil {
					t.Fatal("registration must fail")
				}
			}()
			newRegistry(blank.Definition(), d)
		})
	}
}

func TestLeafContract(t *testing.T) {
	d := blank.Definition()
	d.Type, d.Widget, d.Children = "caption", "label", false
	d.Fields = []widget.Field{{Property: "text", Label: "内容"}, {Property: "disabled", Label: "禁用"}}
	r := newRegistry(blank.Definition(), d)
	raw := func(y string, children ...Element) json.RawMessage {
		b, err := json.Marshal(Document{Version: 4, Children: []Element{{UID: "u", ID: "caption_1", Type: d.Type, YAML: y, Children: children}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if _, err := Lower(raw("")); err == nil {
		t.Fatal("test widget exposed in production")
	}
	if _, err := r.lower(raw("", Element{UID: "v", ID: "child", Type: "blank"})); err == nil {
		t.Fatal("leaf accepted children")
	}
	if _, err := r.lower(raw("text: {entity: panel.demo, extra: 0}")); err == nil {
		t.Fatal("invalid entity accepted")
	}
	for src, want := range map[string]string{
		"hello": "hello", "{entity: panel.demo}": "ready", "{entity: panel.demo, path: entity.attributes.title}": "room", "'[[[ return entity.state + \"!\"; ]]]'": "ready!", "var(--title)": "night",
	} {
		t.Run(src, func(t *testing.T) {
			x, err := r.lower(raw("text: " + src + "\nentity: panel.demo\ndisabled: false\nshow_container: true\nenterEffect: fade\ntap_action: {action: none}\nstyle: {color: '#123456'}"))
			if err != nil {
				t.Fatal(err)
			}
			if len(x.Nodes) != 1 || x.Nodes[0].Attrs["data-widget"] != "label" || len(x.Bindings) != 3 || x.Actions["caption_1"]["tap_action"] == nil {
				t.Fatal(x)
			}
			for i, k := range []string{"text", "disabled", "visible"} {
				a := x.Bindings[i]
				if a.ID != uint32(i+1) || a.Target.Widget != "caption_1" || a.Target.Property != k {
					t.Fatal(a)
				}
			}
			css, err := csslv.Compile(x.Raw, nil)
			if err != nil || len(css.Slots) == 0 {
				t.Fatal(css, err)
			}
			doc := binding.Document{Version: binding.Version, Bindings: x.Bindings}
			e, err := binding.Compile(doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := e.Evaluate(binding.Snapshot{CSS: map[string]string{"--title": "night"}, States: map[string]binding.Entity{"panel.demo": {State: "ready", Available: true, Attributes: map[string]any{"title": "room"}}}})
			if len(got) != 3 || got[0].Value != want || got[1].Value != false || got[2].Value != true {
				t.Fatal(got)
			}
			if _, err := scene.Compile(x.Raw, doc); err != nil {
				t.Fatal(err)
			}
		})
	}
}
