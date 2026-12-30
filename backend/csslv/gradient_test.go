package csslv

import "testing"

func TestGradientDirections(t *testing.T) {
	for _, tc := range []struct {
		value            string
		dir, angle, stop int
		color            string
	}{
		{"136deg", 3, 136000, 26, "#ff0000"}, {"-223.75deg", 3, 136250, 26, "#ff0000"},
		{"0.375turn", 3, 135000, 26, "#ff0000"}, {"100grad", 2, 0, 26, "#ff0000"},
		{"to bottom right", 3, -1, 26, "#ff0000"}, {"to left bottom", 3, -2, 26, "#ff0000"},
		{"to top left", 3, -3, 26, "#ff0000"}, {"to right top", 3, -4, 26, "#ff0000"},
		{"-90deg", 2, 0, 51, "#0000ff"}, {"360deg", 1, 0, 51, "#0000ff"}, {"to bottom", 1, 0, 26, "#ff0000"},
	} {
		p, err := Compile(fixture("", "background:linear-gradient("+tc.value+", red 10%, rgba(0, 0, 255, 0.5) 80%)"), nil)
		if err != nil {
			t.Fatal(tc.value, err)
		}
		got := map[string]any{"bg_grad_angle": 0}
		for _, s := range p.Slots {
			got[s.Property] = s.Value
		}
		if got["bg_grad_dir"] != tc.dir || got["bg_grad_angle"] != tc.angle || got["bg_color"] != tc.color || got["bg_main_stop"] != tc.stop {
			t.Fatal(tc.value, got)
		}
	}
	for _, s := range []string{"red,green,blue", "136,red,blue", "NaNdeg,red,blue", "red,,blue", "136deg,red,blue,", "136deg,red -1%,blue", "to right left,red,blue"} {
		if _, err := Compile(fixture("", "background:linear-gradient("+s+")"), nil); err == nil {
			t.Fatal(s)
		}
	}
}

func TestGradientVariable(t *testing.T) {
	for _, src := range []string{"var(--paint)", "linear-gradient(var(--angle), var(--start) 20%, var(--end))"} {
		p, err := Compile(fixture(":root{--start: #1234; --angle: 136deg; --end: #abc; --paint: linear-gradient(var(--angle),var(--start) 20%,var(--end))}", "background:"+src), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]any{}
		for _, s := range p.Slots {
			got[s.Property] = s.Value
		}
		if got["bg_grad_angle"] != 136000 || got["bg_main_stop"] != 51 || got["bg_main_opa"] != 68 || got["bg_grad_color"] != "#aabbcc" {
			t.Fatal(got)
		}
	}
}
