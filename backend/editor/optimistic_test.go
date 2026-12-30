package editor

import (
	"testing"

	"rock3c_lvgl_hmi/backend/scene"
)

func TestSyncTimeoutEnablesOptimistic(t *testing.T) {
	const options = "options: [low, high]\nselected: var(--mode)"
	for _, w := range []struct{ kind, config string }{
		{"button", "text: Lamp\ncheckable: true\nchecked: {entity: switch.lamp}"},
		{"buttonmatrix", "one_checked: true\nchecked_button: var(--mode)\nrows: [[{id: low, text: L}, {id: high, text: H}]]"},
		{"dynamic_buttonmatrix", "entity: sensor.lights\nitems_path: entity.attributes.items\ncapacity: 2\nmax_rows: 2\none_checked: false\ncommon_row: {text: Light, checked: '[[[ return item.on; ]]]'}"},
		{"roller", options},
		{"dropdown", options},
	} {
		t.Run(w.kind, func(t *testing.T) {
			for _, tc := range []struct {
				prefix  string
				enabled bool
				ms      int
			}{
				{"", false, 3000},
				{"sync_timeout: 3000\n", true, 3000},
				{"sync_timeout: 750\n", true, 750},
				{"optimistic: false\nsync_timeout: 750\n", false, 750},
				{"optimistic: true\n", true, 3000},
			} {
				r, err := lowerSelectionWidget(t, w.kind, tc.prefix+w.config)
				if err != nil {
					t.Fatalf("%q: %v", tc.prefix, err)
				}
				n := r.Nodes[0]
				if w.kind == "roller" || w.kind == "dropdown" {
					s := n.Roller
					if s == nil || !s.Bound || s.Optimistic != tc.enabled || s.Timeout != tc.ms {
						t.Fatalf("%q: %+v", tc.prefix, s)
					}
					continue
				}
				want := 0
				if tc.enabled {
					want = tc.ms
				}
				m := n.ButtonMatrix
				if m == nil || m.SyncTimeout != want || m.Keys[0].Controlled&scene.ButtonMatrixControlledChecked == 0 {
					t.Fatalf("%q: %+v", tc.prefix, m)
				}
			}
			for _, bad := range []string{"sync_timeout: 0", "sync_timeout: 600001", "sync_timeout: 1.5", "sync_timeout: true", "optimistic: false\nsync_timeout: -1", "optimistic: 1\nsync_timeout: 750"} {
				if _, err := lowerSelectionWidget(t, w.kind, bad+"\n"+w.config); err == nil {
					t.Errorf("accepted invalid configuration %q", bad)
				}
			}
		})
	}
}
