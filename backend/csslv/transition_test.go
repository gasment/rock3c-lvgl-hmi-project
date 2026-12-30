package csslv

import "testing"

func TestTransitionCascade(t *testing.T) {
	for _, tc := range []struct {
		sheet, style string
		expected     map[string]int
	}{
		{"#title {transition: color 400ms}", "transition: background .25s linear, opacity 120ms ease-out 40ms", map[string]int{"tr_bg": 250, "tr_opacity": 120 | 2<<16 | 40<<19}},
		{"#title {transition: color 1s ease-in-out !important}", "transition: none", map[string]int{"tr_text": 1000 | 3<<16}},
		{"#title {transition: color 1s}", "transition: none", map[string]int{}},
		{"", "transition: transform 300ms linear, top 200ms ease-out, left 80ms linear 10ms, background-image 1s linear", map[string]int{"tr_transform": 300, "tr_top": 200 | 2<<16, "tr_left": 80 | 10<<19, "tr_image": 1000}},
		{"", "transition: width .25s ease-in-out, height 400ms linear 20ms", map[string]int{"tr_width": 250 | 3<<16, "tr_height": 400 | 20<<19}},
		{"", "transition: stroke .2s, border-color 1s ease-in, outline-color 0s", map[string]int{"tr_stroke": 200 | 4<<16, "tr_border": 1000 | 1<<16, "tr_outline": 0}},
		{"", "transition: background-color 50ms, background 300ms linear", map[string]int{"tr_bg": 300}},
	} {
		p, err := Compile(fixture(tc.sheet, tc.style), nil)
		if err != nil {
			t.Fatal(err)
		}
		if p == nil && len(tc.expected) == 0 {
			continue
		}
		if p == nil {
			t.Fatal(tc)
		}
		if len(p.Slots) != len(tc.expected) {
			t.Fatal(tc, p.Slots)
		}
		for _, s := range p.Slots {
			if n, ok := tc.expected[s.Property]; !ok || s.Value != n || s.Type != "int" || s.Expr != "" {
				t.Fatal(tc, s)
			}
		}
	}
	for _, bad := range []string{"opacity", "background -1s", "all 200ms", "color 300ms steps(2)", "color 61s", "color .2s linear 4096ms", "color 1s linear ease", "color 5ms 3ms 2ms", "rotate 200ms"} {
		if _, err := Compile(fixture("", "transition:"+bad), nil); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := Compile(fixture("", "transform:rotate(50deg);transition:transform 200ms"), nil); err == nil {
		t.Fatal("rotation should not be animated")
	}
	if _, err := Compile(fixture("#title:active {transition:color 1s}", ""), nil); err == nil {
		t.Fatal("state timeline")
	}
}
func TestTransitionAllowsSolidToGradient(t *testing.T) {
	p, err := Compile(fixture(":root{--fill:#123}", "background:var(--fill);transition:background .3s"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Slots {
		if s.Property == "bg_grad_angle" && s.Dynamic != nil && s.Dynamic.Gradient {
			return
		}
	}
	t.Fatal(p.Slots)
}
