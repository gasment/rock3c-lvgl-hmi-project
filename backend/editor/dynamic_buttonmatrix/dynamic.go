// Package dynamic_buttonmatrix lowers a vertical list to one native matrix.
// Only binding routes have a fixed capacity. The native map tracks live rows.
package dynamic_buttonmatrix

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/buttonmatrix"
	"rock3c_lvgl_hmi/backend/editor/widget"
)

type obj = map[string]any

const maxCapacity = 64
const defaultLimit = 32
const defaultEmpty = "暂无列表数据 · 等待扫描或实体更新"

func Definition() widget.Definition {
	d := buttonmatrix.Definition()
	d.Type = "dynamic_buttonmatrix"
	d.Prefix = d.Type
	d.Preview = d.Type
	d.Label = "动态按钮矩阵"
	d.Root = widget.Defaults{X: 32, Y: 32, Width: 380, Height: 320}
	d.Nested = widget.Defaults{X: 8, Y: 8, Width: 380, Height: 320}
	d.Initial = obj{"entity": "panel.wifi_scan", "items_path": "entity.attributes.networks", "empty_text": defaultEmpty, "one_checked": true, "row_height": 56, "overflow_y": "auto",
		"styles": obj{"items": obj{"layout": obj{"display": "flex", "justify-content": "space-between", "gap": "8px"}}}}
	d.Structures = []widget.Structure{{Property: "common_row", Label: "公共按键", Editor: d.Type, Default: obj{
		"text": "[[[ return item.ssid; ]]]", "text2": "[[[ return item.signal + '%'; ]]]", "checkable": true,
	}, Compile: compile}}
	return d
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	if _, ok := c["rows"]; ok {
		return fmt.Errorf("动态矩阵使用 common_row，不能设置 rows")
	}
	row, ok := c["common_row"].(obj)
	if !ok {
		return fmt.Errorf("common_row 需要单个按键映射")
	}
	for _, k := range []string{"id", "hidden", "width"} {
		if _, exists := row[k]; exists {
			return fmt.Errorf("common_row 不支持 %s，行由数据源生成，选中使用 checked_button", k)
		}
	}
	if ctx.Entity() == "" {
		return fmt.Errorf("需要指定列表 entity")
	}
	path := "entity.attributes.networks"
	if v, exists := c["items_path"]; exists {
		path, _ = v.(string)
	}
	if !binding.ValidCollectionPath(path) {
		return fmt.Errorf("items_path 需要 entity.state 或 entity.attributes 下的数组或对象路径")
	}
	capacity := maxCapacity
	if v, exists := c["capacity"]; exists {
		capacity, _ = v.(int)
	}
	if capacity < 1 || capacity > maxCapacity {
		return fmt.Errorf("capacity 需要 1～%d 整数", maxCapacity)
	}
	limit := defaultLimit
	if v, exists := c["max_rows"]; exists {
		limit, _ = v.(int)
	}
	if limit < 1 || limit > maxCapacity {
		return fmt.Errorf("max_rows 需要 1～%d 整数", maxCapacity)
	}
	if _, exists := c["one_checked"]; !exists {
		c["one_checked"] = true
	}
	if _, has := row["checked"]; has && c["one_checked"] != false {
		return fmt.Errorf("单选使用 checked_button，多选请设置 one_checked: false 后使用 common_row.checked")
	}
	styles, ok := c["styles"].(obj)
	if !ok && c["styles"] != nil {
		return fmt.Errorf("styles 需要映射")
	}
	if styles == nil {
		styles = obj{}
		c["styles"] = styles
	}
	items, ok := styles["items"].(obj)
	if !ok && styles["items"] != nil {
		return fmt.Errorf("styles.items 需要映射")
	}
	if items == nil {
		items = obj{}
		styles["items"] = items
	}
	if items["layout"] == nil {
		items["layout"] = obj{"display": "flex", "gap": "8px"}
	}
	// Expand only the configured slots. The viewport never changes binding
	// indices, even when several matrices share the same source collection.
	rows := make([]any, capacity)
	for i := range rows {
		key := maps.Clone(row)
		key["id"] = strconv.Itoa(i)
		if _, ok := key["checkable"]; !ok {
			key["checkable"] = true
		}
		key["hidden"] = "[[[ return false; ]]]"
		rows[i] = []any{key}
	}
	c["rows"] = rows
	defer delete(c, "rows")
	if err := buttonmatrix.CompileRows(rowContext{ctx, path}, path, limit); err != nil {
		return fmt.Errorf("common_row: %w", err)
	}
	text, exists := c["empty_text"]
	if !exists {
		text = defaultEmpty
	}
	if _, ok := text.(string); !ok {
		if cfg, ok := text.(obj); !ok || cfg["carousel"] == nil {
			return fmt.Errorf("empty_text 需要字符串、JS 模板或 carousel")
		}
	}
	if text != "" {
		if err := ctx.AddLabel("empty", text, styles["empty"]); err != nil {
			return fmt.Errorf("empty_text / styles.empty: %w", err)
		}
	}
	return nil
}

// Attach row metadata only to generated item templates. The shared binding
// engine resolves the source once and skips unused slots without starting JS.
type rowContext struct {
	widget.Context
	path string
}

func (c rowContext) AddItemStyle(item, part, state string, value any) error {
	return c.Context.AddItemStyle(item, part, state, widget.RowStyle{Path: c.path, Value: value})
}

func (c rowContext) BindItem(item, property string, src binding.Source) error {
	if src.Mode == "template" && item != "" {
		index, err := strconv.Atoi(item)
		if err != nil {
			return err
		}
		var empty any = " "
		if strings.HasPrefix(property, "point") {
			empty = 0
		}
		switch property {
		case "hidden":
			empty = true
		case "disabled", "checkable", "checked":
			empty = false
		case "bg_resource", "icon_checked", "icon_pressed", "icon_disabled":
			empty = "none"
		}
		src.Row = &binding.RowBinding{Path: c.path, Index: index, Empty: empty}
	}
	return c.Context.BindItem(item, property, src)
}
