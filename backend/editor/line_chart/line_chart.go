// Package line_chart lowers Qt's numbered point slots to one native chart.
package line_chart

import (
	"fmt"
	"maps"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strconv"
	"strings"
)

type obj = map[string]any

func Definition() widget.Definition {
	points := []any{}
	for i, v := range []any{49, 38, nil, 55, 68, 64, 75} {
		points = append(points, obj{"name": fmt.Sprintf("%02d月", i+1), "value": v})
	}
	return widget.Definition{
		Type: "line_chart", Widget: "chart", Prefix: "line_chart", Label: "折线图", Preview: "line_chart",
		Root: widget.Defaults{X: 32, Y: 32, Width: 650, Height: 250}, Nested: widget.Defaults{X: 8, Y: 8, Width: 420, Height: 210},
		Initial:    obj{"show_state": true, "layout": obj{"gap": "auto"}, "styles": obj{"container": obj{"padding": "24px"}}},
		Prepare:    prepare,
		Structures: []widget.Structure{{Property: "points", Label: "折线图数据", Editor: "chart", Default: points, Compile: compile}},
	}
}

type shape struct{ points, lines int }

func (s shape) Extend(n *scene.Node) { n.Options[0] |= int32(s.points|s.lines<<8) << 16 }

func prepare(c obj, _ string) error {
	if id, ok := c["binding"].(string); ok && id != "" {
		c["entity"] = id
	}
	for _, k := range []string{"binding", "entity", "extra_styles"} {
		if _, ok := c[k].(string); c[k] != nil && !ok {
			return fmt.Errorf("%s 需要字符串", k)
		}
	}
	for _, k := range []string{"variables", "layout", "styles", "range"} {
		if _, ok := c[k].(obj); c[k] != nil && !ok {
			return fmt.Errorf("%s 需要映射", k)
		}
	}
	styles, _ := c["styles"].(obj)
	if flex, ok := styles["flex_item"]; ok {
		item, err := merge(flex)
		if err != nil {
			return err
		}
		current, ok := c["layout_item"].(obj)
		if c["layout_item"] != nil && !ok {
			return fmt.Errorf("layout_item 需要映射")
		}
		for k := range item {
			if k != "order" && k != "align-self" && k != "justify-self" {
				return fmt.Errorf("styles.flex_item 不支持 %s", k)
			}
		}
		for _, k := range []string{"align-self", "justify-self"} {
			if v, exists := item[k]; exists {
				switch v {
				case "left", "flex-start", "self-start":
					v = "start"
				case "right", "flex-end", "self-end":
					v = "end"
				case "normal":
					v = "stretch"
				}
				item[strings.ReplaceAll(k, "-", "_")] = v
				delete(item, k)
			}
		}
		maps.Copy(item, current)
		c["layout_item"] = item
	}
	if raw := styles["container"]; raw != nil {
		m, err := merge(raw)
		if err != nil {
			return err
		}
		for k, v := range m {
			if strings.HasPrefix(k, "padding") || k == "border-radius" || k == "border-width" {
				if _, err := strconv.ParseFloat(fmt.Sprint(v), 64); err == nil {
					m[k] = fmt.Sprint(v) + "px"
				}
			}
		}
		styles["container"] = m
	}
	return nil
}

func first(values ...any) any {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

type scope struct {
	ctx   widget.Context
	index int
	vars  obj
	input string
	err   error
}

func (s *scope) bind(field, codec string, v any) {
	prop := fmt.Sprintf("chart_%d_%s", s.index, field)
	if s.err != nil || v == nil {
		return
	}
	src, err := s.ctx.Source("string", v)
	if err == nil {
		if src.Mode == "static" {
			src.Value, err = csslv.Project(codec, v)
			// Static anchors are baked into the scene and not subscribed.
			if field == "value" && err == nil && src.Value != "" {
				s.vars["point_value"], _ = strconv.ParseFloat(src.Value.(string), 64)
			}
		} else {
			src.Projection = codec
			if field == "value" {
				s.input = prop
			}
			if codec == "number" || codec == "bound" || codec == "text" || strings.HasPrefix(codec, "range_") {
				src.Fallback = ""
			}
			if codec == "gap" {
				src.Fallback = "0"
			}
			if src.Mode == "template" {
				src.Variables = s.vars
				if field != "value" && s.input != "" {
					src.Input = s.input
					src.InputVariable = "point_value"
				}
			}
		}
	}
	if err == nil {
		err = s.ctx.BindItem("", prop, src)
	}
	if err != nil {
		s.err = fmt.Errorf("%s: %w", strings.Replace(field, "range_", "range.", 1), err)
	}
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	points, ok := c["points"].([]any)
	if c["points"] != nil && !ok {
		return fmt.Errorf("points 需要槽位列表")
	}
	count := len(points)
	if count == 0 {
		count = 7
	}
	if v := c["point_count"]; v != nil {
		count, _ = strconv.Atoi(fmt.Sprint(v))
	}
	if count < 1 || count > 128 || count < len(points) {
		return fmt.Errorf("point_count 需要 1～128，且不能小于 points 长度")
	}
	ids := map[int64]bool{}
	for i, raw := range points {
		p, ok := raw.(obj)
		if !ok && raw != nil {
			return fmt.Errorf("points[%d] 需要映射或 null", i)
		}
		for key := range p {
			switch key {
			case "value":
				ids[1] = true
				continue
			case "name", "show_name", "show_state", "state_display", "styles":
				continue
			}
			prefix, num, ok := strings.Cut(key, "_line_")
			id, err := strconv.ParseInt(num, 10, 54)
			if !ok || err != nil || id < 1 || strconv.FormatInt(id, 10) != num || !slices.Contains([]string{"value", "state_display", "show_state"}, prefix) {
				return fmt.Errorf("points[%d].%s 无效，折线编号需要正整数", i, key)
			}
			if prefix == "value" {
				ids[id] = true
			}
		}
	}
	if len(ids) == 0 {
		ids[1] = true
	}
	if len(ids) > 16 {
		return fmt.Errorf("最多支持 16 条折线")
	}
	lines := slices.Sorted(maps.Keys(ids))
	ctx.SetExtension(shape{count, len(lines)})
	user, _ := c["variables"].(obj)
	root := scope{ctx: ctx, vars: user}
	config, _ := c["layout"].(obj)
	root.bind("gap", "gap", config["gap"])
	var limits []float64
	for _, k := range []string{"min", "max"} {
		if x := c[k]; x != nil && strings.TrimSpace(fmt.Sprint(x)) != "" {
			if num, err := strconv.ParseFloat(fmt.Sprint(x), 64); err == nil {
				limits = append(limits, num)
			}
			root.bind(k, "bound", x)
		}
	}
	if len(limits) == 2 && limits[0] >= limits[1] {
		return fmt.Errorf("需要 min < max")
	}
	if r, ok := c["range"].(obj); ok {
		for key := range r {
			if scene.ChartCodec("range_"+key) == "" {
				return fmt.Errorf("range.%s 无效，仅支持 padding_top、padding_bottom 和 step", key)
			}
		}
		for _, key := range []string{"padding_top", "padding_bottom", "step"} {
			field := "range_" + key
			root.bind(field, scene.ChartCodec(field), r[key])
		}
	}
	global, err := groups(c["styles"], true)
	if err != nil {
		return err
	}
	root.style("axis", global["x_axis"])
	if root.err != nil {
		return root.err
	}
	for i, raw := range points {
		p, _ := raw.(obj)
		local, err := groups(p["styles"], false)
		if err != nil {
			return fmt.Errorf("points[%d]: %w", i, err)
		}
		for col, id := range lines {
			num := strconv.FormatInt(id, 10)
			suffix := "_line_" + num
			value, exists := p["value"+suffix]
			if !exists && id == 1 {
				value = p["value"]
			}
			if value == nil && (col != 0 || p["name"] == nil) {
				continue
			}
			vars := obj{}
			maps.Copy(vars, user)
			vars["point_index"], vars["line_index"] = i, id
			s := scope{ctx: ctx, index: col*count + i, vars: vars}
			vars["point_value"] = nil
			s.bind("value", "number", value)
			if col == 0 && p["name"] != nil {
				s.bind("name", "text", p["name"])
				s.bind("show_name", "switch", first(p["show_name"], c["show_name"]))
				s.style("name", global["name"], local["name"])
			}
			if value != nil {
				s.bind("state", "text", first(p["state_display"+suffix], p["state_display"]))
				s.bind("show_state", "switch", first(p["show_state"+suffix], p["show_state"], c["show_state"]))
				s.style("line", global["line"], global["line."+num], local["line"], local["line."+num], local["line_"+num])
				for _, part := range []string{"point", "state"} {
					s.style(part, global[part], local[part], local[part+suffix])
				}
			}
			if s.err != nil {
				return fmt.Errorf("points[%d] line_%d: %w", i, id, s.err)
			}
		}
	}
	return nil
}
