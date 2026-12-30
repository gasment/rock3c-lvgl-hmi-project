// Package slider lowers one numeric control to a native bar, slider or arc.
package slider

import (
	"fmt"
	"math"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strconv"
	"strings"
)

type obj = map[string]any

func Definition() widget.Definition {
	states := []string{"default", "pressed", "focused", "hovered", "disabled"}
	return widget.Definition{
		Type: "slider", Label: "滑动进度条", Widget: "slider", Prefix: "slider", Preview: "slider",
		Root: widget.Defaults{X: 32, Y: 32, Width: 300, Height: 20}, Nested: widget.Defaults{X: 8, Y: 8, Width: 240, Height: 20},
		Initial:    obj{"mode": "readonly", "min": 0, "max": 100, "step": 1},
		Fields:     []widget.Field{{Property: "disabled", Label: "禁用"}},
		Structures: []widget.Structure{{Property: "styles", Editor: "parts", Label: "滑条样式", Default: obj{}, Compile: compile}},
		Parts: []widget.Part{
			{Name: "track", Native: "main", Label: "轨道", States: states},
			{Name: "fill", Native: "indicator", Label: "填充", States: states},
			{Name: "knob", Native: "knob", Label: "手柄", States: states},
			{Name: "bubble", Native: "bubble", Label: "气泡", States: states},
		},
	}
}

func decimal(v any) (int, error) {
	x, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	n := math.Round(x * 1000)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x*1000-n) > 1e-6 || math.Abs(x) > math.MaxInt32 {
		return 0, fmt.Errorf("需要最多三位小数的数值")
	}
	return int(n), nil
}
func compile(ctx widget.Context) error {
	c := ctx.Config()
	var problem error
	get := func(m obj, k string, def any) any {
		if v, ok := m[k]; ok {
			return v
		}
		return def
	}
	choice := func(m obj, k string, def string, all ...string) int {
		v, _ := get(m, k, def).(string)
		i := slices.Index(all, v)
		if i < 0 {
			problem = fmt.Errorf("%s 可选 %v", k, all)
		}
		return i
	}
	flag := func(m obj, k string, def bool) bool {
		v, ok := get(m, k, def).(bool)
		if !ok {
			problem = fmt.Errorf("%s 需要布尔值", k)
		}
		return v
	}
	integer := func(m obj, k string, def, lo, hi int) int {
		v, err := strconv.Atoi(fmt.Sprint(get(m, k, def)))
		if err != nil || v < lo || v > hi {
			problem = fmt.Errorf("%s 应在 %d～%d", k, lo, hi)
		}
		return v
	}
	easing := func(m obj, k string) int {
		return choice(m, k, "ease-out", "linear", "ease-in", "ease-out", "ease-in-out")
	}
	number := func(k string, def int) int {
		v, err := decimal(get(c, k, def))
		if err != nil {
			problem = fmt.Errorf("%s %w", k, err)
		}
		return v
	}
	lo, hi, step := number("min", 0), number("max", 100), number("step", 1)
	if problem != nil {
		return problem
	}
	scale := 1000
	for scale > 1 && lo%10 == 0 && hi%10 == 0 && step%10 == 0 {
		scale /= 10
		lo /= 10
		hi /= 10
		step /= 10
	}
	if lo < math.MinInt32 || hi > math.MaxInt32 || hi <= lo || hi-lo > math.MaxInt32 || step <= 0 || step > hi-lo {
		return fmt.Errorf("需要 min < max 且 0 < step <= max-min，定点范围不得超过 int32")
	}
	s := &scene.SliderSpec{Min: lo, Max: hi, Step: step, Scale: scale,
		Writable:    choice(c, "mode", "readonly", "readonly", "readwrite") == 1,
		Orientation: choice(c, "orientation", "auto", "auto", "horizontal", "vertical", "circular"),
		Reverse:     flag(c, "reverse", false), Duration: integer(c, "anim_duration", 200, 0, 10000), Ease: easing(c, "anim_easing"),
		Realtime:      choice(c, "write_mode", "release", "release", "realtime") == 1,
		WriteInterval: integer(c, "write_interval", 100, 1, 60000), Timeout: integer(c, "sync_timeout", 3000, 1, 600000),
		TouchExtend: integer(c, "touch_extend", 12, 0, 128),
	}
	if problem != nil {
		return problem
	}
	if s.Orientation == scene.Circular {
		arc, ok := get(c, "arc", obj{}).(obj)
		if !ok {
			return fmt.Errorf("arc 需要映射")
		}
		for key := range arc {
			if !slices.Contains([]string{"start_angle", "sweep_angle", "thickness", "rounded"}, key) {
				return fmt.Errorf("未知 arc.%s", key)
			}
		}
		s.ArcStart = integer(arc, "start_angle", 135, 0, 359)
		s.ArcSweep = integer(arc, "sweep_angle", 270, 1, 360)
		s.ArcThickness = integer(arc, "thickness", 16, 1, 4096)
		s.ArcRounded = flag(arc, "rounded", true)
		if problem != nil {
			return fmt.Errorf("arc.%w", problem)
		}
	} else if _, ok := c["arc"]; ok {
		return fmt.Errorf("arc 仅适用于 orientation: circular")
	}
	if _, ok := c["value_changed_action"]; ok {
		return fmt.Errorf("请用 slide_action 配置滑动写入")
	}
	if s.Writable {
		knob, ok := get(c, "knob", obj{}).(obj)
		if !ok {
			return fmt.Errorf("knob 需要映射")
		}
		for k := range knob {
			if k != "enabled" && k != "inside" && k != "inset" {
				return fmt.Errorf("未知 knob.%s，手柄样式请放在 styles.knob", k)
			}
		}
		s.NoKnob = !flag(knob, "enabled", true)
		s.Inside = flag(knob, "inside", false)
		s.Inset = integer(knob, "inset", 0, 0, 4096)
		if s.Orientation == scene.Circular && (s.Inside || s.Inset != 0) {
			return fmt.Errorf("圆环模式不支持直线手柄行程限制，请移除 knob.inside 和 knob.inset")
		}
		b, ok := get(c, "bubble", obj{}).(obj)
		if !ok {
			return fmt.Errorf("bubble 需要映射")
		}
		for k := range b {
			if k != "enabled" && k != "gap" && k != "text" {
				return fmt.Errorf("未知 bubble.%s", k)
			}
		}
		raw := get(b, "text", "")
		if _, isMap := raw.(obj); isMap {
			src, err := ctx.TextSource(raw)
			if err != nil || src.Mode != "template" {
				return fmt.Errorf("bubble.text 需要字符串、模板或 carousel: %v", err)
			}
			raw = src.Source
		}
		text, ok := raw.(string)
		if !ok || strings.ContainsRune(text, 0) {
			return fmt.Errorf("bubble.text 需要字符串或 JS 模板")
		}
		if strings.HasPrefix(strings.TrimSpace(text), "[[[") {
			s.BubbleTemplate = true
			c["_bubbleTemplate"] = text
		} else {
			if len(text) > 1024 {
				return fmt.Errorf("bubble.text 静态文字最多 1024 字节")
			}
			s.BubbleText = text
		}
		s.Bubble = flag(b, "enabled", true)
		s.Gap = integer(b, "gap", 8, 0, 256)
	} else if _, ok := c["bubble"]; ok {
		return fmt.Errorf("只读模式不支持 bubble")
	}
	if !s.Writable {
		for _, k := range []string{"knob", "slide_action", "write_mode", "write_interval", "sync_timeout"} {
			if _, exists := c[k]; exists {
				return fmt.Errorf("只读模式不支持 %s", k)
			}
		}
		grow, ok := get(c, "grow", obj{}).(obj)
		if !ok {
			return fmt.Errorf("grow 需要映射")
		}
		for k := range grow {
			if !slices.Contains([]string{"enabled", "duration", "interval", "easing"}, k) {
				return fmt.Errorf("未知 grow.%s", k)
			}
		}
		s.Grow = flag(grow, "enabled", true)
		s.GrowDuration = integer(grow, "duration", 400, 0, 10000)
		s.Interval = integer(grow, "interval", 3000, 0, 86400000)
		s.GrowEase = easing(grow, "easing")
	} else if _, ok := c["grow"]; ok {
		return fmt.Errorf("读写模式不支持 grow")
	}
	if problem != nil {
		return problem
	}
	styles, ok := get(c, "styles", obj{}).(obj)
	if !ok {
		return fmt.Errorf("styles 需要映射")
	}
	for k := range styles {
		if k != "track" && k != "fill" && !((k == "knob" || k == "bubble") && s.Writable) {
			return fmt.Errorf("当前模式不支持 styles.%s", k)
		}
	}
	raw, ok := c["value"]
	if !ok {
		if ctx.Entity() != "" {
			raw = obj{"entity": ctx.Entity()}
		} else {
			raw = get(c, "min", 0)
		}
	}
	src, err := ctx.Source("int", raw)
	if err != nil {
		return fmt.Errorf("value: %w", err)
	}
	if src.Mode == "static" {
		v, err := decimal(src.Value)
		if err != nil {
			return fmt.Errorf("value: %w", err)
		}
		if v < lo*(1000/scale) || v > hi*(1000/scale) {
			return fmt.Errorf("value 超出范围")
		}
		src.Value = int(math.Round(float64(v) * float64(scale) / 1000))
	} else {
		src.Scale = scale
		if src.Mode == "entity" && binding.IsDynamicEntity(src.Entity) {
			src.Fallback = lo
		}
		s.Bound = true
	}
	if err = ctx.BindItem("", "value", src); err != nil {
		return err
	}
	_, s.Slide = c["slide_action"]
	ctx.SetExtension(s)
	c["_slider"] = s
	ctx.RegisterActions()
	return nil
}
