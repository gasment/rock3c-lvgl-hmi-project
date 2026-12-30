package buttonmatrix

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
)

func compileKeyStyles(ctx widget.Context, keys []keyRef, m *scene.ButtonMatrix) error {
	states := itemStates()
	names := append([]string{"container", "image", "line"}, matrixtext.Names[:]...)
	add := func(id string, parts map[string]any) error {
		for _, part := range names {
			raw, present := parts[part]
			if !present {
				continue
			}
			if (part == "line" || matrixtext.Index(part) > 0) && m.Layout == nil {
				return fmt.Errorf("%s 样式需要 Flex 或 Grid 布局", part)
			}
			group, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("%s 需要状态映射", part)
			}
			for state := range group {
				if !slices.Contains(states, state) {
					return fmt.Errorf("%s 未知状态 %s，请将普通样式放入 default", part, state)
				}
			}
			for _, state := range states {
				if v, ok := group[state]; ok {
					if err := ctx.AddItemStyle(id, part, state, v); err != nil {
						return fmt.Errorf("%s.%s: %w", part, state, err)
					}
				}
			}
		}
		return nil
	}

	styles, _ := ctx.Config()["styles"].(map[string]any)
	items, _ := styles["items"].(map[string]any)
	for name := range items {
		if name != "layout" && !slices.Contains(names, name) {
			return fmt.Errorf("styles.items 不支持 %s，请按 container、image、text、text2、text3、text4、line 分组后填写状态", name)
		}
	}
	if err := add("", items); err != nil {
		return fmt.Errorf("styles.items: %w", err)
	}
	// All generated rows have the same common_row. Cascade its declarations
	// over items once, before expanding the row-dependent CSS bindings.
	if m.Dynamic && len(keys) > 0 {
		keys = keys[:1]
	}
	for _, key := range keys {
		raw, exists := key.raw["styles"]
		if !exists {
			continue
		}
		parts, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("按键 %s 的 styles 需要映射", key.id)
		}
		for part := range parts {
			if !slices.Contains(names, part) {
				return fmt.Errorf("按键 %s 的 styles 不支持 %s", key.id, part)
			}
		}
		if parts["line"] != nil && key.raw["line"] == nil {
			return fmt.Errorf("按键 %s 未设置 line", key.id)
		}
		if parts["image"] != nil && key.raw["image"] == nil {
			return fmt.Errorf("按键 %s 未设置 image", key.id)
		}
		item := key.id
		if m.Dynamic {
			item = ""
		}
		if err := add(item, parts); err != nil {
			return fmt.Errorf("按键 %s styles: %w", key.id, err)
		}
	}
	return nil
}
