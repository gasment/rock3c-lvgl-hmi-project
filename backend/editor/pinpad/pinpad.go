package pinpad

import (
	"fmt"
	"regexp"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type M = map[string]any

var ID = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")

func Definition() widget.Definition {
	return widget.Definition{Type: "pinpad", Widget: "pinpad", Preview: "pinpad", Prefix: "pinpad", Label: "加密数字密码键盘",
		Root: widget.Defaults{X: 32, Y: 32, Width: 360, Height: 460}, Nested: widget.Defaults{X: 8, Y: 8, Width: 320, Height: 400},
		Initial: M{"password_id": "admin", "length": 6, "auto_submit": true, "clear_on_error": true},
		Fields:  []widget.Field{{Property: "disabled", Label: "禁用"}},
		Structures: []widget.Structure{{Property: "styles", Editor: "parts", Label: "数字键盘样式", Compile: compile, Default: M{
			"container": M{"background": "#e2e8f0", "border-radius": "16px", "padding": "12px", "gap": "8px"},
			"indicator": M{"default": M{"background": "#94a3b8"}, "filled": M{"background": "#247ade"}, "error": M{"background": "#dc2626"}},
			"items":     M{"container": M{"default": M{"background": "#ffffff", "border-radius": "12px"}, "pressed": M{"background": "#bfdbfe"}}, "text": M{"default": M{"color": "#172033", "font-size": "24px"}}},
		}}},
		Parts: []widget.Part{{Name: "items", States: []string{"default", "pressed", "disabled"}, Label: "键帽"}, {Name: "indicator", States: []string{"default", "checked", "disabled"}, Label: "指示点"}},
	}
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	id, _ := c["password_id"].(string)
	if !ID.MatchString(id) {
		return fmt.Errorf("需要有效的 password_id")
	}
	if _, ok := c["password"]; ok {
		return fmt.Errorf("请在键盘管理设置密码")
	}
	if c["tap_action"] != nil || c["hold_action"] != nil {
		return fmt.Errorf("密码键盘仅支持 on_success 和 on_error")
	}
	s := &scene.InputSpec{Limit: 6}
	if v, ok := c["length"]; ok {
		s.Limit, _ = v.(int)
	}
	if s.Limit < 4 || s.Limit > 12 {
		return fmt.Errorf("length 需要 4–12 位")
	}
	for i, k := range []string{"auto_submit", "clear_on_error"} {
		v, has := c[k]
		flag, ok := v.(bool)
		if has && !ok {
			return fmt.Errorf("%s 需要布尔值", k)
		}
		if !has || flag {
			s.Flags |= 1 << i
		}
	}
	ctx.SetExtension(s)
	ctx.RegisterActions()
	return nil
}
