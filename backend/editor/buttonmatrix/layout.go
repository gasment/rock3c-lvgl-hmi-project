package buttonmatrix

import (
	"fmt"
	"maps"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"slices"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/layout"
	"rock3c_lvgl_hmi/backend/scene"
)

var alignNames = []string{"start", "center", "end", "space-between", "space-around", "space-evenly"}

func placement(v any, distributed bool) (int, error) {
	name := strings.TrimPrefix(fmt.Sprint(v), "flex-")
	a := slices.Index(alignNames, name)
	if a < 0 || (!distributed && a > 2) {
		return 0, fmt.Errorf("不支持对齐值 %q", name)
	}
	return a, nil
}
func gapPx(v any) (int, error) {
	n, e := strconv.Atoi(strings.TrimSuffix(fmt.Sprint(v), "px"))
	if e != nil || n < 0 || n > 1024 {
		return 0, fmt.Errorf("间距需要 0～1024 整数像素")
	}
	return n, nil
}

func compileContentLayout(cfg map[string]any, keys []keyRef, bm *scene.ButtonMatrix) error {
	styles, _ := cfg["styles"].(map[string]any)
	items, _ := styles["items"].(map[string]any)
	raw, has := items["layout"]
	if !has && slices.ContainsFunc(keys, func(key keyRef) bool { return key.raw["line"] != nil }) {
		raw, has = map[string]any{"display": "flex", "gap": "8px"}, true
	}
	if !has {
		for _, key := range keys {
			if key.raw["layout_item"] != nil || matrixtext.HasExtra(key.raw) {
				return fmt.Errorf("按键 %s 请先设置共享布局模板（flex 或 grid）", key.id)
			}
		}
		return nil
	}
	input, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("需要 CSS 映射")
	}
	style := maps.Clone(input)
	if style["display"] != "flex" && style["display"] != "grid" {
		return fmt.Errorf("display 需要 flex 或 grid")
	}
	if cfg["content"] != nil {
		return fmt.Errorf("请移除旧 content 排版")
	}
	for k := range style {
		switch k {
		case "display", "gap", "column-gap", "row-gap", "align-items", "justify-content", "align-content":
		case "grid-template-areas", "grid-template-columns", "grid-template-rows", "justify-items":
			if style["display"] == "flex" {
				return fmt.Errorf("flex 不支持 %s", k)
			}
		case "flex-direction", "flex-wrap", "flex-flow":
			if style["display"] != "flex" {
				return fmt.Errorf("grid 不支持 %s", k)
			}
		default:
			return fmt.Errorf("不支持 %s", k)
		}
	}
	if flow, ok := style["flex-flow"]; ok {
		for _, v := range strings.Fields(fmt.Sprint(flow)) {
			prop := "flex-direction"
			if strings.Contains(v, "wrap") {
				prop = "flex-wrap"
			}
			if style[prop] != nil {
				return fmt.Errorf("flex-flow 重复指定 %s", prop)
			}
			style[prop] = v
		}
	}
	for k, v := range map[string]string{"align-items": "center", "justify-items": "center", "justify-content": "center", "align-content": "center", "flex-direction": "row", "flex-wrap": "nowrap"} {
		if style[k] == nil {
			style[k] = v
		}
	}
	plan, err := layout.New(nil, style, false, false)
	if err != nil {
		return err
	}
	l := &scene.ContentLayout{}
	bm.Layout = l
	switch plan.Mode {
	case layout.Flex:
		l.Direction = slices.Index([]string{"row", "column", "row-reverse", "column-reverse"}, fmt.Sprint(style["flex-direction"]))
		if l.Direction < 0 {
			return fmt.Errorf("flex-direction 无效")
		}
		if style["flex-wrap"] != "nowrap" && style["flex-wrap"] != "wrap" {
			return fmt.Errorf("flex-wrap 无效")
		}
		l.Wrap = style["flex-wrap"] == "wrap"
	case layout.Grid:
		l.Direction = 4
	default:
		return fmt.Errorf("display 需要 flex 或 grid")
	}
	for i, k := range []string{"justify-content", "align-content", "align-items"} {
		l.Align[i], err = placement(style[k], i != 2)
		if err != nil {
			return err
		}
	}
	if v := style["gap"]; v != nil {
		f := strings.Fields(fmt.Sprint(v))
		if len(f) < 1 || len(f) > 2 {
			return fmt.Errorf("gap 需要一至两个间距")
		}
		for i, s := range []string{f[len(f)-1], f[0]} {
			l.Gap[i], err = gapPx(s)
			if err != nil {
				return err
			}
		}
	}
	for i, k := range []string{"column-gap", "row-gap"} {
		if v := style[k]; v != nil {
			l.Gap[i], err = gapPx(v)
			if err != nil {
				return err
			}
		}
	}
	for i, key := range keys {
		if err := placeContent(plan, l, key, &bm.Keys[i]); err != nil {
			return fmt.Errorf("按键 %s: %w", key.id, err)
		}
	}
	return nil
}

func placeContent(plan layout.Plan, l *scene.ContentLayout, key keyRef, out *scene.ButtonMatrixKey) error {
	if key.raw["content"] != nil {
		return fmt.Errorf("请移除旧 content 排版")
	}
	raw, ok := key.raw["layout_item"].(map[string]any)
	if !ok && key.raw["layout_item"] != nil {
		return fmt.Errorf("layout_item 需要映射")
	}
	if err := edges(raw, "padding", &out.Padding); err != nil {
		return err
	}
	if _, ok := raw["padding"]; ok {
		out.PadMask = 15
	}
	for j, side := range sides {
		if _, ok := raw["padding-"+side]; ok {
			out.PadMask |= 1 << j
		}
	}
	for k := range raw {
		if edgeProperty(k, "padding") {
			continue
		}
		if k != "image" && k != "line" && !slices.Contains(scene.MatrixTextNames[:], k) {
			return fmt.Errorf("未知元素 %s", k)
		}
	}
	var specs []layout.Item
	var indices []int
	names := append([]string{"image"}, scene.MatrixTextNames[:]...)
	for i, name := range append(names, "line") {
		v := raw[name]
		if !out.HasSlot(i) {
			if v != nil {
				return fmt.Errorf("未配置 %s", name)
			}
			continue
		}
		props, ok := v.(map[string]any)
		if s, isName := v.(string); isName {
			props = map[string]any{"grid-area": s}
		} else if v != nil && !ok {
			return fmt.Errorf("%s 需要区域名或 CSS 定位映射", name)
		}

		slot := &out.Slots[i]
		values := map[string]any{"justify-self": plan.Style["justify-items"], "align-self": plan.Style["align-items"]}
		if err := slotStyle(props, plan.Mode == layout.Grid, slot); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		maps.Copy(values, props)
		relativeOffset(values, slot)
		// Offsets are applied after placement. ResolveItem treats left/top as absolute positioning.
		delete(values, "left")
		delete(values, "top")
		spec, err := layout.ResolveItem(name, map[string]any{"layout_item": props}, values, plan.Mode)
		if err != nil {
			return err
		}
		specs = append(specs, spec)
		indices = append(indices, i)
	}
	if plan.Mode == layout.Flex {
		var slots [scene.MatrixSlots]layout.Item
		for i, s := range specs {
			slots[indices[i]] = s
		}
		// Include empty slots so insertion distances also work for sparse keys.
		for i, s := range slots {
			for _, prev := range slots[:i] {
				if s.Order < prev.Order {
					out.Before[i]++
				}
			}
		}
		return nil
	}
	cells, err := plan.Place(specs)
	if err != nil {
		return err
	}
	for i, c := range cells {
		slot := &out.Slots[indices[i]]
		slot.Start = [2]int{c.Column - 1, c.Row - 1}
		slot.Span = [2]int{c.Columns, c.Rows}
		for axis, v := range []string{c.XAlign, c.YAlign} {
			slot.Align[axis], err = placement(v, false)
			if err != nil {
				return err
			}
		}
	}
	for axis, k := range []string{"grid-template-columns", "grid-template-rows"} {
		tracks, err := csslv.GridTracks(fmt.Sprint(plan.Style[k]))
		if err != nil {
			return err
		}
		if len(tracks) > len(l.Tracks[axis]) {
			l.Tracks[axis] = nil
			for _, v := range tracks {
				n, _ := strconv.Atoi(v)
				if n > 100000 {
					return fmt.Errorf("轨道过大")
				}
				l.Tracks[axis] = append(l.Tracks[axis], n)
			}
		}
	}
	return nil
}
