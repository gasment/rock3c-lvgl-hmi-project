package editor

import (
	"fmt"
	"math"
	"rock3c_lvgl_hmi/backend/binding"
	"strconv"
	"strings"
)

func (b *builder) animation(c map[string]any, id string) error {
	return b.itemAnimation(c, id, "")
}
func (b *builder) itemAnimation(c map[string]any, id, item string) error {
	raw, ok := c["animation"]
	if !ok {
		return nil
	}
	a, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("%s animation 需要映射", id)
	}
	if autoplay, exists := a["autoplay"]; exists {
		if _, dup := a["playing"]; dup {
			return fmt.Errorf("%s animation.autoplay 与 playing 不能重复设置", id)
		}
		if _, ok := autoplay.(bool); !ok {
			return fmt.Errorf("%s animation.autoplay 需要布尔值", id)
		}
	}
	count := 0
	for _, key := range []string{"enabled", "playing", "speed", "start_frame", "loop", "hidden_behavior"} {
		v, ok := a[key]
		if key == "playing" && !ok {
			v, ok = a["autoplay"]
		}
		if !ok {
			continue
		}
		count++
		s := binding.Source{Type: "int", Mode: "static", Value: v}
		bad := fmt.Errorf("%s animation.%s 配置无效", id, key)
		str := strings.TrimSpace(scalar(v))
		switch key {
		case "enabled", "playing", "speed":
			if key != "speed" {
				s.Type = "bool"
			}
			if ref, ok := v.(map[string]any); ok && key != "speed" {
				if !bindEntity(&s, ref) {
					return bad
				}
			} else if strings.HasPrefix(str, "[[[") && strings.HasSuffix(str, "]]]") {
				s.Mode = "template"
				s.Source = str
				s.Value = nil
				s.Entity = scalar(c["entity"])
				if key == "speed" {
					s.Source = "[[[ return Math.round(1000*(function(){\n" + str[3:len(str)-3] + "\n})()); ]]]"
				}
			} else if strings.HasPrefix(str, "var(") {
				s.Mode = "css"
				s.Source = str
				s.Value = nil
				if key == "speed" {
					s.Path = "rate"
				}
			} else if key != "speed" {
				if _, ok := v.(bool); !ok {
					return bad
				}
			} else {
				x, e := strconv.ParseFloat(str, 64)
				if e != nil || math.IsNaN(x) || x < 0 || x > 16 {
					return bad
				}
				s.Value = int(math.Round(x * 1000))
			}
		case "start_frame":
			n, ok := v.(int)
			if !ok || n < 0 || n > 3599 {
				return bad
			}
		case "loop":
			switch v {
			case true:
				s.Value = 0
			case false:
				s.Value = 1
			case "auto":
				s.Value = -1
			default:
				n, ok := v.(int)
				if !ok || n < 1 || n > 100000 {
					return bad
				}
			}
		case "hidden_behavior":
			n, ok := map[string]int{"pause": 0, "restart": 1, "continue": 2}[str]
			if !ok {
				return bad
			}
			s.Value = n
		}
		if s.Type == "bool" && s.Mode != "static" {
			s.Fallback = false
		}
		if item != "" {
			b.bindItem(id, item, "animation_"+key, s)
		} else {
			b.bind(id, "animation_"+key, s)
		}
	}
	if count != len(a) {
		return fmt.Errorf("%s animation 有未知配置项", id)
	}
	return nil
}
