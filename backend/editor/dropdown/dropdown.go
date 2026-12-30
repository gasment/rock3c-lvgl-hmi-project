// Package dropdown describes a native single-choice dropdown and its detached list.
package dropdown

import (
	"fmt"
	"maps"
	"slices"

	"rock3c_lvgl_hmi/backend/editor/choice"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type obj = map[string]any

func Definition() widget.Definition {
	return widget.Definition{
		Type: "dropdown", Widget: "dropdown", Prefix: "dropdown", Label: "下拉选项", Preview: "dropdown", Prepare: prepare, Scrollbar: true,
		Root: widget.Defaults{X: 32, Y: 32, Width: 220, Height: 60}, Nested: widget.Defaults{X: 8, Y: 8, Width: 200, Height: 56},
		Initial: obj{"placeholder": "请选择", "visible_rows": 5, "row_height": 44, "direction": "auto", "styles": obj{
			"container": obj{"default": obj{"background": "#ffffff", "border-radius": "14px", "padding": "0px 14px"}, "disabled": obj{"opacity": 0.5}},
			"text":      obj{"default": obj{"color": "#334155", "font-size": "20px", "text-align": "left"}},
			"symbol":    obj{"default": obj{"color": "#64748b"}, "opened": obj{"color": "#247ADE"}},
			"list":      obj{"default": obj{"background": "#ffffff", "border-radius": "14px", "padding": "6px"}},
			"items":     obj{"default": obj{"color": "#334155", "font-size": "20px"}, "pressed": obj{"background": "#e2e8f0"}, "selected": obj{"background": "#247ADE", "color": "#ffffff", "border-radius": "8px"}},
		}},
		Fields:     []widget.Field{{Property: "disabled", Label: "禁用"}},
		Structures: []widget.Structure{{Property: "options", Label: "选项", Editor: "dropdown", Default: []any{"自动", "低风", "中风", "高风"}, Compile: compile}},
		Parts: []widget.Part{
			{Name: "container", Native: "main", Label: "选择框", States: []string{"default", "pressed", "focused", "checked", "disabled"}},
			{Name: "text", Label: "当前文字", Layout: true, States: []string{"default", "pressed", "focused", "opened", "disabled"}},
			{Name: "symbol", Native: "indicator", Label: "箭头", States: []string{"default", "pressed", "focused", "checked", "disabled"}},
			{Name: "list", Native: "list", Label: "列表", States: []string{"default"}},
			{Name: "items", Native: "selected", Label: "选项", States: []string{"checked", "pressed", "checked_pressed"}},
		},
	}
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	d := &scene.DropdownSpec{CloseOnSelect: true, CloseOnOutside: true, Symbol: true, Open: c["on_open"] != nil, Close: c["on_close"] != nil}
	for _, k := range []string{"tick_sound", "infinite", "anim_duration"} {
		if _, ok := c[k]; ok {
			return fmt.Errorf("下拉选项不支持 %s", k)
		}
	}
	if v, ok := c["direction"]; ok {
		d.Direction = slices.Index([]string{"auto", "top", "bottom", "left", "right"}, fmt.Sprint(v))
		if d.Direction < 0 {
			return fmt.Errorf("direction 需要 auto、top、bottom、left 或 right")
		}
	}
	var err error
	if c["list_width"] != "auto" {
		if d.Width, err = choice.Integer(c, "list_width", 0, 1, 4096); err != nil {
			return err
		}
	}
	if d.Gap, err = choice.Integer(c, "list_gap", 4, 0, 4096); err != nil {
		return err
	}
	for k, target := range map[string]*bool{"close_on_select": &d.CloseOnSelect, "close_on_outside": &d.CloseOnOutside} {
		if raw, exists := c[k]; exists {
			if *target, exists = raw.(bool); !exists {
				return fmt.Errorf("%s 需要布尔值", k)
			}
		}
	}
	symbol, err := choice.Mapping(c, "symbol")
	if err != nil {
		return err
	}
	if err = choice.Keys(symbol, "symbol", "enabled", "closed", "opened"); err != nil {
		return err
	}
	if raw, ok := symbol["enabled"]; ok {
		if d.Symbol, ok = raw.(bool); !ok {
			return fmt.Errorf("symbol.enabled 需要布尔值")
		}
	}
	for _, k := range []string{"closed", "opened"} {
		if raw, ok := symbol[k]; ok {
			if !scene.ValidDropdownSymbol(raw) {
				return fmt.Errorf("symbol.%s 需要单个 Unicode 图标或空串", k)
			}
		}
	}
	anim, err := choice.Mapping(c, "list_animation")
	if err != nil {
		return err
	}
	if err = choice.Keys(anim, "list_animation", "enterEffect", "exitEffect", "enterDuration", "exitDuration"); err != nil {
		return err
	}
	// Match the visibility driver's wire IDs. Only effects implemented on the list are accepted.
	for k, target := range map[string]*int{"enterEffect": &d.EnterEffect, "exitEffect": &d.ExitEffect} {
		*target = 1
		if raw, ok := anim[k]; ok {
			if *target, ok = map[string]int{"none": 0, "fade": 1, "zoom": 3, "top": 6, "bottom": 7}[fmt.Sprint(raw)]; !ok {
				return fmt.Errorf("list_animation.%s 需要 none、fade、zoom、top 或 bottom", k)
			}
		}
	}
	if d.EnterDuration, err = choice.Integer(anim, "enterDuration", 150, 0, 10000); err != nil {
		return err
	}
	if d.ExitDuration, err = choice.Integer(anim, "exitDuration", 100, 0, 10000); err != nil {
		return err
	}
	return choice.Compile(ctx, &scene.RollerSpec{Height: 44, Dropdown: d})
}

// The closed label shares MAIN with the control. The detached list draws normal
// text on its own MAIN and overlays the pressed/checked row on SELECTED.
func prepare(c obj, _ string) error {
	styles, err := choice.Mapping(c, "styles")
	if err != nil {
		return err
	}
	if err = choice.Keys(styles, "styles", "container", "text", "symbol", "list", "items", "scrollbar"); err != nil {
		return err
	}
	lowered := obj{"container": obj{}, "symbol": obj{}, "list": obj{}, "items": obj{}}
	for _, group := range []string{"container", "text", "symbol", "list", "items"} {
		states, err := choice.Mapping(styles, group)
		if err != nil {
			return err
		}
		for state, raw := range states {
			values, ok := raw.(obj)
			if !ok {
				return fmt.Errorf("styles.%s.%s 需要状态样式映射", group, state)
			}
			label := "styles." + group + "." + state
			target, key := group, state
			switch group {
			case "container", "text", "symbol":
				switch state {
				case "default", "pressed", "focused", "disabled":
				case "opened":
					key = "checked"
				default:
					return fmt.Errorf("不支持状态 %s", label)
				}
				if group == "text" {
					target = "container"
				}
			case "items":
				switch state {
				case "default":
					target = "list"
				case "selected":
					key = "checked"
				case "pressed":
				case "selected_pressed":
					key = "checked_pressed"
				default:
					return fmt.Errorf("不支持状态 %s", label)
				}
			case "list":
				if state != "default" {
					return fmt.Errorf("不支持状态 %s", label)
				}
			}
			out := lowered[target].(obj)
			dst, e := choice.Mapping(out, key)
			if e != nil {
				return e
			}
			if group == "items" && state == "default" {
				values = maps.Clone(values)
				for _, k := range []string{"background", "background-color"} {
					if v, ok := values[k]; ok {
						if v != "transparent" && v != "none" {
							return fmt.Errorf("%s.%s 请改用 styles.list.default", label, k)
						}
						delete(values, k)
					}
				}
			}
			for k, v := range values {
				text, box := false, false
				switch k {
				case "font-family", "font-size", "font-weight":
					if state != "default" {
						return fmt.Errorf("%s.%s 请写在 default 中", label, k)
					}
					text = true
				case "color", "text-align", "letter-spacing", "text-decoration":
					text = true
				case "background", "background-color", "border", "border-width", "border-color", "border-radius", "border-style", "box-shadow", "outline", "outline-color", "outline-width", "outline-offset", "outline-style", "animation":
					box = true
				case "padding", "padding-top", "padding-left", "padding-bottom", "padding-right":
					box = group != "items"
				case "opacity", "transition":
					text, box = true, true
				}
				if !(text && (group == "text" || group == "symbol" || group == "items") || box && (group == "container" || group == "list" || group == "items" && state != "default")) {
					return fmt.Errorf("%s 不支持 %s", label, k)
				}
				dst[k] = v
			}
			out[key] = dst
		}
	}
	c["styles"] = lowered
	return nil
}
