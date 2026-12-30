package buttonmatrix

import "testing"

func TestIndicatorConfig(t *testing.T) {
	for _, tc := range []struct {
		effect any
		bits   int
	}{
		{"move", 1}, {"fade", 2}, {"scale", 4}, {[]any{"move", "scale"}, 5}, {[]any{"fade", "scale"}, 6}, {[]any{"move", "fade", "scale"}, 7},
	} {
		raw := map[string]any{"checked": map[string]any{"effect": tc.effect}}
		a, err := checkedTransition(raw, true)
		if err != nil || a.Effects != tc.bits || a.Easing != 2 || a.Scale != 850 || a.Duration != 250 {
			t.Fatal(a, err)
		}
		if _, err := checkedTransition(raw, false); err == nil {
			t.Fatal("multi selection accepted")
		}
	}
	for _, cfg := range []map[string]any{
		{}, {"effect": "zoom"}, {"effect": []any{"move", "move"}}, {"effect": "move", "duration": -1},
		{"effect": "fade", "unknown": 1}, {"effect": "scale", "scale": 1.5}, {"effect": "scale", "easing": "bogus"},
	} {
		if _, err := checkedTransition(map[string]any{"checked": cfg}, true); err == nil {
			t.Fatal(cfg)
		}
	}
}
