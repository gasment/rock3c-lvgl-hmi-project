package csslv

import (
	"fmt"
	"strings"
	"testing"
)

func TestSolidBackgroundRoutes(t *testing.T) {
	for _, tc := range []struct {
		body  string
		solid bool
	}{
		{"return '#1234';", true},
		{"return `red`;", true},
		{"const on=entity?.state; if (on) { return '#fff'; } return 'transparent';", true},
		{"if (item.on) return 'rgba(10,20,30,.5)'; else return key ? 'white' : 'none';", true},
		{"return entity.state;", false},
		{"return 'var(--theme)';", false},
		{"return '\\u0076ar(--theme)';", false},
		{"return cssVar('--fill');", false},
		{"return `${item.color}`;", false},
		{"return paint`red`;", false},
		{"return entity.state ? 'red' : 'linear-gradient(90deg,red,blue)';", false},
		{"if (flag) return 'red';", false},
		{"if (flag) return 'red'; else return;", false},
		{"try { return 'red'; } finally { return value; }", false},
		{"return 'invalid color';", false},
		{"return (", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			p, err := Compile(fixture("#title{background:[[[ "+tc.body+" ]]];transition:background 300ms}", ""), nil)
			if err != nil {
				t.Fatal(err)
			}
			dynamic := 0
			var reset, transition bool
			for _, slot := range p.Slots {
				if slot.Dynamic != nil {
					dynamic++
					if slot.Dynamic.Gradient == tc.solid || slot.Value != nil {
						t.Fatalf("wrong projection %+v", slot)
					}
				}
				reset = reset || slot.Property == "bg_grad_dir" && slot.Value == 0
				transition = transition || slot.Property == "tr_bg"
			}
			if tc.solid && dynamic != 2 || !tc.solid && dynamic != 9 || reset != tc.solid || !transition {
				t.Fatalf("dynamic=%d, reset=%v, transition=%v", dynamic, reset, transition)
			}
		})
	}
}

func TestSolidRowAndGradientWrapper(t *testing.T) {
	templates := map[string]Template{"--hmi-js-row": {
		Body: "[[[return item.on ? '#fff4' : 'transparent';]]]", RowPath: "entity.attributes.items", RowCount: 64,
	}}
	row := DraftNode{ID: "list", PartStyles: []PartDeclaration{
		{Part: "container", State: "pressed", Style: "background:var(--hmi-js-row)"},
	}}
	var draft DraftStyles
	p, err := draft.Compile([]DraftNode{row}, "", false, templates, nil)
	if err != nil || p.SlotCount() != 3*64 {
		t.Fatal(p, err)
	}
	for _, s := range p.Slots {
		if s.Dynamic == nil || s.Dynamic.RowPath == "" || s.State != "pressed" {
			t.Fatalf("lost per-row reset: %+v", s)
		}
	}
	p, err = Compile(fixture(":root{--dir:15deg}", "background:linear-gradient(var(--dir), #abc8, transparent)"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Slots {
		if s.Property == "bg_opa" {
			if s.Value != 255 || s.Expr != "" {
				t.Fatal(s)
			}
			return
		}
	}
	t.Fatal("missing overall alpha")
}

func TestBackgroundThemeRouting(t *testing.T) {
	const sheet = `
	:root{--group-theme:light}
	:root[data-theme="light"]{--fill:#abc8}
	:root[data-theme="dark"]{--fill:linear-gradient(136deg,#abc8 10%,blue 90%)}
	`
	for _, background := range []string{"var(--fill)", "[[[ return 'var(--fill)'; ]]]"} {
		p, err := Compile(fixture(sheet+"#title{background:"+background+";transition:background 200ms}", ""), nil)
		if err != nil {
			t.Fatal(err)
		}
		var spec *Dynamic
		for _, slot := range p.Slots {
			if slot.Property == "bg_grad_angle" {
				spec = slot.Dynamic
			}
		}
		if spec == nil || !spec.Gradient {
			t.Fatal("palette was narrowed to initial color")
		}
		for _, theme := range []string{"light", "dark", "light"} {
			raw, err := Resolve("var(--fill)", p.Variables(map[string]string{"--group-theme": theme}), func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			slots, _, err := spec.Evaluate(raw)
			if err != nil || len(slots) != 9 {
				t.Fatal(err, slots)
			}
			if theme == "dark" {
				if slots["/bg_grad_angle"].Value != 136000 || slots["/bg_main_stop"].Value != 26 || slots["/bg_main_opa"].Value != 136 {
					t.Fatal("gradient changed", slots)
				}
			} else if slots["/bg_grad_dir"].Value != 0 || slots["/bg_opa"].Value != 136 || slots["/bg_main_stop"].Value != 0 {
				t.Fatal("stale gradient", slots)
			}
		}
	}
}

func TestProjectedSlotBudget(t *testing.T) {
	var draft DraftStyles
	var p *Program
	if p.SlotCount() != 0 {
		t.Fatal("nil program")
	}
	templates := map[string]Template{"--hmi-js-row": {
		Body: "[[[return item.size;]]]", RowPath: "entity.attributes.items", RowCount: 64,
	}}
	nodes := make([]DraftNode, MaxStyleSlots/(4*64))
	for i := range nodes {
		nodes[i] = DraftNode{ID: fmt.Sprint("list", i), PartStyles: []PartDeclaration{
			{Part: "container", State: "default", Style: "padding:var(--hmi-js-row)"},
		}}
	}
	p, err := draft.Compile(nodes, "", false, templates, nil)
	if err != nil || p.SlotCount() != MaxStyleSlots {
		t.Fatalf("slots %d, error %v", p.SlotCount(), err)
	}
	// Cached and freshly compiled slots must share the same expansion limit.
	nodes = append(nodes, DraftNode{ID: "extra", Style: "width:10px"})
	_, err = draft.Compile(nodes, "", false, templates, nil)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d / %d", MaxStyleSlots+1, MaxStyleSlots)) || !strings.Contains(err.Error(), "列表展开") {
		t.Fatal(err)
	}
}
