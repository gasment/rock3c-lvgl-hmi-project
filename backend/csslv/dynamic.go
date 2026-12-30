package csslv

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

func IsTemplate(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "[[[") }

type Template struct {
	Entity, Body string
	RowPath      string `json:"row_path,omitempty"`
	RowCount     int    `json:"row_count,omitempty"`
	// Retain comparability when interning projections of one CSS declaration.
	VariablesJSON string `json:"variables_json,omitempty"`
}

var rowLocal = regexp.MustCompile(`\b(item|key|index|list|eval)\b|\\u`)

// UsesRow distinguishes free row variables from property names, strings,
// comments and local bindings. Goja remains the syntax authority.
func UsesRow(value string) bool {
	body := strings.TrimSpace(value)
	if !IsTemplate(body) || len(body) < 6 || !rowLocal.MatchString(body) {
		return false
	}
	if len(body) > 16<<10 || strings.Contains(body, `\u`) {
		return true
	}
	tree, err := js.Parse(parse.NewInputString(body[3:len(body)-3]), js.Options{Inline: true})
	if err != nil {
		return true
	}
	for _, v := range tree.Scope.Undeclared {
		switch string(v.Name()) {
		case "item", "key", "index", "list", "eval":
			return true
		}
	}
	return false
}

// Extract complete declaration templates before CSS tokenization. Ignore
// quoted CSS literals and comments. A selector may match many entities.
func ExtractTemplates(sheet string, templates map[string]Template) (string, error) {
	if !strings.Contains(sheet, "[[[") {
		return sheet, nil
	}
	var out strings.Builder
	start := 0
	var quote byte
	for i := 0; i < len(sheet); i++ {
		c := sheet[i]
		if c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if strings.HasPrefix(sheet[i:], "/*") {
			end := strings.Index(sheet[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		if c != ':' {
			continue
		}
		j := i + 1
		for j < len(sheet) && strings.ContainsRune(" \t\r\n", rune(sheet[j])) {
			j++
		}
		if !strings.HasPrefix(sheet[j:], "[[[") {
			continue
		}
		end := j + 3
		for {
			next := strings.Index(sheet[end:], "]]]")
			if next < 0 {
				return "", fmt.Errorf("CSS 模板缺少结束标记 ]]]")
			}
			end += next + 3
			tail := strings.TrimLeft(sheet[end:], " \t\r\n")
			if tail == "" || tail[0] == ';' || tail[0] == '}' || strings.HasPrefix(tail, "!") {
				break
			}
			end -= 2
		}
		name := fmt.Sprintf("--hmi-js-sheet-%d", len(templates)+1)
		templates[name] = Template{Body: sheet[j:end]}
		out.WriteString(sheet[start:j])
		out.WriteString("var(" + name + ")")
		i, start = end-1, end
	}
	out.WriteString(sheet[start:])
	return out.String(), nil
}

// One declaration can drive several native properties. Its shape is fixed
// during compilation. Runtime evaluation never parses a stylesheet.
type Dynamic struct {
	Name string
	Key  string
	Template
	Signed, Uniform, Grid bool
	TranslateOnly         bool `json:",omitempty"`
	Gradient              bool `json:",omitempty"`
}

var gridAlign = [...]int{0, 2, 1, 4, 5, 6}

// The _len scene route reserves a range outside the CSS px limit (±1e6).
// Only the native style adapter knows the LVGL encoding of LV_PCT.
const PercentTag = 1 << 24

// JS and whole-value position variables can change units without changing routes.
func (d Dynamic) TaggedLengths() bool {
	return !d.Uniform && (d.Name != "" || d.Key == "transform" || d.Key == "left" || d.Key == "top")
}

func (d Dynamic) apply(b *builder, v string) error {
	switch d.Key {
	case "right", "bottom":
		if b.uniform {
			return b.length("offset_"+d.Key, v, true, false)
		}
	case "border-radius":
		if b.uniform {
			if len(split(v, ' ')) != 1 {
				return fmt.Errorf("此部件只支持统一圆角")
			}
			return b.value("radius", "size", v)
		}
	case "background":
		if v == "none" {
			v = "transparent"
		}
	case "border", "outline":
		if v == "none" || v == "0" {
			v = "0 solid transparent"
		}
	case "box-shadow":
		if v == "none" {
			v = "0 0 0 transparent"
		}
	case "align-self", "justify-self":
		if b.uniform && v == "stretch" {
			return unsupported()
		}
	}
	return b.apply(d.Key, v)
}

func (d Dynamic) Evaluate(v string) (map[string]Slot, string, error) {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, ";{}") || varStart.MatchString(v) || len(v) > 16384 {
		return nil, "", fmt.Errorf("%s 返回值无效", d.Key)
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil && v != "0" {
		switch d.Key {
		case "opacity", "font-weight", "flex-grow", "font-family", "background-image", "image-color", "color", "background-color", "background", "stroke", "border-color", "outline-color":
		default:
			v += "px"
		}
	}
	b := builder{signedPadding: d.Signed, uniform: d.Uniform, slots: map[string]Slot{}, winners: map[string]rule{}, rule: rule{key: d.Key}}
	if err := d.apply(&b, v); err != nil {
		return nil, "", fmt.Errorf("%s: %w", d.Key, err)
	}
	if d.Grid {
		for key, s := range b.slots {
			s.Value = gridAlign[s.Value.(int)]
			b.slots[key] = s
		}
	}
	if d.TranslateOnly && v != "none" && !strings.HasPrefix(v, "translate") {
		return nil, "", fmt.Errorf("transform 过渡仅支持 translate、translateX、translateY 和 none")
	}
	if d.Name != "" || d.TaggedLengths() {
		for key, s := range b.slots {
			if !strings.HasSuffix(s.Property, "_pct") {
				continue
			}
			if d.Uniform {
				return nil, "", fmt.Errorf("%s 部件尺寸和偏移只支持像素", d.Key)
			}
			delete(b.slots, key)
			s.Property = strings.TrimSuffix(s.Property, "_pct")
			s.Value = PercentTag + s.Value.(int)
			b.slots["/"+s.Property] = s
		}
	}
	if d.Key == "transform" && d.Name != "" && !d.TranslateOnly {
		for key, n := range map[string]int{"transform_rotation": 0, "transform_scale_x": 256, "transform_scale_y": 256, "translate_x": 0, "translate_y": 0} {
			if _, ok := b.slots["/"+key]; !ok {
				b.put(key, "int", n)
			}
		}
	}
	if d.Gradient {
		// Keep a fixed set of routes across changes of direction and solid/gradient
		// switches. Stale state overrides must never leak into the next fill.
		if _, ok := b.slots["/bg_color"]; !ok {
			return nil, "", fmt.Errorf("动态背景需要纯色或双色线性渐变")
		}
		for k, n := range map[string]int{"bg_grad_angle": 0, "bg_main_stop": 0, "bg_grad_stop": 255, "bg_main_opa": 255, "bg_grad_opa": 255} {
			if _, ok := b.slots["/"+k]; !ok {
				b.put(k, "int", n)
			}
		}
		if _, ok := b.slots["/bg_grad_color"]; !ok {
			b.put("bg_grad_color", "color", "#000000")
		}
	} else if d.Name != "" && d.Key == "background" && b.slots["/bg_grad_dir"].Value != 0 {
		return nil, "", fmt.Errorf("此部件的 background 模板需要纯色")
	}
	if d.Key == "font-size" {
		size, _ := b.slots["/font_size"].Value.(int)
		if size < 1 || size > 256 {
			return nil, "", fmt.Errorf("字号须为 1 至 256 像素")
		}
	}
	if d.Key == "box-shadow" && b.slots["/shadow_color"].Value == "currentColor" {
		return nil, "", fmt.Errorf("动态阴影需要明确颜色")
	}
	return b.slots, v, nil
}

// A template has no entity snapshot at save time. Pick a representative
// value to discover anchors, never to evaluate user code or seed the panel.
func sample(k string) string {
	switch k {
	case "image-color", "color", "background", "background-color", "border-color", "outline-color", "stroke", "-webkit-text-stroke-color":
		return "#000"
	case "border", "outline":
		return "0 solid transparent"
	case "box-shadow":
		return "0 0 0 transparent"
	case "font-family", "background-image", "animation", "image-animation":
		return "none"
	case "font-size":
		return "16px"
	case "font-weight":
		return "400"
	case "background-size":
		return "contain"
	case "background-position", "text-align", "align-self", "justify-self", "justify-content", "align-items", "align-content":
		return "center"
	case "white-space", "overflow-wrap":
		return "normal"
	case "text-overflow":
		return "clip"
	case "text-decoration", "text-decoration-line":
		return "none"
	case "stroke-linecap":
		return "butt"
	case "mix-blend-mode":
		return "normal"
	case "transform-origin":
		return "0 0"
	case "transform":
		return "rotate(0deg)"
	case "opacity", "flex-grow":
		return "1"
	}
	return "0px"
}

func simpleStop(s string) bool {
	words := split(s, ' ')
	return len(words) == 1 || len(words) == 2 && !varStart.MatchString(words[1])
}

func (b *builder) dynamic(r rule, templates map[string]Template, attrs map[string]string) (bool, error) {
	if !varStart.MatchString(r.value) {
		return false, nil
	}
	name := strings.TrimSuffix(strings.TrimPrefix(r.value, "var("), ")")
	t, js := templates[name]
	if r.value != "var("+name+")" {
		js = false
	}
	if strings.HasPrefix(name, "--hmi-js-sheet-") && js {
		t.Entity = attrs["data-entity"]
	}
	if js && t.VariablesJSON == "" && t.Entity != "" && t.Entity == attrs["data-entity"] {
		t.VariablesJSON = attrs["data-entity-variables"]
	}
	gradient := b.nativeBackground && r.key == "background"
	var v string
	if !js {
		// Keep existing per-component codecs for ordinary lengths, gradients,
		// colors, transforms and shadow components.
		switch r.key {
		case "background", "background-image":
			if !b.nativeBackground {
				return false, nil
			}
			// A variable can supply the complete gradient, its angle, stops,
			// or either color. Keep plain color and resource routes compact.
			if isGradient(r.value) {
				// Variable colors alone need only RGB and alpha bindings. An
				// angle or stop variable can change the order of both ends.
				args := split(r.value[16:len(r.value)-1], ',')
				if len(args) == 3 && !varStart.MatchString(args[0]) {
					args = args[1:]
				}
				if len(args) == 2 && simpleStop(args[0]) && simpleStop(args[1]) {
					return false, nil
				}
			}
			var err error
			v, err = Resolve(r.value, b.vars, func(string) {})
			if err != nil {
				return true, err
			}
			if !isGradient(v) && !(b.transitionBackground && r.key == "background" && !strings.HasPrefix(v, "resource(")) {
				return false, nil
			}
			gradient = true
		case "animation", "image-animation", "background-size", "background-position", "stroke-linecap", "mix-blend-mode", "align-self", "justify-self", "justify-content", "align-items", "align-content", "font-size":
		case "padding", "margin", "gap", "border", "outline", "box-shadow", "transform", "transform-origin", "left", "top":
			if !strings.HasPrefix(r.value, "var(") || len(split(r.value, ' ')) != 1 {
				return false, nil
			}
		default:
			return false, nil
		}
	}
	d := Dynamic{Key: r.key, Signed: b.signedPadding, Uniform: b.uniform, Gradient: gradient}
	if js {
		d.Name, d.Template = name, t
		if d.Gradient && b.solidBackground(t.Body) {
			d.Gradient = false
		}
		v = sample(r.key)
	} else if v == "" {
		var err error
		v, err = Resolve(r.value, b.vars, func(string) {})
		if err != nil {
			return true, err
		}
	}
	switch r.key {
	case "display", "position", "overflow", "overflow-x", "overflow-y", "grid-template-columns", "grid-template-rows", "grid-row", "grid-column", "flex-flow", "flex-direction", "flex-wrap", "border-style", "outline-style", "background-repeat", "box-sizing":
		return true, fmt.Errorf("布局结构或静态声明不支持动态值")
	}
	temp, _, err := d.Evaluate(v)
	if err != nil {
		return true, err
	}
	if len(temp) == 0 {
		return true, unsupported()
	}
	for _, slot := range temp {
		prop := slot.Property
		// A static direction reset on a row template would apply to the
		// shared key instead of this row, changing the state cascade.
		if prop == "bg_grad_dir" && slot.Value == 0 && !d.Gradient && d.RowPath == "" {
			b.put(prop, "int", 0)
			continue
		}
		if prop == "bg_opa" && d.Gradient && !js && isGradient(r.value) {
			// In a literal gradient wrapper transparency lives exclusively
			// on the two stops. Whole-value variables can still become solid.
			b.put(prop, "int", 255)
			continue
		}
		key := r.state + "/" + prop
		if !r.wins(b.winners[key]) {
			continue
		}
		if prop == "width" || prop == "height" || prop == "x" || prop == "y" || prop == "translate_x" || prop == "translate_y" || strings.HasPrefix(prop, "min_") || strings.HasPrefix(prop, "max_") {
			other := key + "_pct"
			if !r.wins(b.winners[other]) {
				continue
			}
			delete(b.slots, other)
			delete(b.winners, other)
		}
		slot.Page, slot.Widget, slot.State = b.page, b.id, r.state
		slot.Expr, slot.Dynamic, slot.Codec = r.value, &d, prop
		// Keep an explicit "none" on failure so a previous loop can stop.
		if prop == "anim_bg" || prop == "anim_image" {
			slot.Value = 0
		} else if js {
			slot.Value = nil
		}
		b.slots[key], b.winners[key] = slot, r
	}
	return true, nil
}
