package editor

import (
	"fmt"
	"maps"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strings"
)

const ToastID = "__hmi_toast"

var ToastTypes = []string{"info", "success", "warning", "error"}
var ToastPositions = []string{"top", "center", "bottom"}

type ToastConfig struct {
	Position, Mode                string
	Duration, Enter, Exit, Offset int
	OffsetX, OffsetY              int
	Icons                         [4]string
}

// ToastOffsets resolves each axis independently. Explicit zero overrides a default.
func ToastOffsets(raw map[string]any, x, y int) (int, int, error) {
	x, err := intField(raw, "offset_x", x, -1280, 1280)
	if err != nil {
		return 0, 0, err
	}
	y, err = intField(raw, "offset_y", y, -800, 800)
	return x, y, err
}

func toastMap(v any, keys ...string) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("需要映射")
	}
	for k := range m {
		if !slices.Contains(keys, k) {
			return nil, fmt.Errorf("未知字段 %s", k)
		}
	}
	return m, nil
}

type toastAxis struct {
	size, lo, hi int
	auto         bool
}

func toastDimension(raw map[string]any, key string, def, floor, limit int) (toastAxis, error) {
	var a toastAxis
	var err error
	a.auto = scalar(raw[key]) == "auto"
	if a.lo, err = intField(raw, "min_"+key, floor, 1, limit); err != nil {
		return a, err
	}
	if a.hi, err = intField(raw, "max_"+key, limit, 1, limit); err != nil {
		return a, err
	}
	if a.lo > a.hi {
		return a, fmt.Errorf("min_%s 不能超过 max_%s", key, key)
	}
	if a.auto {
		a.size = a.lo
	} else {
		if a.size, err = intField(raw, key, def, floor, limit); err != nil {
			return a, err
		}
		a.size = max(a.lo, min(a.hi, a.size))
	}
	return a, nil
}

func (b *builder) toast(src string) (item, error) {
	var out item
	raw, err := readConfig(src)
	if err != nil {
		return out, err
	}
	if v, ok := raw["toast"]; ok && len(raw) == 1 {
		raw, ok = v.(map[string]any)
		if !ok {
			return out, fmt.Errorf("toast 需要映射")
		}
	}
	_, err = toastMap(raw, "position", "mode", "duration", "offset", "offset_x", "offset_y", "width", "height", "min_width", "max_width", "min_height", "max_height", "icon_size", "styles", "types", "enterEffect", "enterDuration", "enterDistance", "enterScale", "enterDrop", "exitEffect", "exitDuration", "exitDistance", "exitScale", "exitDrop")
	if err != nil {
		return out, err
	}
	for _, id := range []string{ToastID, ToastID + "_icon", ToastID + "_text"} {
		if b.ids[id] {
			return out, fmt.Errorf("保留 ID %s", id)
		}
	}
	for k, v := range map[string]any{"position": "bottom", "mode": "replace", "enterEffect": "rise", "exitEffect": "fade", "enterDuration": 180, "exitDuration": 140} {
		if _, ok := raw[k]; !ok {
			raw[k] = v
		}
	}
	cfg := &ToastConfig{Position: scalar(raw["position"]), Mode: scalar(raw["mode"])}
	if !slices.Contains(ToastPositions, cfg.Position) || !slices.Contains([]string{"queue", "replace"}, cfg.Mode) {
		return out, fmt.Errorf("position 需要 top/center/bottom，mode 需要 queue/replace")
	}
	if cfg.Duration, err = intField(raw, "duration", 2500, 0, 600000); err != nil {
		return out, err
	}
	x, err := toastDimension(raw, "width", 420, 100, 1280)
	if err != nil {
		return out, err
	}
	y, err := toastDimension(raw, "height", 64, 32, 800)
	if err != nil {
		return out, err
	}
	w, h := x.size, y.size
	if cfg.Offset, err = intField(raw, "offset", min(40, 800-h), 0, 800-h); err != nil {
		return out, err
	}
	if cfg.OffsetX, cfg.OffsetY, err = ToastOffsets(raw, 0, 0); err != nil {
		return out, err
	}
	iconW, iconH := w, h
	if x.auto {
		iconW = x.hi
	}
	if y.auto {
		if cfg.Position != "center" {
			y.hi = min(y.hi, 800-cfg.Offset)
		}
		iconH = y.hi
	}
	size, err := intField(raw, "icon_size", min(28, iconW, iconH), 1, min(iconW, iconH))
	if err != nil {
		return out, err
	}
	styles, err := toastMap(raw["styles"], "container", "text", "image")
	if err != nil {
		return out, err
	}
	types, err := toastMap(raw["types"], ToastTypes...)
	if err != nil {
		return out, err
	}
	css := func(v any, defaults map[string]any) (string, error) {
		m, err := mergeStyles(v)
		if err != nil {
			return "", err
		}
		if m["background"] != nil {
			delete(defaults, "background-color")
		}
		maps.Copy(defaults, m)
		var buf strings.Builder
		for _, k := range slices.Sorted(maps.Keys(defaults)) {
			if slices.Contains([]string{"display", "left", "top", "width", "height", "position", "visibility", "transform", "background-image", "flex-grow", "white-space", "text-overflow", "overflow-wrap"}, k) {
				return "", fmt.Errorf("Toast 不支持样式 %s", k)
			}
			if k == "font-size" {
				defaults[k] = cssLength(defaults[k])
			}
			fmt.Fprintf(&buf, "%s:%s;", k, b.styleValue("", scalar(defaults[k])))
		}
		return buf.String(), nil
	}
	makePart := func(part, kind string, base map[string]any) (scene.Node, error) {
		id, typ := ToastID, "toast"
		if part != "container" {
			id += "_" + part
			typ += "_" + part
		}
		key := part
		if key == "icon" {
			key = "image"
		}
		style, err := css(styles[key], base)
		return scene.Node{ID: id, Type: typ, Tag: "div", Attrs: map[string]string{"data-widget": kind, "data-toast": part}, Style: style, Options: make([]int32, 27)}, err
	}
	box, err := makePart("container", "box", map[string]any{"padding": "0px 20px", "gap": "12px", "border-radius": "18px", "background-color": "#243044"})
	if err != nil {
		return out, err
	}
	box.Style += fmt.Sprintf("width:%dpx;height:%dpx;display:flex;flex-direction:row;flex-wrap:nowrap;align-items:center;justify-content:center;", w, h)
	box.Options[0] = 1 << 15
	if x.auto {
		box.Options[0] |= 2
		box.Style += fmt.Sprintf("min-width:%dpx;max-width:%dpx;", x.lo, x.hi)
	}
	if y.auto {
		box.Options[0] |= 4
		box.Style += fmt.Sprintf("min-height:%dpx;max-height:%dpx;", y.lo, y.hi)
	}
	if err = motions(raw, box.Options); err != nil {
		return out, err
	}
	cfg.Enter = int(box.Options[2])
	cfg.Exit = int(box.Options[7])
	if box.Options[1] == 0 {
		cfg.Enter = 0
	}
	if box.Options[6] == 0 {
		cfg.Exit = 0
	}
	icon, err := makePart("icon", "image", map[string]any{})
	if err != nil {
		return out, err
	}
	icon.Style += fmt.Sprintf("width:%dpx;height:%dpx;", size, size)
	label, err := makePart("text", "label", map[string]any{"text-align": "center", "color": "#ffffff"})
	if err != nil {
		return out, err
	}
	label.Style += "flex-grow:1;width:1px;"
	// Use mutually exclusive LVGL selectors on the non-interactive overlay.
	for i, name := range ToastTypes {
		spec, err := toastMap(types[name], "icon", "styles")
		if err != nil {
			return out, fmt.Errorf("%s: %w", name, err)
		}
		cfg.Icons[i] = scalar(spec["icon"])
		m, err := toastMap(spec["styles"], "container", "text")
		if err != nil {
			return out, err
		}
		state := []string{"focus_key", "checked", "edited", "disabled"}[i]
		for _, pair := range []struct {
			k string
			n *scene.Node
		}{{"container", &box}, {"text", &label}} {
			defaults := map[string]any{}
			if i > 0 && pair.k == "container" {
				defaults["background-color"] = []string{"", "#137553", "#985407", "#b83242"}[i]
			}
			s, err := css(m[pair.k], defaults)
			if err != nil {
				return out, err
			}
			if s != "" {
				pair.n.PartStyles = append(pair.n.PartStyles, scene.PartStyle{Part: "main", State: state, Style: s})
			}
		}
	}
	box.Children = []scene.Node{icon, label}
	out.node = box
	b.result.Toast = cfg
	return out, nil
}
