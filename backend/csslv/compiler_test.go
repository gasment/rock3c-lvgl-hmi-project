package csslv

import (
	"encoding/json"
	"strings"
	"testing"
)

func fixture(sheet, style string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"css": sheet, "pages": map[string]any{"home": map[string]any{"containers": []node{{ID: "a", Class: "card", Children: []node{{ID: "title", Tag: "span", Style: style}}}}}}})
	return b
}
func TestCascade(t *testing.T) {
	p, e := Compile(fixture(`
 :root { --accent: #abc; --space: 12px; }
 /* test */ .card > span, #missing {color:var(--accent);padding:var(--space) 4px; margin:1px 2px 3px 4px;}
 #title {padding-left:6px !important; width:50%;border:2px solid rgba(1,2,3,.5)}
 .card span:active { opacity: .5 }
 `, "padding-left:10px;width:32px"), nil)
	if e != nil {
		t.Fatal(e)
	}
	got := map[string]any{}
	for _, s := range p.Slots {
		if s.Widget != "title" {
			t.Fatal(s)
		}
		key := s.State + "/" + s.Property
		got[key] = s.Value
		if s.Expr != "" {
			got[key] = s.Expr
		}
	}
	for k, v := range map[string]any{"/text_color": "var(--accent)", "/pad_top": "var(--space)", "/pad_left": 6, "/margin_left": 4, "/width": 32, "pressed/opa_layered": 128, "/border_opa": 128, "/border_color": "#010203"} {
		if got[k] != v {
			t.Fatalf("%s want %v got %#v", k, v, got)
		}
	}
	if _, ok := got["/width_pct"]; ok {
		t.Fatal(got)
	}
}
func TestCorners(t *testing.T) {
	for css, want := range map[string][4]int{
		"2px 4px": {2, 4, 2, 4}, "2px 4px 5px": {2, 4, 5, 4}, "2px 4px 5px 6px": {2, 4, 5, 6},
		"2px; border-bottom-left-radius: 8px": {2, 2, 2, 8},
	} {
		p, e := Compile(fixture("", "border-radius:"+css), nil)
		if e != nil {
			t.Fatal(e)
		}
		got := map[string]any{}
		for _, s := range p.Slots {
			got[s.Property] = s.Value
		}
		for i, k := range cornerProps {
			if got[k] != want[i] {
				t.Fatal(css, got)
			}
		}
	}
	p, e := Compile(fixture(":root{--tl:16px} #title{border-radius:6px} #title:active{border-top-left-radius:var(--tl)}", ""), nil)
	if e != nil || len(p.Slots) != 5 {
		t.Fatal(p, e)
	}
	var pressed bool
	for _, s := range p.Slots {
		if s.State == "pressed" {
			pressed = s.Property == "radius_tl" && s.Expr == "var(--tl)" && s.Value == 16
		}
	}
	if !pressed {
		t.Fatal(p)
	}
	p, e = Compile(fixture("", "border-radius:3px 3px 3px 3px"), nil)
	if e != nil || len(p.Slots) != 1 || p.Slots[0].Property != "radius" {
		t.Fatal(p, e)
	}
}

func TestOuterShadow(t *testing.T) {
	p, e := Compile(fixture(":root{--blur:0px;--ink:#1238}", "box-shadow: 1px 2px var(--blur);color: var(--ink)"), nil)
	if e != nil {
		t.Fatal(e)
	}
	slots := map[string]Slot{}
	for _, s := range p.Slots {
		slots[s.Property] = s
	}
	if slots["shadow_width"].Value != 1 || slots["shadow_color"].Expr != "var(--ink)" || slots["shadow_opa"].Value != 136 {
		t.Fatal(slots)
	}
	for css, width := range map[string]int{"var(--color) -2px 3px": 1, "-2px 3px 0 #1238": 1, "-2px 3px 5px 2px rgba(0,0,0,.5)": 5, "var(--x) 3px 6px #888": 6} {
		p, err := Compile(fixture(":root{--color:#1238;--x:-2px}", "box-shadow:"+css), nil)
		if err != nil {
			t.Fatal(css, err)
		}
		got := map[string]any{}
		for _, s := range p.Slots {
			got[s.Property] = s.Value
		}
		if got["shadow_width"] != width || got["shadow_offset_x"] != -2 {
			t.Fatal(css, got)
		}
	}
}

func TestProperties(t *testing.T) {
	p, e := Compile(fixture("", `background:linear-gradient(to right, red 10%, hsl(210 100% 50%) 100%);box-shadow: 2px 3px 4px 1px #1238;display:flex;flex-flow: column-reverse wrap;gap:6px 12px;align-items:center;justify-content:space-between;transform:rotate(45deg);border-radius:12px;text-decoration:underline line-through;`), nil)
	if e != nil {
		t.Fatal(e)
	}
	got := map[string]any{}
	for _, s := range p.Slots {
		got[s.Property] = s.Value
	}
	for k, v := range map[string]any{"bg_grad_dir": 2, "bg_main_stop": 26, "shadow_opa": 136, "flex_flow": 13, "pad_column": 12, "transform_rotation": 450, "flex_main_place": 5, "text_decor": 3} {
		if got[k] != v {
			t.Fatalf("%s: %v", k, got)
		}
	}
	for _, bad := range []string{"border-radius:4px 8px / 3px", "border-radius:1px 2px 3px 4px 5px", "border-radius:-1px 2px", "box-shadow:inset 0 0 1px red", "filter:blur(10px)", "width:var(--missing)", "background:url(test)", "transform:scale(1) rotate(30deg)"} {
		if _, e := Compile(fixture("", bad), nil); e == nil || !strings.Contains(e.Error(), "home/title") {
			t.Errorf("%s: %v", bad, e)
		}
	}
}
func TestStateCascade(t *testing.T) {
	p, e := Compile(fixture("span:active{color:red;opacity:0.1} #title{color:blue!important}", "opacity:1"), nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range p.Slots {
		if s.State != "" {
			t.Fatal(s)
		}
	}
}
func TestMath(t *testing.T) {
	p, e := Compile(fixture(":root{--w:70%;--gap:4px}", "width:var(--w);gap:clamp(2px, calc(var(--gap) * 2 + 1px), 12px);padding: min(3px, 5px)"), nil)
	if e != nil {
		t.Fatal(e)
	}
	got := map[string]any{}
	for _, s := range p.Slots {
		got[s.Property] = s.Value
	}
	if got["width_pct"] != 70 || got["pad_column"] != 9 || got["pad_left"] != 3 {
		t.Fatal(got)
	}
	for _, bad := range []string{"calc(100% - 1px)", "calc(3px / 0)", "calc(1px * 2px)"} {
		if _, e := Convert("size", bad); e == nil {
			t.Error(bad)
		}
	}
}
func TestResolve(t *testing.T) {
	vars := map[string]string{"--a": "var(--b)", "--b": "var(--a)"}
	read := map[string]bool{}
	v, e := Resolve("var(--a, var(--missing, rgb(1, 2, 3)))", vars, func(k string) { read[k] = true })
	if e != nil || v != "rgb(1, 2, 3)" || len(read) != 3 {
		t.Fatal(v, e, read)
	}
	if _, e := Resolve("var(--a)", vars, func(string) {}); e == nil {
		t.Fatal("cycle")
	}
}
