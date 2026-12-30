package csslv

import "testing"

func TestBackgroundAnimation(t *testing.T) {
	p, err := Compile(fixture("#title { animation: pulse 1s infinite }", "animation: breathe 2s ease-in-out infinite; transition: background 200ms linear"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Slots) != 2 || p.Slots[0].Property != "anim_bg" || p.Slots[0].Value != 2000|3<<16|1<<19 || p.Slots[1].Property != "tr_bg" {
		t.Fatal(p.Slots)
	}
	for _, s := range []string{"none", "pulse .4s infinite", "blink 1500ms infinite", "linear infinite 60s breathe"} {
		if _, err := Compile(fixture("", "animation:"+s), nil); err != nil {
			t.Fatal(s, err)
		}
	}
	for _, s := range []string{"pulse 1s", "blink 0s infinite", "blink 65s infinite", "pulse 50ms infinite", "bounce 2s infinite", "breathe 1s infinite, pulse 1s infinite", "breathe 1s infinite linear ease", "none 1s infinite", "pulse var(--time) infinite"} {
		if _, err := Compile(fixture("", "animation:"+s), nil); err == nil {
			t.Fatal(s)
		}
	}
}

func TestAnimationVariableAndSheetTemplate(t *testing.T) {
	p, err := Compile(fixture(`
		:root { --period: 300ms; --loop: blink var(--period) linear infinite; }
		#title { animation: var(--loop); image-animation: pulse var(--period) ease-in infinite; }
		#title:active { image-animation: [[[ return entity?.state ? "none" : "var(--loop)"; ]]]; }
	`, ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Slots) != 3 {
		t.Fatal(p.Slots)
	}
	for _, s := range p.Slots {
		if s.Dynamic == nil || s.Codec != s.Property || s.Value != 0 {
			t.Fatal(s)
		}
		if s.State == "pressed" {
			if s.Dynamic.Name == "" || s.Property != "anim_image" {
				t.Fatal(s)
			}
			continue
		}
		value, err := Resolve(s.Expr, p.Variables(), func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		r, _, err := s.Dynamic.Evaluate(value)
		want := map[string]int{"anim_bg": 300 | 3<<19, "anim_image": 300 | 1<<16 | 2<<19}
		if err != nil || r["/"+s.Property].Value != want[s.Property] {
			t.Fatal(s, value, r, err)
		}
		if _, _, err = s.Dynamic.Evaluate("blink 0ms infinite"); err == nil {
			t.Fatal("invalid loop duration")
		}
	}
}
