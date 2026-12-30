package scene

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/binding"
	"strconv"
	"strings"
)

// chart_<series*count+point>_<field>. Each property is a scalar update,
// so changing one reading never retransmits the other series.
func ChartCodec(field string) string {
	switch field {
	case "value":
		return "number"
	case "name", "state":
		return "text"
	case "show_name", "show_state":
		return "switch"
	case "min", "max":
		return "bound"
	case "range_padding_top", "range_padding_bottom":
		return "range_padding"
	case "range_step":
		return "range_step"
	case "gap":
		return "gap"
	}
	group, key, ok := strings.Cut(field, "_")
	if !ok || !(group == "line" || group == "point" || group == "axis" || group == "name" || group == "state") {
		return ""
	}
	switch key {
	case "color":
		return "rgba"
	case "opacity":
		return "opacity"
	}
	switch group {
	case "line", "axis":
		if key == "width" {
			return "size"
		}
	case "point":
		if key == "border-width" || key == "size" {
			return "size"
		}
		if key == "border-color" {
			return "rgba"
		}
	case "name", "state":
		switch key {
		case "font", "font-family":
			return "asset"
		case "font-size":
			return "font_size"
		case "font-weight":
			return "font_weight"
		case "font-style":
			return "italic"
		case "letter-spacing", "margin-top", "margin-left", "margin-right":
			return "px"
		case "transform":
			return "translate"
		}
	}
	return ""
}
func IsChartFont(key string) bool {
	return strings.HasPrefix(key, "chart_") && strings.HasSuffix(key, "_font-family")
}
func checkChartRoute(w widget, d binding.Definition, assets map[string]Asset) error {
	a := d.Target
	if w.kind != "chart" || len(w.Options) != 27 || a.State != "" || a.Part != "" || d.Type != "string" {
		return fmt.Errorf("%s 无效图表属性 %s", w.ID, a.Property)
	}
	count, lines := int(w.Options[0]>>16)&255, int(w.Options[0]>>24)
	index, field, _ := strings.Cut(strings.TrimPrefix(a.Property, "chart_"), "_")
	i := number(index)
	if i < 0 || i >= count*lines || strconv.Itoa(i) != index || ChartCodec(field) == "" ||
		(strings.HasPrefix(field, "name") || field == "show_name") && i >= count ||
		(strings.HasPrefix(field, "axis_") || strings.HasPrefix(field, "range_") || field == "gap" || field == "min" || field == "max") && i != 0 {
		return fmt.Errorf("%s 无效图表位置 %s", w.ID, a.Property)
	}
	if IsChartFont(a.Property) && d.Mode == "static" && assets[fmt.Sprint(d.Value)].Kind != "font" {
		return fmt.Errorf("%s 未注册字体 ID %v", w.ID, d.Value)
	}
	return nil
}
