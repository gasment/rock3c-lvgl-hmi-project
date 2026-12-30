package buttonmatrix

import (
	"fmt"
	"math"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
)

func checkedTransition(raw any, single bool) (*scene.Indicator, error) {
	if raw == nil {
		return nil, nil
	}
	block, ok := raw.(map[string]any)
	cfg, valid := block["checked"].(map[string]any)
	if !ok || len(block) != 1 || !valid || !single {
		return nil, fmt.Errorf("transition.checked 需要单选模式和动画配置映射")
	}
	a := &scene.Indicator{Duration: 250, Easing: 2, Scale: 850}
	for k, v := range cfg {
		switch k {
		case "effect":
			list, ok := v.([]any)
			if !ok {
				list = []any{v}
			}
			for _, item := range list {
				name, _ := item.(string)
				bit := map[string]int{"move": 1, "fade": 2, "scale": 4}[name]
				if bit == 0 || a.Effects&bit != 0 {
					return nil, fmt.Errorf("transition.checked.effect 仅支持不重复的 move、fade、scale")
				}
				a.Effects |= bit
			}
		case "duration":
			a.Duration, _ = v.(int)
			if a.Duration < 1 || a.Duration > 5000 {
				return nil, fmt.Errorf("transition.checked.duration 需要 1～5000 毫秒整数")
			}
		case "scale":
			n, _ := v.(float64)
			if i, ok := v.(int); ok {
				n = float64(i)
			}
			if !(n >= 0.001 && n <= 1) {
				return nil, fmt.Errorf("transition.checked.scale 需要 0.001～1")
			}
			a.Scale = int(math.Round(n * 1000))
		case "easing":
			s, _ := v.(string)
			a.Easing = slices.Index([]string{"linear", "ease-in", "ease-out", "ease-in-out"}, s)
			if a.Easing < 0 {
				return nil, fmt.Errorf("transition.checked.easing 需要 linear、ease-in、ease-out 或 ease-in-out")
			}
		default:
			return nil, fmt.Errorf("未知 transition.checked.%s", k)
		}
	}
	if a.Effects == 0 {
		return nil, fmt.Errorf("transition.checked.effect 不能为空")
	}
	return a, nil
}
