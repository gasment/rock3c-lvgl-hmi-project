// Package buttonmatrix declares the native button matrix widget.
package buttonmatrix

import (
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"strings"
)

const (
	maxRows       = 64
	maxKeys       = 256
	maxTextBytes  = 1024
	maxTotalText  = 64 << 10
	minWidth      = 1
	maxWidth      = 15
	defaultWidth  = 1
	defaultHoldMS = 500
)

// Definition returns a fresh catalog definition. In particular, the rows
// default is injected only when a new node is created; saved YAML is never
// updated with defaults.
func Definition() widget.Definition {
	return widget.Definition{
		Type: "buttonmatrix", Label: "按钮矩阵", Prefix: "buttonmatrix", Widget: "buttonmatrix",
		Scrollbar: true, Prepare: prepareViewport,
		Root:   widget.Defaults{X: 32, Y: 32, Width: 320, Height: 120},
		Nested: widget.Defaults{X: 8, Y: 8, Width: 320, Height: 120},
		Fields: []widget.Field{
			{Property: "selected_button", Label: "当前选择键"},
			{Property: "checked_button", Label: "选中键（单选）"},
			{Property: "disabled", Label: "整体禁用"},
		},
		Structures: []widget.Structure{{
			Property: "rows",
			Label:    "按键行",
			Editor:   "rows",
			Default:  defaultRows(),
			Schema:   schema(),
			Compile:  Compile,
		}},
		Parts: []widget.Part{{
			Name: "items", Layout: true,
			Label: "键内共享布局",
		}},
		Preview: "buttonmatrix",
	}
}

func itemStates() []string {
	return []string{
		"default", "pressed", "checked", "disabled", "focused",
		"focus_key", "edited", "checked_pressed", "checked_disabled",
	}
}

func defaultRows() any {
	return []any{
		[]any{
			map[string]any{"id": "a", "text": "A"},
			map[string]any{"id": "b", "text": "B"},
		},
		[]any{
			map[string]any{"id": "c", "text": "C"},
			map[string]any{"id": "d", "text": "D"},
		},
	}
}

func schema() any {
	return map[string]any{
		"row_label": "行",
		"key_label": "键",
		"one_checked": map[string]any{
			"label": "单选", "type": "bool", "default": false, "static": true,
		},
		"reset_on_hide": map[string]any{
			"label": "隐藏时清除非受控选中", "type": "bool", "default": false, "static": true,
		},
		"optimistic": map[string]any{
			"label": "乐观更新", "type": "bool", "default": false, "enabled_if_present": "sync_timeout", "static": true,
		},
		"sync_timeout": map[string]any{
			"label": "同步超时 ms", "type": "int", "default": 3000, "min": 1, "max": 600000, "static": true,
		},
		"matrix_fields": []any{
			map[string]any{"property": "selected_button", "label": "当前选择键", "type": "key", "bindable": true},
			map[string]any{"property": "checked_button", "label": "选中键（单选）", "type": "key", "bindable": true, "requires": "one_checked"},
			map[string]any{"property": "disabled", "label": "整体禁用", "type": "bool", "bindable": true},
		},
		"key_fields": keyFieldSchema(),
		"limits": map[string]any{
			"rows": maxRows, "keys": maxKeys, "text_bytes": maxTextBytes,
			"total_text_bytes": maxTotalText, "width_min": minWidth, "width_max": maxWidth,
		},
		"states":  itemStates(),
		"actions": []any{"tap_action", "hold_action", "value_changed_action"},
	}
}

func keyFieldSchema() []any {
	fields := []any{map[string]any{"property": "id", "label": "键 ID", "type": "string", "required": true, "unique": true}}
	labels := [len(matrixtext.Names)]string{"文字（纯图可留空）", "第二文本 · Flex / Grid", "第三文本 · Flex / Grid", "第四文本 · Flex / Grid"}
	for i, name := range matrixtext.Names {
		fields = append(fields, map[string]any{"property": name, "label": labels[i], "type": "string", "bindable": true, "multiline": true})
	}
	slots := "image / " + strings.Join(matrixtext.Names[:], " / ") + " / line"
	return append(fields,
		map[string]any{"property": "image", "label": "图像 · 资源 ID、状态与动画", "type": "yaml"},
		map[string]any{"property": "line", "label": "线条 · direction / length 或 points", "type": "yaml"},
		map[string]any{"property": "layout_item", "label": "键内定位 · " + slots, "type": "yaml"},
		map[string]any{"property": "styles", "label": "按键样式 · container / " + slots, "type": "yaml"},
		map[string]any{"property": "content", "label": "图文排版 · 覆盖矩阵", "type": "yaml"},
		map[string]any{"property": "width", "label": "宽度权重", "type": "int", "min": minWidth, "max": maxWidth, "default": defaultWidth, "bindable": true},
		map[string]any{"property": "hidden", "label": "隐藏", "type": "bool", "default": false, "bindable": true},
		map[string]any{"property": "disabled", "label": "禁用", "type": "bool", "default": false, "bindable": true},
		map[string]any{"property": "checkable", "label": "可勾选", "type": "bool", "default": false, "bindable": true},
		map[string]any{"property": "checked", "label": "已勾选", "type": "bool", "default": false, "bindable": true},
		map[string]any{"property": "click_trig", "label": "释放触发", "type": "bool", "default": false, "static": true},
		map[string]any{"property": "no_repeat", "label": "禁止长按重复", "type": "bool", "default": false, "static": true},
		map[string]any{"property": "popover", "label": "边界弹出", "type": "bool", "default": false, "static": true},
		map[string]any{"property": "recolor", "label": "文字着色", "type": "bool", "default": false, "static": true},
		map[string]any{"property": "tap_action", "label": "点击动作", "type": "yaml", "inherit": true},
		map[string]any{"property": "hold_action", "label": "长按动作", "type": "yaml", "inherit": true},
		map[string]any{"property": "value_changed_action", "label": "原生 VALUE_CHANGED", "type": "yaml", "inherit": true, "native": true},
		map[string]any{"property": "hold_trigger_time", "label": "长按阈值 ms", "type": "int", "inherit": true},
		map[string]any{"property": "action_mode", "label": "触发模式", "type": "enum", "inherit": true, "choices": []any{"", "queued", "single", "latest", "restart"}},
	)
}
