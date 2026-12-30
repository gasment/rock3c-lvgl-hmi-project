package line_chart

import (
	"fmt"
	"maps"
	"regexp"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strings"
)

func merge(v any) (obj, error) {
	out := obj{}
	if v == nil {
		return out, nil
	}
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	for _, raw := range list {
		m, ok := raw.(obj)
		if !ok {
			return nil, fmt.Errorf("样式需要属性映射或映射列表")
		}
		maps.Copy(out, m)
	}
	return out, nil
}

var numbered = regexp.MustCompile("^(point_|state_)?line_([1-9][0-9]*)$")

func groups(raw any, global bool) (map[string]obj, error) {
	m, ok := raw.(obj)
	if !ok && raw != nil {
		return nil, fmt.Errorf("styles 需要映射")
	}
	result := map[string]obj{}
	for key, v := range m {
		if global && (key == "container" || key == "flex_item") {
			continue
		}
		part := key
		if !global && numbered.MatchString(key) {
			part = strings.Split(key, "_")[0]
		}
		if !slices.Contains([]string{"point", "line", "name", "state"}, part) && !(global && part == "x_axis") {
			return nil, fmt.Errorf("不支持 styles.%s", key)
		}
		props, err := merge(v)
		if err != nil {
			return nil, fmt.Errorf("styles.%s: %w", key, err)
		}
		for prop, val := range props {
			if key == "line" && strings.HasPrefix(prop, "line_") && numbered.MatchString(prop) {
				sub, err := merge(val)
				if err != nil {
					return nil, fmt.Errorf("styles.line.%s: %w", prop, err)
				}
				for k := range sub {
					if scene.ChartCodec("line_"+k) == "" {
						return nil, fmt.Errorf("styles.line.%s 不支持 %s", prop, k)
					}
				}
				result["line."+strings.TrimPrefix(prop, "line_")] = sub
				delete(props, prop)
				continue
			}
			group := part
			if group == "x_axis" {
				group = "axis"
			}
			if scene.ChartCodec(group+"_"+prop) == "" {
				return nil, fmt.Errorf("styles.%s 不支持 %s", key, prop)
			}
		}
		if v, ok := props["font"]; ok {
			if props["font-family"] == nil {
				props["font-family"] = v
			}
			delete(props, "font")
		}
		result[key] = props
	}
	return result, nil
}

func (s *scope) style(part string, groups ...obj) {
	props := obj{}
	for _, g := range groups {
		maps.Copy(props, g)
	}
	for _, key := range slices.Sorted(maps.Keys(props)) {
		field := part + "_" + key
		s.bind(field, scene.ChartCodec(field), props[key])
	}
}
