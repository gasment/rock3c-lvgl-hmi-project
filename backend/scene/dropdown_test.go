package scene

import (
	"slices"
	"testing"
)

func TestDropdownWire(t *testing.T) {
	s := &RollerSpec{Count: 16, Rows: 4, Height: 44, Timeout: 3000, Dynamic: true, Optimistic: true, Bound: true, Change: true}
	wire := func() []int { var buf []int; s.write(func(v int) { buf = append(buf, v) }); return buf }
	if !s.valid() || !slices.Equal(wire(), []int{16, 4, 44, 0, 3000, 46}) || s.route("roller_placeholder") {
		t.Fatal(wire())
	}
	s.Dropdown = &DropdownSpec{Direction: 3, Width: 260, Gap: 6, CloseOnOutside: true, Symbol: true, Open: true, EnterEffect: 1, EnterDuration: 150, ExitEffect: 7, ExitDuration: 120}
	if !s.valid() || !slices.Equal(wire(), []int{16, 4, 44, 0, 3000, 46, 3, 260, 6, 14, 1, 150, 7, 120}) {
		t.Fatal(wire())
	}
	for _, key := range []string{"roller_selected", "roller_id_15", "roller_text_0", "roller_placeholder", "roller_empty", "roller_opened", "roller_closed"} {
		if !s.route(key) {
			t.Fatal(key)
		}
	}
	for _, key := range []string{"roller_id_16", "roller_text_01", "roller_text_-1", "roller_open"} {
		if s.route(key) {
			t.Fatal(key)
		}
	}
	for _, bad := range []func(*RollerSpec){
		func(s *RollerSpec) { s.Dropdown.Direction = 5 },
		func(s *RollerSpec) { s.Height = 0 },
		func(s *RollerSpec) { s.Infinite = true },
		func(s *RollerSpec) { s.TickSound = 1 },
		func(s *RollerSpec) { s.Duration = 1 },
		func(s *RollerSpec) { s.Dropdown.Width = -1 },
		func(s *RollerSpec) { s.Dropdown.Gap = -1 },
		func(s *RollerSpec) { s.Dropdown.ExitEffect = 8 },
		func(s *RollerSpec) { s.Dropdown.EnterDuration = 10001 },
	} {
		copySpec, copyDropdown := *s, *s.Dropdown
		copySpec.Dropdown = &copyDropdown
		bad(&copySpec)
		if copySpec.valid() {
			t.Fatalf("accepted invalid descriptor %+v %+v", copySpec, copyDropdown)
		}
	}
}
