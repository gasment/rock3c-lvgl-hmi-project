package editor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

// The scrollbar belongs to the scrolling host, never to individual keys.
func (b *builder) scrollbar(n *scene.Node, d widget.Definition, c map[string]any) error {
	show, hasShow := c["show_scrollbar"]
	styles, _ := c["styles"].(map[string]any)
	raw, styled := styles["scrollbar"]
	if !hasShow && !styled {
		return nil
	}
	if !d.Scrollbar {
		return fmt.Errorf("此控件不支持滚动条")
	}
	entity := scalar(c["entity"])
	if hasShow {
		s, err := sourceFor("bool", show, entity)
		if _, ok := show.(bool); err != nil || s.Mode == "static" && !ok {
			return fmt.Errorf("show_scrollbar 需要布尔值、实体、CSS 变量或模板")
		}
		if s.Mode == "template" {
			s.Variables, _ = c["variables"].(map[string]any)
		}
		b.bind(n.ID, "show_scrollbar", s)
	}
	if !styled {
		return nil
	}
	if group, ok := raw.(map[string]any); ok {
		if v, has := group["default"]; has {
			if len(group) != 1 {
				return fmt.Errorf("styles.scrollbar 仅支持 default 状态")
			}
			raw = v
		}
	}
	values, err := mergeStyles(raw)
	if err != nil {
		return fmt.Errorf("styles.scrollbar: %w", err)
	}
	// Explicit opacity replaces the legacy 60% background alpha. An
	// authored RGBA color still combines with opacity as it does in CSS.
	if values["opacity"] != nil && values["background"] == nil && values["background-color"] == nil {
		values["background-color"] = "#94a3b8"
	}
	var css strings.Builder
	for _, k := range slices.Sorted(maps.Keys(values)) {
		v := b.styleValue(entity, scalar(values[k]), c["variables"])
		fmt.Fprintf(&css, "%s:%s;", k, v)
	}
	if css.Len() > 0 {
		n.PartStyles = append(n.PartStyles, scene.PartStyle{Part: "scrollbar", State: "default", Style: css.String()})
	}
	return nil
}
