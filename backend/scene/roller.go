package scene

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// ValidDropdownSymbol only accepts glyphs. LVGL treats an ASCII prefix as a file path.
func ValidDropdownSymbol(raw any) bool {
	v, ok := raw.(string)
	return ok && (v == "" || v[0] >= utf8.RuneSelf && utf8.ValidString(v) && utf8.RuneCountInString(v) == 1)
}

// Options use ordinary string anchors. A fixed-size descriptor allows the
// renderer to allocate exactly one live table, independent of the JS engine.
type RollerSpec struct {
	// Only used by the Action validator. The native scene already has ID anchors.
	IDs                                                   []string `json:"-"`
	Count, Rows, Height, Duration, Timeout                int
	TickSound                                             uint8 // 0 silent, 1 system touch, 2 built-in ratchet
	Infinite, Optimistic, Bound, Change, Numeric, Dynamic bool
	Dropdown                                              *DropdownSpec `json:",omitempty"`
}

// DropdownSpec extends the single-choice descriptor only for dropdown nodes.
// Direction is 0 auto / 1 top / 2 bottom / 3 left / 4 right. Width 0 follows the control.
type DropdownSpec struct {
	Direction, Width, Gap                                int
	CloseOnSelect, CloseOnOutside, Symbol, Open, Close   bool
	EnterEffect, EnterDuration, ExitEffect, ExitDuration int
}

func (d *DropdownSpec) valid() bool {
	motion := func(effect, duration int) bool {
		switch effect {
		case 0, 1, 3, 6, 7:
			return duration >= 0 && duration <= 10000
		}
		return false
	}
	return d.Direction >= 0 && d.Direction <= 4 && d.Width >= 0 && d.Width <= 4096 && d.Gap >= 0 && d.Gap <= 4096 &&
		motion(d.EnterEffect, d.EnterDuration) && motion(d.ExitEffect, d.ExitDuration)
}

func (s *RollerSpec) Extend(n *Node) { n.Roller = s }
func (s *RollerSpec) valid() bool {
	return s != nil && (s.Dropdown == nil || s.Dropdown.valid() && s.Height > 0 && !s.Infinite && s.TickSound == 0 && s.Duration == 0) &&
		s.TickSound <= 2 && s.Count >= 1 && s.Count <= 256 && s.Rows >= 1 && s.Rows <= 31 &&
		s.Height >= 0 && s.Height <= 4096 && s.Duration >= 0 && s.Duration <= 10000 && s.Timeout > 0 && s.Timeout <= 600000 && !(s.Dynamic && s.Numeric)
}
func (s *RollerSpec) fontPart(part string) bool {
	return s != nil && (part == "selected" || s.Dropdown != nil && (part == "list" || part == "indicator"))
}
func (s *RollerSpec) route(key string) bool {
	if s == nil {
		return false
	}
	if key == "roller_selected" || key == "roller_empty" || s.Dropdown != nil && (key == "roller_placeholder" || key == "roller_opened" || key == "roller_closed") {
		return true
	}
	for _, prefix := range []string{"roller_id_", "roller_text_"} {
		if raw, ok := strings.CutPrefix(key, prefix); ok {
			i, e := strconv.Atoi(raw)
			return e == nil && i >= 0 && i < s.Count && strconv.Itoa(i) == raw
		}
	}
	return false
}
func (s *RollerSpec) write(put func(int)) {
	flags := int(s.TickSound) << 6
	for i, b := range []bool{s.Infinite, s.Optimistic, s.Bound, s.Change, s.Numeric, s.Dynamic} {
		if b {
			flags |= 1 << i
		}
	}
	for _, n := range []int{s.Count, s.Rows, s.Height, s.Duration, s.Timeout, flags} {
		put(n)
	}
	if d := s.Dropdown; d != nil {
		flags = 0
		for i, b := range []bool{d.CloseOnSelect, d.CloseOnOutside, d.Symbol, d.Open, d.Close} {
			if b {
				flags |= 1 << i
			}
		}
		for _, n := range []int{d.Direction, d.Width, d.Gap, flags, d.EnterEffect, d.EnterDuration, d.ExitEffect, d.ExitDuration} {
			put(n)
		}
	}
}
