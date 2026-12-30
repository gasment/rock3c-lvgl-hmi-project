// Package csslv compiles CSS to native LVGL slots at save time.
package csslv

import (
	"fmt"
	"github.com/mazznoer/csscolorparser"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var Variable = regexp.MustCompile("^--[a-zA-Z0-9_-\\x{0080}-\\x{10ffff}]+$")
var varStart = regexp.MustCompile("(?i)var\\(")

// Track missing names too. Adding one later must invalidate a fallback.
func Resolve(src string, vars map[string]string, read func(string)) (string, error) {
	budget := 256
	active := map[string]bool{}
	var expand func(string, int) (string, error)
	expand = func(s string, depth int) (string, error) {
		if depth > 32 || len(s) > 16384 {
			return "", fmt.Errorf("CSS 变量展开超限")
		}
		var b strings.Builder
		for {
			idx := varStart.FindStringIndex(s)
			if idx == nil {
				break
			}
			budget--
			if budget < 0 {
				return "", fmt.Errorf("CSS 变量引用过多")
			}
			b.WriteString(s[:idx[0]])
			s = s[idx[1]:]
			end, comma, n := -1, -1, 0
			for i, c := range s {
				if c == '(' {
					n++
				}
				if c == ')' {
					if n == 0 {
						end = i
						break
					}
					n--
				}
				if c == ',' && n == 0 && comma < 0 {
					comma = i
				}
			}
			if end < 0 {
				return "", fmt.Errorf("var() 缺少右括号")
			}
			key := s[:end]
			if comma >= 0 {
				key = s[:comma]
			}
			key = strings.TrimSpace(key)
			if !Variable.MatchString(key) {
				return "", fmt.Errorf("CSS 变量名无效 %q", key)
			}
			read(key)
			raw, ok := vars[key]
			var v string
			var err error
			if ok && !active[key] {
				active[key] = true
				v, err = expand(raw, depth+1)
				delete(active, key)
			} else {
				err = fmt.Errorf("CSS 变量未定义或循环引用 %s", key)
			}
			if err != nil && comma >= 0 {
				v, err = expand(strings.TrimSpace(s[comma+1:end]), depth+1)
			}
			if err != nil {
				return "", err
			}
			b.WriteString(v)
			if b.Len() > 16384 {
				return "", fmt.Errorf("CSS 变量展开过长")
			}
			s = s[end+1:]
		}
		if b.Len()+len(s) > 16384 {
			return "", fmt.Errorf("CSS 变量展开过长")
		}
		b.WriteString(s)
		return b.String(), nil
	}
	return expand(src, 0)
}

var AssetID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")

func Convert(codec, s string) (any, error) {
	s = strings.TrimSpace(s)
	switch codec {
	case "radius_tl", "radius_tr", "radius_br", "radius_bl":
		parts := split(s, ' ')
		if len(parts) < 1 || len(parts) > 4 {
			return nil, fmt.Errorf("圆角变量需要 1～4 个长度")
		}
		var lengths [4]any
		for i, v := range parts {
			length, err := Convert("size", v)
			if err != nil {
				return nil, err
			}
			lengths[i] = length
		}
		for corner, prop := range cornerProps {
			if prop == codec {
				return lengths[cornerOrder[len(parts)-1][corner]], nil
			}
		}
		return nil, fmt.Errorf("无效圆角属性 %s", codec)
	case "white_space", "text_overflow", "overflow_wrap":
		names := []string{"normal", "nowrap"}
		if codec == "text_overflow" {
			names = []string{"clip", "ellipsis", "scroll", "scroll-circular"}
		}
		if codec == "overflow_wrap" {
			names = []string{"normal", "anywhere"}
		}
		for i, name := range names {
			if s == name {
				return i + 1, nil
			}
		}
		return nil, fmt.Errorf("%s 可选 %s", strings.ReplaceAll(codec, "_", "-"), strings.Join(names, "、"))
	case "text_align":
		for i, name := range []string{"auto", "left", "center", "right"} {
			if s == name {
				return i, nil
			}
		}
		return nil, unsupported()
	case "text_decor":
		if s == "" {
			return nil, unsupported()
		}
		mask := 0
		for _, line := range strings.Fields(s) {
			switch line {
			case "none":
			case "underline":
				mask |= 1
			case "line-through":
				mask |= 2
			default:
				return nil, unsupported()
			}
		}
		return mask, nil
	case "font_weight":
		switch strings.ToLower(s) {
		case "normal":
			return 400, nil
		case "bold":
			return 700, nil
		}
		w, err := strconv.Atoi(s)
		if err != nil || w < 1 || w > 1000 {
			return nil, fmt.Errorf("font-weight 需要 normal、bold 或 1–1000 的整数")
		}
		return w, nil
	case "shadow_width":
		// LVGL reserves width zero for disabling the shadow.
		width, err := Convert("size", s)
		if err == nil && width == 0 {
			return 1, nil
		}
		return width, err
	case "rate":
		v, e := strconv.ParseFloat(s, 64)
		if e != nil || math.IsNaN(v) || v < 0 || v > 16 {
			return nil, fmt.Errorf("无效播放速率")
		}
		return int(math.Round(v * 1000)), nil
	case "asset":
		if strings.HasPrefix(s, "resource(") && strings.HasSuffix(s, ")") {
			s = strings.TrimSpace(s[9 : len(s)-1])
		}
		if !AssetID.MatchString(s) {
			return nil, fmt.Errorf("资源只能引用已注册 ID，收到 %q", s)
		}
		return s, nil
	case "":
		return s, nil
	case "image_tint":
		// One signed wire value keeps RGB, opacity and reset atomic. Reserve
		// zero for the original asset and canonicalize zero-alpha to 1.
		if strings.EqualFold(s, "none") {
			return 0, nil
		}
		c, e := csscolorparser.Parse(s)
		if e != nil {
			return nil, e
		}
		r, g, b, a := c.RGBA255()
		if a == 0 {
			return 1, nil
		}
		return int(int32(uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b))), nil
	case "rgb", "alpha":
		c, e := csscolorparser.Parse(s)
		if e != nil {
			return nil, e
		}
		r, g, b, a := c.RGBA255()
		if codec == "alpha" {
			return int(a), nil
		}
		return fmt.Sprintf("#%02x%02x%02x", r, g, b), nil
	case "px", "size", "pct", "int", "scale", "deg", "stop", "opacity":
		if strings.Contains(s, "(") {
			q, e := mathValue(s, 0)
			if e != nil {
				return nil, e
			}
			s = strconv.FormatFloat(q.n, 'f', -1, 64) + q.unit
		}
		unit := map[string]string{"px": "px", "size": "px", "deg": "deg", "stop": "%", "pct": "%"}[codec]
		if codec == "opacity" && strings.HasSuffix(s, "%") {
			unit = "%"
		}
		if unit != "" && s != "0" && !strings.HasSuffix(s, unit) {
			return nil, fmt.Errorf("需要 %s 单位 %s", unit, s)
		}
		v, e := strconv.ParseFloat(strings.TrimSuffix(s, unit), 64)
		if e != nil || math.IsNaN(v) || math.Abs(v) > 1e6 {
			return nil, fmt.Errorf("数值无效 %s", s)
		}
		switch codec {
		case "size":
			if v < 0 {
				return nil, fmt.Errorf("尺寸不能为负")
			}
		case "int":
			if v < 0 || v > 255 || v != math.Trunc(v) {
				return nil, fmt.Errorf("需要 0..255 整数")
			}
		case "pct":
			if math.Trunc(v) != v || math.Abs(v) > 1000 {
				return nil, fmt.Errorf("百分比超限")
			}
		case "scale":
			if v <= 0 || v > 32 {
				return nil, fmt.Errorf("缩放超限")
			}
			v *= 256
		case "deg":
			v *= 10
		case "stop", "opacity":
			if unit == "%" {
				v /= 100
			}
			if v < 0 || v > 1 {
				return nil, fmt.Errorf("比例超限")
			}
			v *= 255
		}
		return int(math.Round(v)), nil
	}
	return nil, fmt.Errorf("未知转换类型 %s", codec)
}
