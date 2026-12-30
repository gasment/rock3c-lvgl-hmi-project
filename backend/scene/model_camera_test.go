package scene

import (
	"math"
	"slices"
	"testing"
)

func TestModelCameraEncoding(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]any
		want   []int
	}{
		{"default", nil, []int{1}},
		{"named", map[string]any{"view": "reverse"}, []int{1}},
		{"off", map[string]any{"auto_reset": map[string]any{"enabled": false}}, []int{1}},
		{"custom", map[string]any{"view": map[string]any{"yaw": -143.257, "pitch": 34.1}}, []int{3, -14326, 3410, 0, 0, 0}},
		{"defaults", map[string]any{"auto_reset": map[string]any{}}, []int{5, 0, 0, 5000, 600, 3}},
		{"hide", map[string]any{"reset_on_hide": true}, []int{9, 0, 0, 0, 0, 0}},
		{"both", map[string]any{"auto_reset": map[string]any{"delay": 0, "duration": 0, "easing": "ease-in"}, "reset_on_hide": true, "view": map[string]any{"yaw": 180, "pitch": 90}}, []int{15, 18000, 9000, 0, 0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ModelSpec{Hotspots: true}
			if err := m.ConfigureCamera(tc.values); err != nil {
				t.Fatal(err)
			}
			var words []int
			m.writeCamera(func(v int) { words = append(words, v) })
			if !slices.Equal(words, tc.want) {
				t.Fatalf("%v want %v", words, tc.want)
			}
		})
	}
}

func TestModelCameraCommandBounds(t *testing.T) {
	for _, v := range []any{nil, "", "bad-key", []int{1, 2},
		map[string]any{"yaw": 0, "pitch": 90.01},
		map[string]any{"yaw": -180.01, "pitch": 17},
		map[string]any{"yaw": math.NaN(), "pitch": 25},
		map[string]any{"yaw": 120, "pitch": math.Inf(1)},
		map[string]any{"pitch": 34},
		map[string]any{"yaw": 0, "pitch": 34, "roll": 0},
	} {
		if _, err := ParseModelCommand(false, v, nil, nil); err == nil {
			t.Errorf("accepted %v", v)
		}
	}
	for i, e := range []string{"linear", "ease-in", "ease-out", "ease-in-out"} {
		cmd, err := ParseModelCommand(false, map[string]any{"yaw": -180, "pitch": 17}, 0, e)
		if err != nil || cmd.Kind != 1 || cmd.Yaw != -18000 || cmd.Pitch != 1700 || cmd.Easing != i || cmd.Duration != 0 {
			t.Fatal(cmd, err)
		}
	}
	if cmd, err := ParseModelCommand(true, nil, nil, nil); err != nil || cmd.Kind != 0 || cmd.Duration != 500 || cmd.Easing != 3 {
		t.Fatal(cmd, err)
	}
	if cmd, err := ParseModelCommand(false, "top", 10000, "linear"); err != nil || cmd.Kind != 2 || cmd.View != "top" {
		t.Fatal(cmd, err)
	}
}
