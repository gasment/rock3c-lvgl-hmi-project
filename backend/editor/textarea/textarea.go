package textarea

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strings"
)

type M = map[string]any

func Definition() widget.Definition {
	states := []string{"default", "focused", "disabled"}
	return widget.Definition{Type: "textarea", Widget: "input", Preview: "textarea", Prefix: "textarea", Label: "输入框",
		Root: widget.Defaults{X: 32, Y: 32, Width: 400, Height: 60}, Nested: widget.Defaults{X: 8, Y: 8, Width: 280, Height: 56},
		Initial: M{"placeholder": "请输入", "one_line": true, "password": false, "max_length": 128, "keyboard": M{"mode": "text", "auto_show": true, "auto_hide": true, "avoid_overlap": "auto", "enter_key": "done"}},
		Fields:  []widget.Field{{Property: "text", Label: "初始文本"}, {Property: "disabled", Label: "禁用"}},
		Prepare: prepare,
		Structures: []widget.Structure{{Property: "styles", Editor: "parts", Label: "输入框样式", Compile: compile, Default: M{
			"container":   M{"default": M{"background": "#ffffff", "border-radius": "10px", "padding": "10px", "border": "1px solid #94a3b8"}, "focused": M{"border-color": "#247ade"}},
			"text":        M{"default": M{"color": "#172033", "font-size": "20px"}},
			"placeholder": M{"default": M{"color": "#64748b"}},
			"cursor":      M{"focused": M{"border-color": "#247ade"}},
		}}},
		Parts: []widget.Part{{Name: "container", Native: "main", States: states, Label: "容器"}, {Name: "placeholder", States: states, Label: "占位文字"}, {Name: "cursor", States: states, Label: "光标"}},
	}
}

// Textarea draws its text with the main part's inherited typography.
func prepare(c M, _ string) error {
	s, _ := c["styles"].(M)
	for k := range s {
		if !slices.Contains([]string{"container", "text", "cursor", "placeholder"}, k) {
			return fmt.Errorf("未知输入框样式 %s", k)
		}
	}
	if s["text"] == nil {
		return nil
	}
	t, ok := s["text"].(M)
	if !ok {
		return fmt.Errorf("styles.text 需要状态映射")
	}
	if s["container"] == nil {
		s["container"] = M{}
	}
	m, ok := s["container"].(M)
	if !ok {
		return fmt.Errorf("styles.container 需要状态映射")
	}
	for state, raw := range t {
		values, ok := raw.(M)
		if !ok {
			return fmt.Errorf("text.%s 需要映射", state)
		}
		if m[state] == nil {
			m[state] = M{}
		}
		dst, ok := m[state].(M)
		if !ok {
			return fmt.Errorf("container.%s 需要映射", state)
		}
		for k, v := range values {
			// Align the internal label, leaving the input's own grid placement alone.
			if k == "align-self" {
				if c["one_line"] == false {
					continue // Keep the single-line preference when toggling multiline.
				}
				switch v {
				case "start", "center", "end":
				default:
					return fmt.Errorf("text.%s.align-self 需要 start、center 或 end", state)
				}
				dst["align-items"] = v
				continue
			}
			if !slices.Contains([]string{"transition", "color", "font-size", "font-family", "font-weight", "text-align", "text-decoration", "letter-spacing", "line-height"}, k) {
				return fmt.Errorf("text.%s 不支持 %s", state, k)
			}
			dst[k] = v
		}
	}
	return nil
}
func compile(ctx widget.Context) error {
	c := ctx.Config()
	kb, _ := c["keyboard"].(M)
	if c["keyboard"] != nil && kb == nil {
		return fmt.Errorf("keyboard 需要映射")
	}
	for key := range kb {
		if !slices.Contains([]string{"enabled", "mode", "auto_show", "auto_hide", "avoid_overlap", "enter_key"}, key) {
			return fmt.Errorf("未知键盘参数 %s", key)
		}
	}
	s := &scene.InputSpec{Limit: 128}
	if v, ok := c["max_length"]; ok {
		s.Limit, _ = v.(int)
	}
	if s.Limit < 1 || s.Limit > 256 {
		return fmt.Errorf("max_length 需要 1–256")
	}
	if v, ok := c["placeholder"]; ok {
		if hint, ok := v.(string); ok && !strings.HasPrefix(strings.TrimSpace(hint), "[[[") && !strings.HasPrefix(strings.TrimSpace(hint), "var(") {
			s.Hint = hint
		} else {
			src, err := ctx.TextSource(v)
			if err != nil {
				return fmt.Errorf("placeholder: %w", err)
			}
			if err = ctx.BindItem("", "input_hint", src); err != nil {
				return err
			}
		}
	}
	for i, key := range []string{"password", "one_line", "enabled", "auto_show", "auto_hide"} {
		from := c
		if i >= 2 {
			from = kb
		}
		v, has := from[key]
		flag, ok := v.(bool)
		if has && !ok {
			return fmt.Errorf("%s 需要布尔值", key)
		}
		if flag || !has && i != 0 {
			s.Flags |= 1 << i
		}
	}
	switch kb["avoid_overlap"] {
	case nil, "auto", true:
		s.Flags |= 32
	case false, "none":
	default:
		return fmt.Errorf("avoid_overlap 需要 auto/none")
	}
	for key, choices := range map[string][]string{"mode": {"text", "number", "decimal", "email", "url", "ip", "password"}, "enter_key": {"done", "next", "search", "send", "go", "newline"}} {
		if v, ok := kb[key]; ok {
			idx := slices.Index(choices, fmt.Sprint(v))
			if idx < 0 {
				return fmt.Errorf("keyboard.%s 可选 %v", key, choices)
			}
			if key == "mode" {
				s.Flags |= uint32(idx) << 6
				if idx == 6 {
					s.Flags |= 1
				}
			} else {
				s.Flags |= uint32(idx) << 9
				if idx == 5 && s.Flags&2 != 0 {
					return fmt.Errorf("newline 需要 one_line: false")
				}
			}
		}
	}
	if raw, present := c["expose_password"]; present {
		expose, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("expose_password 需要布尔值")
		}
		if expose && s.Flags&1 != 0 {
			s.Flags |= scene.InputExposePassword
		}
	}
	if s.Flags&1 != 0 && c["text"] != nil && c["text"] != "" {
		return fmt.Errorf("密码框不能预填 text，请在运行时输入")
	}
	if s.Flags&1 != 0 && s.Flags&2 == 0 {
		return fmt.Errorf("密码输入需要 one_line: true")
	}
	for i, k := range []string{"focus", "blur", "change", "submit"} {
		if c["on_"+k] != nil {
			s.Flags |= 1 << (12 + i)
		}
	}
	ctx.SetExtension(s)
	ctx.RegisterActions()
	return nil
}
