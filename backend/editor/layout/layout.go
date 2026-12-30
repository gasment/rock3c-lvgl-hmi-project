// Package layout plans child placement without creating LVGL objects.
package layout

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
)

type Mode string

const (
	Absolute Mode = "absolute"
	Flex     Mode = "flex"
	Grid     Mode = "grid"
)

type Plan struct {
	Mode                  Mode
	Style                 map[string]any
	SlotRows, SlotColumns int
	FixedDirection        string // Non-compact Flex slots use native Grid positions.
	areas                 map[string]Cell
	tracks                [2]int
	slotSizes             [2][]string
	fit                   [2]bool
}
type Item struct {
	ID                string
	Absolute          bool
	Order             int
	Area, Column, Row string
	XAlign, YAlign    string
}

// Compare is used with a stable sort. Place overlays after managed children
// so they remain interactive. Equal priorities preserve document order.
func Compare(a, b Item, az, bz int) int {
	if a.Absolute != b.Absolute {
		if a.Absolute {
			return 1
		}
		return -1
	}
	if a.Absolute {
		return az - bz
	}
	return a.Order - b.Order
}

func scalar(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
func Length(v any) string {
	s := scalar(v)
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s + "px"
	}
	return s
}
func set(m map[string]any, key string, v any) {
	if m[key] == nil && v != nil {
		m[key] = v
	}
}

// New applies layout defaults only where the author has no explicit CSS.
func New(c, style map[string]any, fitWidth, fitHeight bool) (Plan, error) {
	raw, ok := c["layout"].(map[string]any)
	p := Plan{Mode: Mode(scalar(c["layoutMode"])), Style: style, fit: [2]bool{fitWidth, fitHeight}}
	if c["layout"] != nil && !ok {
		return p, fmt.Errorf("layout 需要映射")
	}
	if p.Mode == "" {
		p.Mode = Mode(scalar(raw["mode"]))
	}
	if p.Mode == "flow" {
		p.Mode = Flex
	} // Read existing drafts written before the rename.
	switch scalar(style["display"]) {
	case "flex":
		p.Mode = Flex
	case "grid":
		p.Mode = Grid
	}
	var size [2]int
	if value, ok := style["grid-template-areas"]; ok {
		delete(style, "grid-template-areas")
		if scalar(value) != "none" && (p.Mode == "" || p.Mode == Grid) {
			p.Mode = Grid
			var err error
			p.areas, size, err = parseAreas(scalar(value))
			if err != nil {
				return p, fmt.Errorf("grid-template-areas: %w", err)
			}
		}
	}
	if p.Mode == "" {
		p.Mode = Absolute
	}
	switch p.Mode {
	case Absolute:
		return p, nil
	case Flex:
		set(style, "display", "flex")
		if style["flex-flow"] == nil {
			set(style, "flex-direction", raw["direction"])
			set(style, "flex-wrap", raw["wrap"])
			set(style, "flex-wrap", "wrap")
		}
		set(style, "align-items", raw["align_items"])
		set(style, "align-items", "start")
		if err := p.configureSlots(raw["slots"]); err != nil {
			return p, err
		}
	case Grid:
		set(style, "display", "grid")
		for axis, key := range []string{"columns", "rows"} {
			prop := "grid-template-" + key
			spec := scalar(style[prop])
			if spec == "" {
				spec = scalar(raw[key])
			}
			if size[axis] > 0 && (spec == "" || spec == "0") {
				spec = repeat(size[axis], p.fit[axis])
			}
			if spec == "" || spec == "0" {
				continue
			}
			if n, err := strconv.Atoi(spec); err == nil {
				if n < 1 || n > 64 {
					return p, fmt.Errorf("layout.%s 需要 1～64 或轨道列表", key)
				}
				spec = repeat(n, p.fit[axis])
			}
			tracks, err := csslv.GridTracks(spec)
			if err != nil {
				return p, fmt.Errorf("%s: %w", prop, err)
			}
			if len(tracks) < size[axis] {
				return p, fmt.Errorf("%s 轨道数少于 grid-template-areas 所需的 %d", prop, size[axis])
			}
			style[prop] = spec
			p.tracks[axis] = len(tracks)
		}
	default:
		return p, fmt.Errorf("layoutMode 需要 absolute、flex 或 grid")
	}
	set(style, "justify-content", raw["justify_content"])
	set(style, "align-content", raw["align_content"])
	set(style, "justify-content", "start")
	set(style, "align-content", "start")
	if style["gap"] == nil {
		for _, key := range []string{"gap", "column_gap", "row_gap"} {
			if raw[key] != nil {
				set(style, strings.ReplaceAll(key, "_", "-"), Length(raw[key]))
			}
		}
	}
	return p, nil
}

// A nonzero slot axis sets an explicit track length. The other axis can
// expand freely. Only compact slots use native Flex track breaks.
func (p *Plan) configureSlots(value any) error {
	if value == nil {
		return nil
	}
	slots, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("layout.slots 需要包含 rows 或 columns 的映射")
	}
	compact := true
	for key, v := range slots {
		if key == "compact" {
			compact, ok = v.(bool)
			if !ok {
				return fmt.Errorf("layout.slots.compact 需要 true 或 false")
			}
			continue
		}
		if key == "column_width" || key == "row_height" {
			continue
		}
		if key != "rows" && key != "columns" {
			return fmt.Errorf("layout.slots 不支持 %s", key)
		}
		if scalar(v) == "" {
			continue
		}
		n, err := strconv.Atoi(scalar(v))
		if err != nil || n < 0 || n > 64 {
			return fmt.Errorf("layout.slots.%s 需要 0～64 的整数，留空自动扩展", key)
		}
		if key == "rows" {
			p.SlotRows = n
		} else {
			p.SlotColumns = n
		}
	}
	if p.SlotRows == 0 && p.SlotColumns == 0 {
		return nil
	}
	// Explicit breaks are applied by the native Flex layout. Width-based
	// wrapping would introduce extra lines and change the drop order.
	p.Style["flex-wrap"] = "nowrap"
	dir := scalar(p.Style["flex-direction"])
	for _, token := range strings.Fields(scalar(p.Style["flex-flow"])) {
		if token != "wrap" && token != "nowrap" {
			dir = token
		}
	}
	switch dir {
	case "", "row", "column", "row-reverse", "column-reverse":
	default:
		return fmt.Errorf("layout.slots 的 flex-direction 无效 %q", dir)
	}
	if p.SlotColumns == 0 || p.SlotRows == 0 {
		axis := "row"
		if p.SlotColumns == 0 {
			axis = "column"
		}
		if strings.HasSuffix(dir, "-reverse") {
			axis += "-reverse"
		}
		dir = axis
	}
	delete(p.Style, "flex-flow")
	if !compact {
		if dir == "" {
			dir = "row"
		}
		p.Mode, p.FixedDirection = Grid, dir
		p.Style["display"] = "grid"
		delete(p.Style, "flex-direction")
		delete(p.Style, "flex-wrap")
		p.tracks = [2]int{p.SlotColumns, p.SlotRows}
		for axis, prop := range []string{"grid-template-columns", "grid-template-rows"} {
			key := [2]string{"column_width", "row_height"}[axis]
			sizes, err := slotTracks(slots[key], p.tracks[axis])
			if err != nil {
				return fmt.Errorf("layout.slots.%s: %w", key, err)
			}
			p.slotSizes[axis] = sizes
			delete(p.Style, prop)
			if n := p.tracks[axis]; n > 0 {
				p.Style[prop] = p.trackSpec(axis, n)
			}
		}
		return nil
	}
	if dir != "" {
		p.Style["flex-direction"] = dir
	}
	return nil
}

// A scalar follows automatic expansion. A list names each physical
// track, independent of the direction in which children are placed.
func slotTracks(v any, count int) ([]string, error) {
	if scalar(v) == "" {
		return nil, nil
	}
	var tokens []string
	if list, ok := v.([]any); ok {
		for _, item := range list {
			tokens = append(tokens, scalar(item))
		}
	} else {
		tokens = strings.Fields(strings.ReplaceAll(scalar(v), ",", " "))
	}
	if len(tokens) == 0 || len(tokens) > 64 {
		return nil, fmt.Errorf("需要 1～64 个轨道尺寸")
	}
	if len(tokens) > 1 && len(tokens) != count {
		if count == 0 {
			return nil, fmt.Errorf("自动扩展方向请使用单个尺寸")
		}
		return nil, fmt.Errorf("需要 1 个统一尺寸或 %d 个独立尺寸", count)
	}
	for i, token := range tokens {
		if token == "auto" {
			continue
		}
		if strings.HasSuffix(token, "fr") {
			weight, err := csslv.GridFraction(token)
			if err != nil {
				return nil, fmt.Errorf("第 %d 项的 %w", i+1, err)
			}
			tokens[i] = strconv.Itoa(weight) + "fr"
			continue
		}
		size, err := strconv.Atoi(strings.TrimSuffix(token, "px"))
		if err != nil || size < 1 || size > 1000000 {
			return nil, fmt.Errorf("第 %d 项需要 1～1000000 的整数像素值（可带 px）、1fr～99fr 或 auto", i+1)
		}
		tokens[i] = strconv.Itoa(size) + "px"
	}
	return tokens, nil
}

// AdaptiveSlots selects the axes whose single-track items set a minimum.
// Content-sized parents and explicit sizes (including auto) use native Grid.
func (p Plan) AdaptiveSlots() (columns, rows bool) {
	if p.FixedDirection == "" {
		return false, false
	}
	return len(p.slotSizes[0]) == 0 && !p.fit[0], len(p.slotSizes[1]) == 0 && !p.fit[1]
}

func (p Plan) trackSpec(axis, count int) string {
	sizes := p.slotSizes[axis]
	switch len(sizes) {
	case 0:
		return repeat(count, p.fit[axis])
	case 1:
		return fmt.Sprintf("repeat(%d,%s)", count, sizes[0])
	default:
		return strings.Join(sizes, " ")
	}
}

func repeat(n int, fit bool) string {
	track := "1fr"
	if fit {
		track = "auto"
	}
	return fmt.Sprintf("repeat(%d,%s)", n, track)
}

var mixed = regexp.MustCompile(`^calc\(\s*(-?\d+)%\s*([+-])\s*(\d+)px\s*\)$`)

// ResolveItem reads positioning for both scene objects and virtual content.
// It consumes placement declarations before CSS style compilation.
func ResolveItem(id string, c, values map[string]any, parent Mode) (Item, error) {
	it := Item{ID: id, Absolute: parent == Absolute || c["x"] != nil || c["y"] != nil || values["left"] != nil || values["top"] != nil || values["position"] == "absolute"}
	cell, ok := c["layout_item"].(map[string]any)
	if c["layout_item"] != nil && !ok {
		return it, fmt.Errorf("layout_item 需要映射")
	}
	if v := cell["order"]; v != nil {
		n, e := strconv.Atoi(scalar(v))
		if e != nil || n < -100000 || n > 100000 {
			return it, fmt.Errorf("layout_item.order 超限")
		}
		it.Order = n
	}
	if !it.Absolute && parent == Flex {
		if styles, _ := c["styles"].(map[string]any); styles["flex_item"] != nil && (cell["align_self"] != nil || cell["justify_self"] != nil) {
			return it, fmt.Errorf("styles.flex_item 的 align-self 和 justify-self 需要 Grid 父容器。Flex 支持 order 和父级 align_items")
		}
	}
	if it.Absolute || parent != Grid {
		for _, prop := range []string{"grid-area", "grid-column", "grid-row", "justify-self", "align-self"} {
			delete(values, prop)
		}
	}
	if it.Absolute && parent != Absolute {
		values["position"] = "absolute"
	} else if parent == Grid {
		read := func(key string) string {
			v := values[key]
			delete(values, key)
			if v == nil {
				v = cell[strings.ReplaceAll(key, "-", "_")]
			}
			return scalar(v)
		}
		it.Area = read("grid-area")
		it.Column = read("grid-column")
		it.Row = read("grid-row")
		it.XAlign = read("justify-self")
		it.YAlign = read("align-self")
	}
	return it, nil
}

// ResolveBox lowers the common geometry to native CSS and scene options.
// Explicit zero is a coordinate. An absent axis defaults to 0.
func ResolveBox(id string, c, values map[string]any, parent Mode, opts []int32) (Item, error) {
	if len(opts) < 22 {
		return Item{}, fmt.Errorf("缺少场景尺寸参数")
	}
	it, err := ResolveItem(id, c, values, parent)
	if err != nil {
		return it, err
	}
	if parent == Grid {
		delete(values, "flex-grow")
	}
	if !it.Absolute {
		cell, _ := c["layout_item"].(map[string]any)
		if parent == Flex && cell["flex_grow"] != nil && values["flex-grow"] == nil {
			weight, err := strconv.Atoi(scalar(cell["flex_grow"]))
			if err != nil || weight < 0 || weight > 255 {
				return it, fmt.Errorf("layout_item.flex_grow 需要 0～255 的整数")
			}
			values["flex-grow"] = weight
		}
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if v := cell["margin_"+side]; v != nil && values["margin"] == nil {
				set(values, "margin-"+side, Length(v))
			}
		}
	}
	for i, key := range []string{"x", "y", "width", "height"} {
		if !it.Absolute && i < 2 {
			continue
		}
		prop := []string{"left", "top", "width", "height"}[i]
		v, exists := values[prop]
		if !exists {
			v = c[key]
		}
		if v == nil {
			v = []int{0, 0, 240, 140}[i]
		}
		s := Length(v)
		if i >= 2 && (s == "auto" || !exists && c[[]string{"fitWidth", "fitHeight"}[i-2]] == true) {
			opts[0] |= 1 << (i - 1)
			delete(values, prop)
			continue
		}
		if m := mixed.FindStringSubmatch(s); m != nil {
			pct, e1 := strconv.Atoi(m[1])
			offset, e2 := strconv.Atoi(m[3])
			if m[2] == "-" {
				offset = -offset
			}
			if e1 != nil || e2 != nil || pct < -1000 || pct > 1000 || offset < -100000 || offset > 100000 {
				return it, fmt.Errorf("calc 超限")
			}
			opts[0] |= 1 << (3 + i)
			opts[14+2*i] = int32(pct)
			opts[15+2*i] = int32(offset)
			delete(values, prop)
			continue
		}
		if !csslv.IsTemplate(s) && strings.ContainsAny(s, ";{}") {
			return it, fmt.Errorf("尺寸无效")
		}
		values[prop] = s
	}

	return it, nil
}
