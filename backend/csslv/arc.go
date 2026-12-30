package csslv

import (
	"fmt"
	"strings"
)

// The default track is merged into the element, where geometry and layout
// still apply. The other states and fill are paint-only virtual parts.
func arcRule(r *rule, part string) error {
	switch r.key {
	case "background", "background-color":
		if isGradient(r.value) || strings.HasPrefix(r.value, "resource(") {
			return fmt.Errorf("圆环轨道和填充仅支持纯色，不支持渐变或背景图片")
		}
		if r.value == "none" {
			r.value = "transparent"
		}
		r.key = "background-color"
		return nil
	case "transition", "animation", "opacity":
		return nil
	}
	if part == "" && !strings.HasPrefix(r.key, "border") && !strings.HasPrefix(r.key, "background") &&
		!strings.HasPrefix(r.key, "outline") && !strings.HasPrefix(r.key, "padding") && r.key != "box-shadow" {
		return nil
	}
	return fmt.Errorf("圆环轨道和填充不支持 %s，请用 arc.thickness 设置厚度、arc.rounded 设置端点", r.key)
}
