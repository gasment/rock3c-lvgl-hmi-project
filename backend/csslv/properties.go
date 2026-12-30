package csslv

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func split(s string, sep rune) []string {
	var out []string
	start, depth := 0, 0
	for i, c := range s {
		if c == '(' {
			depth++
		}
		if c == ')' {
			depth--
		}
		if depth == 0 && (c == sep || sep == ' ' && (c == '\n' || c == '\t')) {
			if x := strings.TrimSpace(s[start:i]); x != "" || sep == ',' {
				out = append(out, x)
			}
			start = i + 1
		}
	}
	if x := strings.TrimSpace(s[start:]); x != "" || sep == ',' {
		out = append(out, x)
	}
	return out
}
func unsupported() error { return fmt.Errorf("无已确认的原生映射") }
func (b *builder) color(prefix, v string) error {
	if e := b.value(prefix+"_color", "rgb", v); e != nil {
		return e
	}
	return b.value(prefix+"_opa", "alpha", v)
}
func (b *builder) length(prop, v string, negative, percent bool) error {
	codec := "size"
	if negative {
		codec = "px"
	}
	probe := v
	if percent && varStart.MatchString(v) {
		var err error
		probe, err = Resolve(v, b.vars, func(string) {})
		if err != nil {
			return err
		}
	}
	if percent && strings.Contains(probe, "(") {
		if q, e := mathValue(probe, 0); e == nil {
			probe = q.unit
		}
	}
	if percent && strings.HasSuffix(probe, "%") {
		codec = "pct"
		prop += "_pct"
	}
	// A percent and a pixel declaration compete for the same CSS property.
	other := strings.TrimSuffix(prop, "_pct")
	if prop == other {
		other += "_pct"
	}
	k := b.rule.state + "/" + other
	if !b.rule.wins(b.winners[k]) {
		return nil
	}
	delete(b.winners, k)
	delete(b.slots, k)
	return b.value(prop, codec, v)
}
func (b *builder) choice(prop, v, options string) error {
	i := slices.Index(strings.Fields(options), v)
	if i < 0 {
		return unsupported()
	}
	b.put(prop, "int", i)
	return nil
}
func (b *builder) apply(k, v string) error {
	if b.rule.state != "" && (k == "display" || k == "position") {
		return unsupported()
	}
	f := split(v, ' ')
	if len(f) == 0 {
		return unsupported()
	}
	switch k {
	case "overflow", "overflow-x", "overflow-y":
		if b.rule.state != "" || len(f) > 2 || k != "overflow" && len(f) != 1 {
			return unsupported()
		}
		for i, axis := range []string{"x", "y"} {
			if k != "overflow" && k != "overflow-"+axis {
				continue
			}
			if err := b.choice("overflow_"+axis, strings.ToLower(f[min(i, len(f)-1)]), "hidden clip auto scroll visible"); err != nil {
				return fmt.Errorf("溢出模式须为 hidden、clip、auto、scroll 或 visible")
			}
		}
		return nil
	case "box-sizing":
		if v == "border-box" {
			return nil
		}
	case "position":
		if v == "absolute" {
			b.put("ignore_layout", "int", 1)
			return nil
		}
	case "width", "height", "min-width", "max-width", "min-height", "max-height":
		return b.length(strings.ReplaceAll(k, "-", "_"), v, false, true)
	case "top", "left":
		return b.length(map[string]string{"top": "y", "left": "x"}[k], v, true, true)
	case "margin", "padding":
		if len(f) > 4 {
			return unsupported()
		}
		for i, side := range []string{"top", "right", "bottom", "left"} {
			idx := [][]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}[len(f)-1][i]
			if err := b.apply(k+"-"+side, f[idx]); err != nil {
				return err
			}
		}
		return nil
	case "padding-top", "padding-right", "padding-bottom", "padding-left", "margin-top", "margin-right", "margin-bottom", "margin-left":
		prop := strings.ReplaceAll(strings.Replace(k, "padding", "pad", 1), "-", "_")
		return b.length(prop, v, b.signedPadding || strings.HasPrefix(k, "margin"), false)
	case "gap":
		if len(f) > 2 {
			return unsupported()
		}
		if e := b.apply("row-gap", f[0]); e != nil {
			return e
		}
		return b.apply("column-gap", f[len(f)-1])
	case "row-gap", "column-gap":
		return b.value("pad_"+strings.TrimSuffix(k, "-gap"), "size", v)
	case "font-family":
		return b.value("font_resource", "asset", v)
	case "background-size":
		i := slices.Index([]string{"contain", "cover", "fill", "none", "scale-down", "auto", "100% 100%"}, v)
		if i < 0 {
			return unsupported()
		}
		b.put("image_fit", "int", []int{0, 1, 2, 3, 4, 3, 2}[i])
		return nil
	case "background-position":
		x, y := 50, 50
		if len(f) > 2 {
			return unsupported()
		}
		if f[0] == "top" || f[0] == "bottom" {
			if len(f) == 1 {
				f = []string{"center", f[0]}
			} else {
				f[0], f[1] = f[1], f[0]
			}
		}
		for i, s := range f {
			n := 50
			switch {
			case s == "center":
			case i == 0 && s == "left" || i == 1 && s == "top":
				n = 0
			case i == 0 && s == "right" || i == 1 && s == "bottom":
				n = 100
			case strings.HasSuffix(s, "%"):
				var err error
				n, err = strconv.Atoi(strings.TrimSuffix(s, "%"))
				if err != nil || n < 0 || n > 100 {
					return unsupported()
				}
			default:
				return unsupported()
			}
			if i == 0 {
				x = n
			} else {
				y = n
			}
		}
		b.put("image_position", "int", x*101+y)
		return nil
	case "background-repeat":
		if v == "no-repeat" {
			return nil
		}
		return unsupported()
	case "background", "background-image":
		if strings.HasPrefix(v, "resource(") || k == "background-image" && varStart.MatchString(v) {
			return b.value("bg_resource", "asset", v)
		}
		if v == "none" {
			b.put("bg_resource", "string", "none")
			b.put("bg_grad_dir", "int", 0)
			if k == "background" {
				return b.color("bg", "transparent")
			}
			return nil
		}
		if isGradient(v) {
			return b.gradient(v[16 : len(v)-1])
		}
		if k == "background" {
			b.put("bg_grad_dir", "int", 0)
			return b.color("bg", v)
		}
	case "animation", "image-animation":
		return b.animation(k, v)
	case "image-color":
		return b.value("image_tint", "image_tint", v)
	case "stroke":
		return b.color("line", v)
	case "stroke-width":
		return b.value("line_width", "size", v)
	case "stroke-linecap":
		switch v {
		case "round":
			b.put("line_rounded", "int", 1)
		case "butt":
			b.put("line_rounded", "int", 0)
		default:
			return unsupported()
		}
		return nil
	case "color", "background-color", "border-color", "outline-color", "-webkit-text-stroke-color":
		return b.color(map[string]string{"color": "text", "background-color": "bg", "border-color": "border", "outline-color": "outline", "-webkit-text-stroke-color": "text_outline_stroke"}[k], v)
	case "opacity":
		return b.value("opa_layered", "opacity", v)
	case "border", "outline":
		if v == "none" || v == "0" {
			b.put(k+"_width", "int", 0)
			return nil
		}
		if len(f) != 3 || !slices.Contains(f, "solid") {
			return unsupported()
		}
		var width, c string
		for _, a := range f {
			if a == "solid" {
				continue
			}
			probe := a
			if varStart.MatchString(a) {
				probe, _ = Resolve(a, b.vars, func(string) {})
			}
			if strings.HasSuffix(probe, "px") || probe == "0" {
				width = a
			} else {
				c = a
			}
		}
		if width == "" || c == "" {
			return unsupported()
		}
		if e := b.value(k+"_width", "size", width); e != nil {
			return e
		}
		return b.color(k, c)
	case "border-width", "outline-width", "-webkit-text-stroke-width":
		return b.value(strings.ReplaceAll(strings.TrimPrefix(k, "-webkit-"), "-", "_"), "size", v)
	case "border-style", "outline-style":
		if v == "solid" {
			return nil
		}
		if v == "none" {
			b.put(strings.TrimSuffix(k, "style")+"width", "int", 0)
			return nil
		}
	case "outline-offset":
		return b.value("outline_pad", "px", v)
	case "border-radius", "border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius":
		return b.corners(k, f)
	case "box-shadow":
		if v == "none" {
			b.put("shadow_width", "int", 0)
			b.put("shadow_opa", "int", 0)
			return nil
		}
		if len(split(v, ',')) != 1 || len(f) < 2 || len(f) > 5 || slices.Contains(f, "inset") {
			return unsupported()
		}
		isColor := func(s string) bool {
			if strings.EqualFold(s, "currentColor") {
				return true
			}
			if varStart.MatchString(s) {
				s, _ = Resolve(s, b.vars, func(string) {})
			}
			_, err := Convert("rgb", s)
			return err == nil
		}
		color := "currentColor"
		if isColor(f[0]) {
			color, f = f[0], f[1:]
		} else if isColor(f[len(f)-1]) {
			color, f = f[len(f)-1], f[:len(f)-1]
		}
		if len(f) < 2 || len(f) > 4 {
			return unsupported()
		}
		if strings.EqualFold(color, "currentColor") {
			b.put("shadow_color", "color", "currentColor")
			b.put("shadow_opa", "int", "currentColor")
		} else if e := b.color("shadow", color); e != nil {
			return e
		}
		for len(f) < 4 {
			f = append(f, "0")
		}
		for i, p := range []string{"offset_x", "offset_y", "width", "spread"} {
			codec := "px"
			if i == 2 {
				codec = "shadow_width"
			}
			if e := b.value("shadow_"+p, codec, f[i]); e != nil {
				return e
			}
		}
		return nil
	case "font-weight":
		return b.value("font_weight", "font_weight", v)
	case "font-size":
		return b.value("font_size", "size", v)
	case "letter-spacing":
		return b.value("text_letter_space", "px", v)
	case "white-space", "text-overflow", "overflow-wrap":
		prop := strings.ReplaceAll(k, "-", "_")
		return b.value(prop, prop, v)
	case "text-align":
		return b.value("text_align", "text_align", v)
	case "text-decoration", "text-decoration-line":
		return b.value("text_decor", "text_decor", v)
	case "display":
		if v == "none" {
			b.put("hidden", "int", 1)
			return nil
		}
		if v == "flex" || v == "grid" {
			b.put("hidden", "int", 0)
			return b.choice("layout", v, "none flex grid")
		}
	case "flex-direction", "flex-wrap":
		return b.choice(k, v, map[string]string{"flex-direction": "row column row-reverse column-reverse", "flex-wrap": "nowrap wrap"}[k])
	case "flex-flow":
		for _, x := range f {
			prop := "flex-direction"
			if strings.Contains(x, "wrap") {
				prop = "flex-wrap"
			}
			if e := b.apply(prop, x); e != nil {
				return e
			}
		}
		return nil
	case "flex-grow":
		return b.value("flex_grow", "int", v)
	case "justify-content", "align-items", "align-content":
		return b.choice(map[string]string{"justify-content": "flex_main_place", "align-items": "flex_cross_place", "align-content": "flex_track_place"}[k], strings.TrimPrefix(v, "flex-"), "start end center space-evenly space-around space-between")
	case "grid-template-columns", "grid-template-rows":
		tracks, err := GridTracks(v)
		if err != nil {
			return err
		}
		b.put(map[string]string{"grid-template-columns": "grid_column_dsc_array", "grid-template-rows": "grid_row_dsc_array"}[k], "resource", strings.Join(tracks, ","))
		return nil
	case "grid-row", "grid-column":
		n, span, err := GridCell(v)
		if err != nil {
			return err
		}
		prefix := "grid_cell_" + strings.TrimPrefix(k, "grid-")
		b.put(prefix+"_pos", "int", n-1)
		b.put(prefix+"_span", "int", span)
		return nil
	case "justify-self", "align-self":
		return b.choice(map[string]string{"justify-self": "grid_cell_x_align", "align-self": "grid_cell_y_align"}[k], v, "start center end stretch")
	case "transform-origin":
		if len(f) != 2 {
			return unsupported()
		}
		for i, p := range []string{"transform_pivot_x", "transform_pivot_y"} {
			if e := b.length(p, f[i], true, true); e != nil {
				return e
			}
		}
		return nil
	case "transform":
		if v == "none" {
			v = "translate(0,0)"
		}
		if len(f) != 1 || !strings.HasSuffix(v, ")") {
			return unsupported()
		}
		name, args, ok := strings.Cut(v[:len(v)-1], "(")
		if !ok {
			return unsupported()
		}
		a := split(args, ',')
		if len(a) < 1 || len(a) > 2 {
			return unsupported()
		}
		if name == "rotate" && len(a) == 1 {
			return b.value("transform_rotation", "deg", a[0])
		}
		for _, kind := range []string{"translate", "scale"} {
			if name != kind && name != kind+"X" && name != kind+"Y" {
				continue
			}
			if name != kind && len(a) != 1 {
				return unsupported()
			}
			for i, axis := range []string{"X", "Y"} {
				if name != kind && name != kind+axis {
					// A single-axis translation also resets the previous opposite axis.
					if kind == "translate" {
						if e := b.length("translate_"+strings.ToLower(axis), "0", true, true); e != nil {
							return e
						}
					}
					continue
				}
				val := a[0]
				if i == 1 && name == kind {
					if len(a) == 2 {
						val = a[1]
					} else if kind == "translate" {
						val = "0"
					}
				}
				if kind == "translate" {
					if e := b.length("translate_"+strings.ToLower(axis), val, true, true); e != nil {
						return e
					}
				} else if e := b.value("transform_scale_"+strings.ToLower(axis), "scale", val); e != nil {
					return e
				}
			}
			return nil
		}
	case "mix-blend-mode":
		switch v {
		case "normal", "multiply", "difference":
			return b.choice("blend_mode", v, "normal additive subtractive multiply difference")
		}
	}
	return unsupported()
}
func (b *builder) flow() error {
	if b.slots["/layout"].Value == 2 {
		for _, axis := range []string{"row", "column"} {
			if _, ok := b.slots["/grid_"+axis+"_dsc_array"]; !ok {
				return fmt.Errorf("grid 需要显式定义行和列")
			}
		}
		if _, ok := b.slots["/flex_cross_place"]; ok {
			return fmt.Errorf("grid 请使用子项 align-self")
		}
		for from, to := range map[string]string{"flex_main_place": "grid_column_align", "flex_track_place": "grid_row_align"} {
			if s, ok := b.slots["/"+from]; ok {
				delete(b.slots, "/"+from)
				s.Property = to
				if s.Dynamic != nil {
					s.Dynamic.Grid = true
				}
				if v, ok := s.Value.(int); ok {
					s.Value = gridAlign[v]
				}
				b.slots["/"+to] = s
			}
		}
	}
	for _, s := range b.slots {
		if s.Property != "flex-direction" && s.Property != "flex-wrap" {
			continue
		}
		prefix := s.State + "/"
		d, _ := b.slots[prefix+"flex-direction"].Value.(int)
		w, _ := b.slots[prefix+"flex-wrap"].Value.(int)
		delete(b.slots, prefix+"flex-direction")
		delete(b.slots, prefix+"flex-wrap")
		b.rule = rule{state: s.State}
		b.put("flex_flow", "int", d%2+8*(d/2)+4*w)
	}
	return nil
}

// Negative codes retain CSS corner directions until the final fill size is known.
// All other angles are clockwise millidegrees from the top (gradient.h).
var cssAngle = regexp.MustCompile(`^([+-]?(?:[0-9]*\.)?[0-9]+(?:e[+-]?[0-9]+)?)(deg|turn|rad|grad)?$`)

func gradientDirection(s string) (dir, angle int, reverse bool, err error) {
	s = strings.Join(strings.Fields(strings.ToLower(s)), " ")
	switch s {
	case "to top":
		return 1, 0, true, nil
	case "to bottom":
		return 1, 0, false, nil
	case "to right":
		return 2, 0, false, nil
	case "to left":
		return 2, 0, true, nil
	case "to bottom right", "to right bottom":
		return 3, -1, false, nil
	case "to bottom left", "to left bottom":
		return 3, -2, false, nil
	case "to top left", "to left top":
		return 3, -3, false, nil
	case "to top right", "to right top":
		return 3, -4, false, nil
	}
	m := cssAngle.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false, fmt.Errorf("双色渐变需要有效方向或角度，例如 136deg 或 to bottom right")
	}
	n, e := strconv.ParseFloat(m[1], 64)
	if e != nil || m[2] == "" && n != 0 {
		return 0, 0, false, fmt.Errorf("渐变角度无效 %s", s)
	}
	switch m[2] {
	case "turn":
		n = math.Mod(n, 1) * 360
	case "rad":
		n = math.Mod(n, 2*math.Pi) * (180 / math.Pi)
	case "grad":
		n = math.Mod(n, 400) * 0.9
	}
	angle = (int(math.Round(math.Mod(n, 360)*1000)) + 360000) % 360000
	switch angle {
	case 0, 180000:
		return 1, 0, angle == 0, nil
	case 90000, 270000:
		return 2, 0, angle == 270000, nil
	}
	return 3, angle, false, nil
}

func isGradient(v string) bool {
	return len(v) >= 17 && strings.EqualFold(v[:16], "linear-gradient(") && strings.HasSuffix(v, ")")
}

func (b *builder) gradient(args string) error {
	f := split(args, ',')
	dir, angle, reverse := 1, 0, false
	if len(f) == 3 {
		var err error
		dir, angle, reverse, err = gradientDirection(f[0])
		if err != nil {
			return err
		}
		f = f[1:]
	}
	if len(f) != 2 {
		return fmt.Errorf("linear-gradient 仅支持两个色标")
	}
	if dir == 3 {
		b.put("bg_grad_angle", "int", angle)
	}
	b.put("bg_grad_dir", "int", dir)
	b.put("bg_opa", "int", 255)
	first := 0
	for i, x := range f {
		a := split(x, ' ')
		if len(a) < 1 || len(a) > 2 {
			return unsupported()
		}
		j := i
		if reverse {
			j = 1 - i
		}
		if e := b.value([]string{"bg_color", "bg_grad_color"}[j], "rgb", a[0]); e != nil {
			return e
		}
		if e := b.value([]string{"bg_main_opa", "bg_grad_opa"}[j], "alpha", a[0]); e != nil {
			return e
		}
		stop := i * 255
		if len(a) == 2 {
			v, e := Convert("stop", a[1])
			if e != nil {
				return e
			}
			stop = v.(int)
		}
		if i == 0 {
			first = stop
		}
		stop = max(first, stop)
		if reverse {
			stop = 255 - stop
		}
		b.put([]string{"bg_main_stop", "bg_grad_stop"}[j], "int", stop)
	}
	return nil
}
