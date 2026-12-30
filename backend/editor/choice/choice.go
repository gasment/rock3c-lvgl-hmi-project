// Package choice lowers option sources and selection bindings for single-choice widgets.
package choice

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type obj = map[string]any

// Mapping returns an optional option/style group, rejecting non-mappings.
func Mapping(m obj, k string) (obj, error) {
	if v, has := m[k]; has {
		if o, ok := v.(obj); ok {
			return o, nil
		}
		return nil, fmt.Errorf("%s 需要映射", k)
	}
	return obj{}, nil
}

// Keys checks a closed group of YAML fields.
func Keys(m obj, label string, all ...string) error {
	for k := range m {
		if !slices.Contains(all, k) {
			return fmt.Errorf("%s 不支持 %s", label, k)
		}
	}
	return nil
}

// Integer reads a bounded control setting, using def when omitted.
func Integer(m obj, k string, def, lo, hi int) (int, error) {
	raw, ok := m[k]
	if !ok {
		return def, nil
	}
	n, e := strconv.Atoi(fmt.Sprint(raw))
	if e != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s 需要 %d～%d 整数", k, lo, hi)
	}
	return n, nil
}
func rangeOptions(r obj) ([]any, error) {
	if err := Keys(r, "range", "min", "max", "step", "digits", "decimals", "prefix", "suffix"); err != nil {
		return nil, err
	}
	scaled := func(v any) (int64, error) {
		n, e := strconv.ParseFloat(fmt.Sprint(v), 64)
		n *= 1000
		if e != nil || math.IsNaN(n) || math.Abs(n) > 1e12 || math.Abs(n-math.Round(n)) > 0.0001 {
			return 0, fmt.Errorf("range 需要最多三位小数的有限数值")
		}
		return int64(math.Round(n)), nil
	}
	lo, e := scaled(r["min"])
	if e != nil {
		return nil, e
	}
	hi, e := scaled(r["max"])
	if e != nil {
		return nil, e
	}
	step := int64(1000)
	if raw, ok := r["step"]; ok {
		step, e = scaled(raw)
		if e != nil {
			return nil, e
		}
	}
	if step <= 0 || hi < lo || (hi-lo)/step >= 256 {
		return nil, fmt.Errorf("range 需要 min ≤ max、step > 0 且不超过 256 项")
	}
	digits, e := Integer(r, "digits", 1, 1, 12)
	if e != nil {
		return nil, e
	}
	precision := 3
	for unit := int64(10); precision > 0 && lo%unit == 0 && step%unit == 0; unit *= 10 {
		precision--
	}
	decimals, e := Integer(r, "decimals", precision, precision, 3)
	if e != nil {
		return nil, e
	}
	for _, k := range []string{"prefix", "suffix"} {
		if _, ok := r[k]; !ok {
			r[k] = ""
		}
		if _, ok := r[k].(string); !ok {
			return nil, fmt.Errorf("range.%s 需要字符串", k)
		}
	}
	var rows []any
	for n := lo; n <= hi; n += step {
		width := digits
		if decimals > 0 {
			width += 1 + decimals
		}
		if n < 0 {
			width++
		}
		id := fmt.Sprintf("%0*.*f", width, decimals, float64(n)/1000)
		rows = append(rows, obj{"id": id, "text": r["prefix"].(string) + id + r["suffix"].(string)})
	}
	return rows, nil
}

// Compile fills the common descriptor. Widget-specific defaults must be set first.
func Compile(ctx widget.Context, s *scene.RollerSpec) error {
	c := ctx.Config()
	var err error
	if s.Optimistic, err = widget.OptimisticSelection(c); err != nil {
		return err
	}
	if s.Rows, err = Integer(c, "visible_rows", 5, 1, 31); err != nil {
		return err
	}
	if s.Height, err = Integer(c, "row_height", s.Height, 1, 4096); err != nil {
		return err
	}
	if s.Timeout, err = Integer(c, "sync_timeout", 3000, 1, 600000); err != nil {
		return err
	}
	modes := 0
	for _, k := range []string{"options", "range", "items_path"} {
		if _, ok := c[k]; ok {
			modes++
		}
	}
	if modes != 1 {
		return fmt.Errorf("options、range 和 items_path 必须且只能设置一项")
	}
	_, s.Numeric = c["range"]
	_, s.Dynamic = c["items_path"]
	rows, _ := c["options"].([]any)
	if s.Numeric {
		r, e := Mapping(c, "range")
		if e != nil {
			return e
		}
		rows, err = rangeOptions(r)
		if err != nil {
			return err
		}
	}
	path, _ := c["items_path"].(string)
	if s.Dynamic {
		if id, ok := c["entity"].(string); !ok || strings.TrimSpace(id) == "" || !binding.ValidCollectionPath(path) {
			return fmt.Errorf("items_path 需要 entity 及有效的 entity.state 或 entity.attributes 路径")
		}
		row, e := Mapping(c, "common_row")
		if e != nil {
			return e
		}
		if _, ok := row["id"]; !ok {
			row["id"] = "[[[ return typeof key === 'string' ? key : typeof item === 'object' ? (item?.id ?? index) : item; ]]]"
		}
		if _, ok := row["text"]; !ok {
			row["text"] = "[[[ return typeof item === 'object' ? (item?.text ?? item?.name ?? key) : item; ]]]"
		}
		count, e := Integer(c, "max_options", 64, 1, 256)
		if e != nil {
			return e
		}
		rows = make([]any, count)
		for i := range rows {
			rows[i] = row
		}
	} else if c["common_row"] != nil || c["max_options"] != nil {
		return fmt.Errorf("common_row 和 max_options 需要 items_path")
	}
	if len(rows) < 1 || len(rows) > 256 {
		return fmt.Errorf("options 需要 1～256 个选项")
	}
	s.Count = len(rows)
	ids := map[string]bool{}
	total := 0
	bind := func(k string, raw any, index int) (binding.Source, error) {
		var src binding.Source
		var e error
		if k == "roller_empty" && s.Dropdown == nil {
			src, e = ctx.TextSource(raw)
		} else {
			src, e = ctx.Source("string", raw)
		}
		if e != nil {
			return src, fmt.Errorf("%s: %w", k, e)
		}
		if src.Mode != "static" && index >= 0 {
			src.Fallback = ""
		}
		if index >= 0 && s.Dynamic {
			if src.Mode == "static" || src.Mode == "css" {
				if strings.HasPrefix(k, "roller_id_") {
					return src, fmt.Errorf("common_row.id 需要行模板")
				}
				src.Mode = "template"
				src.Source = "[[[ return " + strconv.Quote(fmt.Sprint(raw)) + "; ]]]"
				src.Value = nil
			}
			if src.Mode != "template" {
				return src, fmt.Errorf("common_row 需要 JS 行模板")
			}
			src.Entity = ctx.Entity()
			src.Fallback = ""
			src.Row = &binding.RowBinding{Path: path, Index: index, Empty: ""}
		}
		if src.Mode == "static" {
			v := fmt.Sprint(src.Value)
			if strings.ContainsAny(v, "\r\n\x00") || len(v) > 512 || (index >= 0 && strings.TrimSpace(v) == "") {
				return src, fmt.Errorf("%s 需要单行文字，最长 512 字节", k)
			}
			src.Value = v
			total += len(v)
		}
		if src.Mode == "template" {
			src.Variables, _ = c["variables"].(obj)
		}
		return src, ctx.BindItem("", k, src)
	}
	for i, r := range rows {
		m, ok := r.(obj)
		if !ok {
			m = obj{"id": r, "text": r}
		}
		if err = Keys(m, fmt.Sprintf("options[%d]", i), "id", "text"); err != nil {
			return err
		}
		id := m["id"]
		t, ok := m["text"]
		if !ok {
			t = id
		}
		key := fmt.Sprint(id)
		if !s.Dynamic {
			if id == nil || len(key) > 128 || ids[key] || strings.TrimSpace(key) != key {
				return fmt.Errorf("options[%d].id 缺失、重复或超过 128 字节", i)
			}
			ids[key] = true
			s.IDs = append(s.IDs, key)
		}
		src, e := bind("roller_id_"+strconv.Itoa(i), id, i)
		if e != nil {
			return e
		}
		if !s.Dynamic && src.Mode != "static" {
			return fmt.Errorf("options[%d].id 必须静态", i)
		}
		if _, err = bind("roller_text_"+strconv.Itoa(i), t, i); err != nil {
			return err
		}
	}
	if total > 65536 {
		return fmt.Errorf("选项文本总量超出 64 KiB")
	}
	// Clearing the dropdown inspector's selection restores its placeholder.
	if v, ok := c["selected"]; ok && !(s.Dropdown != nil && (v == nil || v == "")) {
		if s.Numeric {
			if f, e := strconv.ParseFloat(fmt.Sprint(v), 64); e == nil {
				for id := range ids {
					if n, _ := strconv.ParseFloat(id, 64); n == f {
						v = id
						break
					}
				}
			}
		}
		src, e := bind("roller_selected", v, -1)
		if e != nil {
			return e
		}
		s.Bound = src.Mode != "static"
		if !s.Dynamic && !s.Bound && !ids[fmt.Sprint(src.Value)] {
			return fmt.Errorf("selected 必须匹配选项 ID")
		}
	}
	empty, ok := c["empty_text"]
	if !ok {
		empty = "暂无选项"
	}
	if _, err = bind("roller_empty", empty, -1); err != nil {
		return err
	}
	if s.Dropdown != nil {
		symbol, e := Mapping(c, "symbol")
		if e != nil {
			return e
		}
		placeholder, ok := c["placeholder"]
		if !ok {
			placeholder = "请选择"
		}
		if _, err = bind("roller_placeholder", placeholder, -1); err != nil {
			return err
		}
		for _, k := range []string{"closed", "opened"} {
			if raw, ok := symbol[k]; ok {
				if _, err = bind("roller_"+k, raw, -1); err != nil {
					return err
				}
			}
		}
	}
	if c["value_changed_action"] != nil {
		return fmt.Errorf("请使用 on_change")
	}
	s.Change = c["on_change"] != nil
	c["_roller"] = s
	ctx.SetExtension(s)
	ctx.RegisterActions()
	return nil
}
