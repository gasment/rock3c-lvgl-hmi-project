package editor

import (
	"encoding/json"
	"fmt"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strings"
)

// SCN3 appends group, coordination mode, enter/exit delay and stagger interval.
func (b *builder) schedule(c map[string]any, n *scene.Node) error {
	opts := n.Options
	group := scalar(c["visibilityGroup"])
	mode := scalar(c["visibilityMode"])
	if mode == "" {
		mode = "independent"
	}
	code := slices.Index([]string{"independent", "exclusive", "stagger"}, mode)
	if code < 0 {
		return fmt.Errorf("visibilityMode 需要 independent、exclusive 或 stagger")
	}
	if code != 0 {
		if group == "" || len(group) > 128 {
			return fmt.Errorf("切换组需要 visibilityGroup，最多 128 字节")
		}
		if old, ok := b.modes[group]; ok && old != code {
			return fmt.Errorf("组 %s 的调度模式必须一致", group)
		}
		b.modes[group] = code
		if b.groups[group] == 0 {
			b.groups[group] = int32(len(b.groups) + 1)
		}
		opts[22] = b.groups[group]
	}
	opts[23] = int32(code)
	if err := b.navigation.record(n, c); err != nil {
		return err
	}
	for i, key := range []string{"enterDelay", "exitDelay", "staggerMs"} {
		v, err := intField(c, key, 0, 0, 10000)
		if err != nil {
			return err
		}
		opts[24+i] = int32(v)
	}
	return nil
}

func literal(v any) string { b, _ := json.Marshal(v); return string(b) }

// Nested conditions and carousel messages are compiled into a parent JS
// expression. Resolve their explicit entity in that expression's scope.
func entityExpr(key string) (string, error) {
	key = strings.TrimSpace(key)
	var id string
	switch {
	case key == binding.UnboundEntity:
		return "undefined", nil
	case strings.HasPrefix(key, "var("):
		id = "helpers.css(" + literal(key) + ")"
	case strings.HasPrefix(key, "[[["):
		if len(key) < 6 || !strings.HasSuffix(key, "]]]") {
			return "", fmt.Errorf("entity 模板缺少 ]]]")
		}
		id = "(()=>{\n" + key[3:len(key)-3] + "\n})()"
	default:
		return "states[" + literal(key) + "]", nil
	}
	return "((id)=>id==='none'?undefined:states[id])(String(" + id + ").trim())", nil
}

func visibility(v any) (binding.Source, error) {
	return widgetVisibility(v, nil)
}
func widgetVisibility(v any, slots map[[2]string]string) (binding.Source, error) {
	src := binding.Source{Type: "bool", Mode: "template", Fallback: false}
	if val, ok := v.(bool); ok {
		src.Mode = "static"
		src.Value = val
		return src, nil
	}
	count := 0
	var expr func(any, int) (string, error)
	expr = func(v any, depth int) (string, error) {
		count++
		if count > 128 || depth > 12 {
			return "", fmt.Errorf("显隐条件超限")
		}
		switch x := v.(type) {
		case bool:
			return literal(x), nil
		case string:
			x = strings.TrimSpace(x)
			if strings.HasPrefix(x, "[[[") && strings.HasSuffix(x, "]]]") && len(x) >= 6 {
				return "(function(){\n" + x[3:len(x)-3] + "\n})()", nil
			}
			if strings.HasPrefix(x, "var(") {
				return "(helpers.css(" + literal(x) + ")==='true')", nil
			}
		case map[string]any:
			if field, exists := x["carousel"]; exists {
				for k := range x {
					if k != "carousel" && k != "item" && k != "min_messages" {
						return "", fmt.Errorf("轮播显隐条件不支持 %s", k)
					}
				}
				item := scalar(x["item"])
				slot := scalar(field)
				prop, ok := slots[[2]string{slot, item}]
				if !ok {
					return "", fmt.Errorf("当前控件没有轮播槽 %s，请检查字段和按键 item", slot)
				}
				if src.Input != "" && (src.Input != prop || src.InputItem != item) {
					return "", fmt.Errorf("同一显隐条件只能引用一个轮播槽")
				}
				min, err := intField(x, "min_messages", 1, 1, 32)
				if err != nil {
					return "", err
				}
				src.Input, src.InputItem, src.InputVariable, src.CarouselInput = prop, item, "carousel_count", true
				return fmt.Sprintf("(variables.carousel_count >= %d)", min), nil
			}
			for _, k := range []string{"all", "any", "not"} {
				a, ok := x[k]
				if !ok {
					continue
				}
				if len(x) != 1 {
					return "", fmt.Errorf("组合条件需独立设置")
				}
				if k == "not" {
					s, e := expr(a, depth+1)
					return "!(" + s + ")", e
				}
				items, _ := a.([]any)
				if len(items) == 0 {
					return "", fmt.Errorf("组合条件为空")
				}
				var list []string
				for _, child := range items {
					s, e := expr(child, depth+1)
					if e != nil {
						return "", e
					}
					list = append(list, s)
				}
				return "(" + strings.Join(list, map[string]string{"all": " && ", "any": " || "}[k]) + ")", nil
			}
			if x["equals"] == nil {
				return "", fmt.Errorf("显隐规则缺少 equals")
			}
			var source string
			if key, ok := x["entity"].(string); ok && key != "" {
				ref, err := entityExpr(key)
				if err != nil {
					return "", err
				}
				source = ref + "?.state"
			}
			if key, ok := x["variable"].(string); ok {
				if csslv.Variable.MatchString(key) {
					key = "var(" + key + ")"
				}
				if source != "" || !strings.HasPrefix(key, "var(") {
					return "", fmt.Errorf("CSS 变量无效")
				}
				source = "(()=>{try{return helpers.css(" + literal(key) + ")}catch(e){return undefined}})()"
			}
			if source != "" {
				return "(String(" + source + " ?? " + literal(x["fallback"]) + ")===String(" + literal(x["equals"]) + "))", nil
			}
		}
		return "", fmt.Errorf("show_container 需要布尔值、模板或显隐条件")
	}
	code, e := expr(v, 1)
	src.Source = "[[[ return " + code + "; ]]]"
	return src, e
}

func visibilitySlots(kind string, c map[string]any) map[[2]string]string {
	var slots map[[2]string]string
	register := func(cfg map[string]any, item, field, prop string) {
		m, _ := cfg[field].(map[string]any)
		if m["carousel"] == nil {
			return
		}
		if slots == nil {
			slots = map[[2]string]string{}
		}
		slots[[2]string{field, item}] = prop
	}
	key := func(cfg map[string]any, item string) {
		for _, name := range scene.MatrixTextNames {
			register(cfg, item, name, name)
		}
	}
	switch kind {
	case "label":
		register(c, "", "text", "text")
	case "button":
		key(c, "")
	case "textarea":
		register(c, "", "placeholder", "input_hint")
	case "roller":
		register(c, "", "empty_text", "roller_empty")
	case "dynamic_buttonmatrix":
		row, _ := c["common_row"].(map[string]any)
		for i := 0; i < 64; i++ {
			key(row, fmt.Sprint(i))
		}
	case "buttonmatrix":
		rows, _ := c["rows"].([]any)
		for _, raw := range rows {
			row, _ := raw.([]any)
			for _, cell := range row {
				cfg, _ := cell.(map[string]any)
				key(cfg, scalar(cfg["id"]))
			}
		}
	}
	return slots
}
