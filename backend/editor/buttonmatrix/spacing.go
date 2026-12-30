package buttonmatrix

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/scene"
	"strconv"
	"strings"
)

var sides = [...]string{"top", "right", "bottom", "left"}

func edgeProperty(k, prefix string) bool {
	if k == prefix {
		return true
	}
	for _, side := range sides {
		if k == prefix+"-"+side {
			return true
		}
	}
	return false
}

func pixel(v any, negative bool) (int, error) {
	s := strings.TrimSpace(fmt.Sprint(v))
	n, err := strconv.Atoi(strings.TrimSuffix(s, "px"))
	if err != nil || n > 4096 || n < -4096 || (!negative && n < 0) {
		return 0, fmt.Errorf("无效整数像素 %q（绝对值上限 4096，padding 不能为负）", s)
	}
	return n, nil
}

// Expand each scope before applying the next so a local shorthand also replaces inherited longhands.
func edges(values map[string]any, prefix string, out *[4]int) error {
	if raw, ok := values[prefix]; ok {
		fields := strings.Fields(fmt.Sprint(raw))
		if len(fields) < 1 || len(fields) > 4 {
			return fmt.Errorf("%s 需要 1～4 个整数像素", prefix)
		}
		indices := [4][4]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}
		for i, j := range indices[len(fields)-1] {
			n, e := pixel(fields[j], prefix == "margin")
			if e != nil {
				return fmt.Errorf("%s: %w", prefix, e)
			}
			out[i] = n
		}
	}
	for i, side := range sides {
		key := prefix + "-" + side
		if v, ok := values[key]; ok {
			n, e := pixel(v, prefix == "margin")
			if e != nil {
				return fmt.Errorf("%s: %w", key, e)
			}
			out[i] = n
		}
	}
	return nil
}

func slotStyle(props map[string]any, grid bool, s *scene.ContentSlot) error {
	if err := edges(props, "margin", &s.Margin); err != nil {
		return err
	}
	for k, v := range props {
		switch {
		case edgeProperty(k, "margin"):
		case k == "align-self" || grid && k == "justify-self":
			a, err := placement(v, false)
			if err != nil {
				return err
			}
			if !grid {
				s.Cross = a + 1
			}
		case k == "position" && v == "relative":
		case k == "left" || k == "top" || k == "right" || k == "bottom":
			if _, err := pixel(v, true); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		case grid && (k == "grid-area" || k == "grid-column" || k == "grid-row") || !grid && k == "order":
		default:
			return fmt.Errorf("不支持 %s: %v", k, v)
		}
	}
	return nil
}

func relativeOffset(values map[string]any, s *scene.ContentSlot) {
	for i, pair := range [][2]string{{"left", "right"}, {"top", "bottom"}} {
		if v, ok := values[pair[0]]; ok {
			s.Offset[i], _ = pixel(v, true)
		} else if v, ok := values[pair[1]]; ok {
			n, _ := pixel(v, true)
			s.Offset[i] = -n
		}
	}
}
