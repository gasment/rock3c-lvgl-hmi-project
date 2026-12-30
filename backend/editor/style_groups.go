package editor

import (
	"fmt"
	"slices"
)

// Grouping is an authoring feature. Both groups feed the same native object.
// Keep the authored YAML intact and overlay grouped declarations last.
func groupedStyle(c map[string]any, content string, properties []string) error {
	flat, err := collectStyles(c["style"], true)
	if err != nil {
		return err
	}
	groups, ok := c["styles"].(map[string]any)
	if !ok && c["styles"] != nil {
		return fmt.Errorf("styles 需要属性映射")
	}
	values := map[string]any{}
	// Older documents used styles.container for both text and box declarations.
	// Explicit styles.text wins over those mixed declarations.
	for _, source := range []struct {
		keys   map[string]any
		group  string
		legacy bool
	}{
		{groups, "container", true}, {flat, "container", false}, {flat, content, false}, {groups, content, false},
	} {
		group := source.group
		raw, exists := source.keys[group]
		if !exists {
			continue
		}
		delete(source.keys, group)
		props, err := collectStyles(raw, true)
		if err != nil {
			return fmt.Errorf("styles.%s: %w", group, err)
		}
		for k, v := range props {
			if k == content || k == "container" {
				return fmt.Errorf("styles.%s 不允许嵌套分组", group)
			}
			target := "container"
			if slices.Contains(properties, k) {
				target = content
			}
			if k == "transition" && group == content && values[k] != nil && scalar(v) != "none" && scalar(values[k]) != "none" {
				v = scalar(values[k]) + ", " + scalar(v)
			}
			if k != "transition" && !source.legacy && target != group {
				return fmt.Errorf("%s 应放在 styles.%s", k, target)
			}
			values[k] = v
		}
	}
	// The resource binder accepts entity maps and JS as well as resource IDs.
	for prop, key := range map[string]string{"font-family": "font", "background-image": "src", "font-size": "font_size"} {
		if v, ok := values[prop]; ok {
			delete(values, prop)
			delete(flat, prop)
			c[key] = v
		}
	}
	c["style"] = flat
	c["styles"] = map[string]any{"container": values}
	return nil
}
