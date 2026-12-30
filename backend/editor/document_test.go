package editor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGlobalPopup(t *testing.T) {
	child := Element{UID: "key", ID: "key", Type: "label", YAML: "text: hello"}
	p := Element{UID: "modal", ID: "modal", Type: "popup", Children: []Element{child}}
	lower := func(main, modals []Element) (Result, error) {
		raw, _ := json.Marshal(Document{Version: 4, Children: main, Popups: modals})
		return Lower(raw)
	}
	out, err := lower([]Element{}, []Element{p})
	if err != nil {
		t.Fatal(err)
	}
	n := out.Nodes[0]
	if n.Popup == nil || n.Popup.Blur != 0 || n.Popup.Opacity != 115 || n.Popup.Close ||
		n.Options[0]&1 == 0 || n.Children[0].ID != "key" || out.Actions["modal"]["action_role"] != "popup" {
		t.Fatal(n)
	}
	if _, err := lower([]Element{child}, []Element{p}); err == nil {
		t.Fatal("duplicate across trees")
	}
	if _, err := lower([]Element{p}, nil); err == nil {
		t.Fatal("popup in main tree")
	}
	if _, err := lower([]Element{}, []Element{child}); err == nil {
		t.Fatal("ordinary child at popup root")
	}
	for _, bad := range []string{"mask: {opacity: -1}", "mask: {blur: 257}", "mask: {color: 123}", "mask: {extra: true}", "close_on_mask: 1", "layer: main", "action_role: page"} {
		p.YAML = bad
		if _, err := lower([]Element{}, []Element{p}); err == nil {
			t.Fatal(bad)
		}
	}
	p.YAML = "layoutMode: flex\noverflow_y: auto\nenterEffect: zoom\nshow_container: true"
	out, err = lower([]Element{}, []Element{p})
	if err != nil || out.Nodes[0].Options[1] != 3 {
		t.Fatal(err)
	}
	p.Children = []Element{{UID: "nested", ID: "nested", Type: "popup"}}
	if _, err := lower([]Element{}, []Element{p}); err == nil {
		t.Fatal("nested popup")
	}
}

func TestGroupedTextStyle(t *testing.T) {
	const config = `font_size: 12
font: legacy_font
style:
  color: '#111111'
  text:
    - color: '#333333'
    - font-family: {entity: panel.font}
      font-size: 25
  container:
    padding: 6px
    background-image: '[[[ return "wall"; ]]]'
styles:
  container: {color: '#222222', padding: 4px, text-align: right}`
	n := Element{UID: "a", ID: "title", Type: "label", YAML: config}
	raw, _ := json.Marshal(Document{Version: 4, Children: []Element{n}})
	result, err := Lower(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := result.Nodes[0]
	if got.YAML != config || len(got.Children) != 0 || len(result.Bindings) != 2 {
		t.Fatal(got, result.Bindings)
	}
	for _, want := range []string{"color:#333333;", "font-size:25px;", "padding:6px;", "text-align:right;"} {
		if !strings.Contains(got.Style, want) {
			t.Fatal(want, got.Style)
		}
	}
	modes := map[string]string{"bg_resource": "template", "font_resource": "entity"}
	for _, b := range result.Bindings {
		if modes[b.Target.Property] != b.Source.Mode {
			t.Fatal(b)
		}
		delete(modes, b.Target.Property)
	}
}

func TestDisplayLayers(t *testing.T) {
	for _, tc := range []struct {
		config string
		flags  int32
	}{
		{"layer: main", 0},
		{"top: true", 1},
		{"top: true\nlayer: bottom", 1 << 13},
		{"layer: top\naction_role: popup", 1},
		{"layer: bottom\naction_role: popup", -1},
		{"layer: sys", -1},
		{"layer: true", -1},
	} {
		n := Element{UID: "a", ID: "root", Type: "blank", YAML: tc.config}
		raw, _ := json.Marshal(Document{Version: 4, Children: []Element{n}})
		result, err := Lower(raw)
		if tc.flags < 0 {
			if err == nil {
				t.Fatal(tc.config)
			}
		} else if err != nil || result.Nodes[0].Options[0] != tc.flags {
			t.Fatal(tc.config, err, result.Nodes)
		}
	}
}

func TestVisibilitySchedule(t *testing.T) {
	list := []Element{
		{UID: "a", ID: "first", Type: "blank", YAML: "visibilityMode: stagger\nvisibilityGroup: top\nstaggerMs: 80\nenterDelay: 40\nwidth: 42\nstyle: {width: 80px, padding: 1px}\nstyles: {container: {width: 128px, padding: 6px}}"},
		{UID: "b", ID: "second", Type: "blank", YAML: "visibilityMode: stagger\nvisibilityGroup: top\nstaggerMs: 80\nexitDelay: 60"},
	}
	lower := func() (Result, error) {
		raw, _ := json.Marshal(Document{Version: 4, Children: list})
		return Lower(raw)
	}
	result, err := lower()
	if err != nil {
		t.Fatal(err)
	}
	a, b := result.Nodes[0], result.Nodes[1]
	if a.Options[22] != b.Options[22] || a.Options[23] != 2 || a.Options[24] != 40 || b.Options[25] != 60 || b.Options[26] != 80 || !strings.Contains(a.Style, "width:128px;") || !strings.Contains(a.Style, "padding:6px;") {
		t.Fatal(a, b)
	}
	for _, bad := range []string{"visibilityMode: exclusive", "visibilityMode: exclusive\nvisibilityGroup: top", "enterDelay: -1", "staggerMs: 12000"} {
		list[1].YAML = bad
		if _, err = lower(); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestLogicalTree(t *testing.T) {
	raw := json.RawMessage(`{"version":4,"components":{"tile":[{"uid":"u","id":"inner","type":"blank","yaml":"show_container: {all: [true, {variable: '--enabled', equals: 'true'}]}"}]},"children":[{"uid":"g","id":"grp","type":"group","children":[{"uid":"a","id":"left","type":"component","ref":"tile"},{"uid":"b","id":"right","type":"component","ref":"tile"}]}]}`)
	result, err := Lower(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 2 || len(result.Bindings) != 2 || result.Nodes[0].ID != "left__inner" || result.Bindings[1].Target.Widget != "right__inner" {
		t.Fatal("virtual nodes or anchor collision")
	}
}
func TestBadHierarchy(t *testing.T) {
	child := Element{UID: "b", ID: "b", Type: "blank", YAML: "top: true"}
	parent := Element{UID: "a", ID: "a", Type: "blank", Children: []Element{child}}
	nested := Element{UID: "c", ID: "c", Type: "blank", Children: []Element{{UID: "d", ID: "d", Type: "blank", YAML: "layer: bottom"}}}
	for _, list := range [][]Element{{parent}, {nested}, {child, child}, {{UID: "x", ID: "y", Type: "blank", YAML: "exitEffect: cover-right"}}} {
		raw, _ := json.Marshal(Document{Version: 4, Children: list})
		if _, err := Lower(raw); err == nil {
			t.Fatal(string(raw))
		}
	}
}
