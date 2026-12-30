// Package switchwidget defines a native LVGL switch. "switch" is a Go keyword.
package switchwidget

import (
	"fmt"
	"regexp"
	"strconv"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
)

const (
	defaultAnimation = 180
	defaultTimeout   = 3000
)

func Definition() widget.Definition {
	states := []string{"default", "checked", "pressed", "checked_pressed", "disabled", "checked_disabled", "focused", "hovered"}
	return widget.Definition{
		Type: "switch", Label: "开关", Prefix: "switch", Widget: "switch", Preview: "switch",
		Initial: map[string]any{"checked": false, "disabled": false, "anim_duration": defaultAnimation, "sync_timeout": defaultTimeout},
		Root:    widget.Defaults{X: 32, Y: 32, Width: 72, Height: 40},
		Nested:  widget.Defaults{X: 8, Y: 8, Width: 72, Height: 40},
		Fields: []widget.Field{
			{Property: "checked", Label: "开启", Resolve: checkedSource},
			{Property: "disabled", Label: "禁用"},
		},
		Structures: []widget.Structure{{
			Property: "styles", Label: "开关样式", Editor: "parts", Compile: compile,
			Default: map[string]any{
				"container": map[string]any{"default": map[string]any{"background": "transparent", "border-radius": "999px"}},
				"track": map[string]any{
					"default":  map[string]any{"background": "#64748b", "border-radius": "999px"},
					"checked":  map[string]any{"background": "#14b8a6"},
					"disabled": map[string]any{"background": "#475569"},
				},
				"knob": map[string]any{
					"default":  map[string]any{"background": "#ffffff", "border-radius": "999px", "padding": "-4px"},
					"pressed":  map[string]any{"padding": "-2px"},
					"disabled": map[string]any{"background": "#94a3b8"},
				},
			},
		}},
		Parts: []widget.Part{
			{Name: "container", Native: "main", Label: "容器", States: states},
			{Name: "track", Native: "indicator", Label: "轨道", States: states},
			{Name: "knob", Native: "knob", Label: "手柄", States: states},
		},
	}
}

var entityID = regexp.MustCompile(`^[a-zA-Z0-9_]+\.[a-zA-Z0-9_]+$`)

// A single explicit toggle target is also the readback source unless the
// author provided a separate binding. Never infer from templates or groups.
func checkedSource(c map[string]any) (any, bool) {
	v, ok := c["checked"]
	if _, literal := v.(bool); ok && !literal {
		return v, ok
	}
	raw := c["tap_action"]
	if list, isList := raw.([]any); isList && len(list) == 1 {
		raw = list[0]
	}
	action, _ := raw.(map[string]any)
	if action["action"] != "toggle" {
		return v, ok
	}
	target, _ := action["target"].(map[string]any)
	data, _ := action["data"].(map[string]any)
	if data == nil {
		data, _ = action["service_data"].(map[string]any)
	}
	if action["target"] != nil && (len(target) != 1 || target["entity_id"] == nil) {
		return v, ok
	}
	var id string
	for _, candidate := range []any{action["entity"], action["binding"], target["entity_id"], data["entity_id"]} {
		if candidate == nil {
			continue
		}
		s, _ := candidate.(string)
		if !entityID.MatchString(s) || id != "" && s != id {
			return v, ok
		}
		id = s
	}
	if id == "" {
		id, _ = c["entity"].(string)
	}
	if !entityID.MatchString(id) && !binding.IsDynamicEntity(id) {
		return v, ok
	}
	return map[string]any{"entity": id}, true
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	if styles, ok := c["styles"].(map[string]any); ok {
		for k := range styles {
			if k != "container" && k != "track" && k != "knob" {
				return fmt.Errorf("未知开关部件 styles.%s", k)
			}
		}
	}
	for _, spec := range []struct {
		name          string
		def, min, max int
	}{
		{"anim_duration", defaultAnimation, 0, 10000}, {"sync_timeout", defaultTimeout, 1, 600000},
	} {
		value := spec.def
		if v, ok := c[spec.name]; ok {
			n, err := strconv.Atoi(fmt.Sprint(v))
			if err != nil || n < spec.min || n > spec.max {
				return fmt.Errorf("%s 需要 %d 到 %d 毫秒", spec.name, spec.min, spec.max)
			}
			value = n
		}
		src, err := ctx.Source("int", value)
		if err != nil {
			return err
		}
		if err = ctx.BindItem("", spec.name, src); err != nil {
			return err
		}
	}
	return nil
}
