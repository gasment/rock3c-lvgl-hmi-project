package editor

import (
	"encoding/json"
	"slices"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
)

func lowerDrop(t *testing.T, config string) (Result, error) {
	t.Helper()
	raw, err := json.Marshal(Document{Version: 4, Children: []Element{{UID: "u", ID: "dd", Type: "dropdown", YAML: config}}})
	if err != nil {
		t.Fatal(err)
	}
	return Lower(raw)
}

func TestDropdownParts(t *testing.T) {
	r, err := lowerDrop(t, `options: [auto, {id: low, text: '[[[ return "低"; ]]]'}]
selected: var(--fan)
disabled: false
placeholder: '[[[ return "风速"; ]]]'
show_scrollbar: true
symbol: {closed: "\U000F0140", opened: "\U000F0143"}
close_on_outside: false
list_animation: {enterEffect: zoom, exitEffect: top}
styles:
  container:
    default: {background: '#ffffff', padding: 0px 15px}
    opened: {background: '#446688'}
    disabled: {opacity: 0.5}
  text:
    default: {font-size: 23px, text-align: left}
    opened: {color: white}
  symbol:
    default: {color: blue, font-size: 25px}
    opened: {color: white}
  list:
    default: {background: white, padding: 6px, box-shadow: 0px 4px 12px black}
  items:
    default: {font-size: 20px, color: black, background: transparent}
    selected: {background: blue, color: white}
    selected_pressed: {background: green}
    pressed: {background: yellow}
  scrollbar:
    default: {width: 5px, background: black}
on_open: {action: none}
on_close: {action: none}
on_change: {action: none}`)
	if err != nil {
		t.Fatal(err)
	}
	s := r.Nodes[0].Roller
	if s == nil || !s.Bound || s.Count != 2 || !s.Change || s.Height != 44 || s.Rows != 5 || s.Dropdown == nil {
		t.Fatal(s)
	}
	d := s.Dropdown
	if d.EnterEffect != 3 || d.ExitEffect != 6 || !d.Open || !d.Close || !d.Symbol || !d.CloseOnSelect || d.CloseOnOutside || d.Gap != 4 {
		t.Fatal(d)
	}
	for _, k := range []string{"on_open", "on_close", "on_change", "_roller"} {
		if r.Actions["dd"][k] == nil {
			t.Fatal(k)
		}
	}
	css, err := csslv.Compile(r.Raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, slot := range css.Slots {
		found[slot.Part+"/"+slot.State+"/"+slot.Property] = true
	}
	for _, expected := range []string{"main/checked/bg_color", "main/checked/text_color", "list/default/bg_color", "list/default/font_size", "indicator/checked/text_color", "selected/checked/bg_color", "selected/checked_pressed/bg_color", "scrollbar/default/width"} {
		if !found[expected] {
			t.Fatalf("%s missing in %+v", expected, found)
		}
	}
	doc := binding.Document{Version: binding.Version, Bindings: r.Bindings}
	if _, err = scene.Compile(r.Raw, doc); err != nil {
		t.Fatal(err)
	}
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	values := e.Evaluate(binding.Snapshot{CSS: map[string]string{"--fan": "low"}})
	seen := map[string]any{}
	for i, v := range values {
		seen[r.Bindings[i].Target.Property] = v.Value
	}
	if seen["roller_selected"] != "low" || seen["roller_text_1"] != "低" || seen["roller_placeholder"] != "风速" || seen["roller_closed"] != "\U000F0140" {
		t.Fatalf("%+v", seen)
	}
}

func TestDropdownSharedChoices(t *testing.T) {
	for _, tc := range []struct {
		cfg   string
		count int
		ids   []string
	}{
		{"options: [A, B]", 2, []string{"A", "B"}},
		{"options: [A, B]\nselected: ''", 2, []string{"A", "B"}},
		{"range: {min: -1, max: 0, step: 0.5, digits: 2}\nselected: 0", 3, []string{"-01.0", "-00.5", "00.0"}},
		{"items_path: entity.attributes.options\nentity: sensor.test\nmax_options: 3", 3, nil},
	} {
		r, err := lowerDrop(t, tc.cfg)
		if err != nil {
			t.Fatal(tc, err)
		}
		s := r.Nodes[0].Roller
		if s.Count != tc.count || !slices.Equal(s.IDs, tc.ids) {
			t.Fatal(s)
		}
	}
}

func TestDropdownInvalid(t *testing.T) {
	for _, extra := range []string{
		"direction: diagonal", "row_height: 0", "list_width: 0", "visible_rows: 32", "list_gap: -1", "list_animation: {enterEffect: rise}", "symbol: {closed: icon.png}", "symbol: {closed: '[[[ return 1; ]]]'}", "symbol: {enabled: 1}", "close_on_select: 0", "infinite: true", "tick_sound: touch", "anim_duration: 400", "optimistic: 1", "show_scrollbar: 1", "styles: {list: {checked: {color: red}}}", "styles: {items: {selected: {font-size: 10px}}}", "styles: {container: {bad: {color: red}}}", "range: {min: 1, max: 4}", "selected: unknown",
	} {
		if _, err := lowerDrop(t, "options: [A, B]\n"+extra); err == nil {
			t.Errorf("unexpected success: %s", extra)
		}
	}
}
