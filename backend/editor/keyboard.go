package editor

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"maps"
	"rock3c_lvgl_hmi/backend/editor/layout"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
)

// Normalize key surfaces into native LV_PART_ITEMS. Each indicator is a
// native dot whose CHECKED and DISABLED selectors mean filled and invalid.
func keyStyles(c map[string]any) error {
	s, _ := c["styles"].(map[string]any)
	for k := range s {
		if k != "container" && k != "items" && k != "indicator" {
			return fmt.Errorf("未知键盘样式 %s", k)
		}
	}
	if v, exists := s["indicator"]; exists {
		dots, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("indicator 需要状态映射")
		}
		for key, state := range map[string]string{"filled": "checked", "error": "disabled"} {
			if v, ok := dots[key]; ok {
				dots[state] = v
				delete(dots, key)
			}
		}
	}
	if s["items"] == nil {
		return nil
	}
	groups, ok := s["items"].(map[string]any)
	if !ok {
		return fmt.Errorf("items 需要映射")
	}
	out := map[string]any{}
	for _, name := range []string{"container", "text"} {
		raw, exists := groups[name]
		if !exists {
			continue
		}
		states, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("items.%s 需要状态映射", name)
		}
		for state, r := range states {
			v, err := mergeStyles(r)
			if err != nil {
				return err
			}
			if out[state] == nil {
				out[state] = map[string]any{}
			}
			dst := out[state].(map[string]any)
			for _, key := range []string{"font-family", "font-weight"} {
				if val, ok := v[key]; ok {
					if state != "default" {
						return fmt.Errorf("%s 仅支持默认态", key)
					}
					if c["style"] == nil {
						c["style"] = map[string]any{}
					}
					base, err := mergeStyles(c["style"])
					if err != nil {
						return err
					}
					base[key] = val
					c["style"] = base
					delete(v, key)
				}
			}
			maps.Copy(dst, v)
		}
	}
	for k := range groups {
		if k != "container" && k != "text" {
			return fmt.Errorf("items 只支持 container 和 text")
		}
	}
	s["items"] = out
	return nil
}
func (b *builder) keyboard(src string) (item, error) {
	const id = "__hmi_keyboard"
	var empty item
	if b.ids[id] {
		return empty, fmt.Errorf("保留 ID %s", id)
	}
	raw, err := readConfig(src)
	if err != nil {
		return empty, err
	}
	if raw["keyboard"] != nil && len(raw) == 1 {
		var ok bool
		raw, ok = raw["keyboard"].(map[string]any)
		if !ok {
			return empty, fmt.Errorf("keyboard 需要映射")
		}
	}
	for k := range raw {
		if !slices.Contains([]string{"height", "layout", "enterEffect", "exitEffect", "enterDuration", "exitDuration", "popover", "repeat_delay", "repeat_interval", "styles"}, k) {
			return empty, fmt.Errorf("不支持 %s", k)
		}
	}
	if v := raw["layout"]; v != nil && v != "qwerty" {
		return empty, fmt.Errorf("layout 仅支持 qwerty")
	}
	delete(raw, "layout")
	h, err := intField(raw, "height", 340, 160, 600)
	if err != nil {
		return empty, err
	}
	delay, err := intField(raw, "repeat_delay", 400, 120, 2000)
	if err != nil {
		return empty, err
	}
	interval, err := intField(raw, "repeat_interval", 60, 25, 500)
	if err != nil {
		return empty, err
	}
	spec := &scene.InputSpec{Limit: h, RepeatDelay: delay, RepeatInterval: interval}
	switch raw["popover"] {
	case nil, true:
		spec.Flags = 1
	case false:
	default:
		return empty, fmt.Errorf("popover 需要布尔值")
	}
	for k, v := range map[string]any{"enterEffect": "bottom", "exitEffect": "bottom", "enterDuration": 220, "exitDuration": 180, "enterDistance": h, "exitDistance": h} {
		if raw[k] == nil {
			raw[k] = v
		}
	}
	raw["layer"] = "top"
	raw["width"] = "100%"
	raw["height"] = h
	raw["y"] = 800 - h
	if s, _ := raw["styles"].(map[string]any); s["indicator"] != nil {
		return empty, fmt.Errorf("indicator 仅适用于加密数字密码键盘")
	}
	if err := keyStyles(raw); err != nil {
		return empty, err
	}
	data, err := yaml.Marshal(raw)
	if err != nil {
		return empty, err
	}
	d := widget.Definition{Type: "softkeyboard", Widget: "softkeyboard", Structures: []widget.Structure{{Compile: func(ctx widget.Context) error { ctx.SetExtension(spec); return nil }}}, Parts: []widget.Part{{Name: "items", States: []string{"default", "pressed", "disabled"}}}}
	return b.lowerWidget(d, Element{Type: d.Type, ID: id, YAML: string(data)}, "", 1, layout.Absolute)
}
