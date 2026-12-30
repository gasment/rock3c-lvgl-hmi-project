package csslv

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Project converts an already resolved scalar for a compound drawing
// property. The preview and LVGL receive the same canonical representation.
func Project(codec string, value any) (string, error) {
	raw := ""
	if value != nil {
		raw = fmt.Sprint(value)
	}
	if codec == "text" {
		return raw, nil
	}
	s := strings.TrimSpace(raw)
	switch codec {
	case "ambient_lux", "ambient_level":
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return "-1", nil
		}
		// Both sources share the same percentage route on every renderer.
		if codec == "ambient_lux" {
			n = 100 * math.Log(math.Min(400, math.Max(2, n))/2) / math.Log(200)
		}
		return strconv.FormatFloat(math.Min(100, n), 'f', -1, 64), nil
	case "range_padding", "range_step":
		if s == "" {
			return "", nil
		}
		percent := codec == "range_padding" && strings.HasSuffix(s, "%")
		if percent {
			s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || (codec == "range_step" && n == 0) {
			if codec == "range_step" {
				return "", fmt.Errorf("步长需要大于 0 的有限数值")
			}
			return "", fmt.Errorf("留白需要非负数值或百分比")
		}
		out := strconv.FormatFloat(n, 'g', -1, 64)
		if percent {
			out += "%"
		}
		return out, nil
	case "number", "bound":
		if s == "" {
			return "", nil
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			if codec == "number" {
				return "", nil
			}
			return "", fmt.Errorf("需要有限数值")
		}
		return strconv.FormatFloat(n, 'f', -1, 64), nil
	case "switch":
		if s == "true" {
			return "1", nil
		}
		if s == "false" {
			return "0", nil
		}
		return "", fmt.Errorf("需要布尔值")
	case "rgba":
		color, err := Convert("rgb", s)
		if err != nil {
			return "", err
		}
		alpha, err := Convert("alpha", s)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s%02x", color, alpha), nil
	case "translate":
		if !strings.HasPrefix(s, "translate") {
			return "", fmt.Errorf("仅支持 translate、translateX 或 translateY")
		}
		slots, _, err := (Dynamic{Key: "transform", Uniform: true, Name: "offset"}).Evaluate(s)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%v,%v", slots["/translate_x"].Value, slots["/translate_y"].Value), nil
	case "italic":
		if s == "italic" {
			return "1", nil
		}
		if s == "normal" {
			return "0", nil
		}
		return "", fmt.Errorf("font-style 支持 normal、italic")
	case "gap", "px", "size", "font_size":
		if codec == "gap" && (s == "auto" || s == "") {
			return "0", nil
		}
		if _, err := strconv.ParseFloat(s, 64); err == nil {
			s += "px"
		}
		key := "size"
		if codec == "px" {
			key = "px"
		}
		v, err := Convert(key, s)
		if err != nil {
			return "", err
		}
		n := v.(int)
		if codec == "gap" && (n < 1 || n > 32767) || codec == "font_size" && (n < 1 || n > 256) || codec == "size" && n > 4096 || codec == "px" && (n < -32767 || n > 32767) {
			return "", fmt.Errorf("%s 超出范围", codec)
		}
		return strconv.Itoa(n), nil
	case "font_weight", "opacity", "asset":
		v, err := Convert(codec, s)
		if err != nil {
			return "", err
		}
		return fmt.Sprint(v), nil
	}
	return "", fmt.Errorf("未知数据转换 %s", codec)
}
