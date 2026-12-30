package buttonmatrix

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
)

func content(raw any, img scene.KeyImage) (scene.KeyImage, error) {
	if raw == nil {
		return img, nil
	}
	cfg, ok := raw.(map[string]any)
	if !ok {
		return img, fmt.Errorf("content 需要映射")
	}
	for k, v := range cfg {
		var target *int
		options := []string{"start", "center", "end"}
		switch k {
		case "layout":
			target = &img.Layout
			options = []string{"column", "column-reverse", "row", "row-reverse", "overlay"}
		case "align":
			target = &img.Align
		case "justify":
			target = &img.Justify
		case "gap":
			n, ok := v.(int)
			if !ok || n < 0 || n > 1024 {
				return img, fmt.Errorf("content.gap 需要 0～1024 整数")
			}
			img.Gap = n
			continue
		default:
			return img, fmt.Errorf("未知 content.%s", k)
		}
		s, _ := v.(string)
		*target = slices.Index(options, s)
		if *target < 0 {
			return img, fmt.Errorf("content.%s 可选 %v", k, options)
		}
	}
	return img, nil
}

func compileImage(ctx widget.Context, r keyRef) (*scene.KeyImage, error) {
	img, err := content(ctx.Config()["content"], scene.KeyImage{Width: 32, Height: 32, Gap: 4, Align: 1, Justify: 1})
	if err != nil {
		return nil, err
	}
	img, err = content(r.raw["content"], img)
	if err != nil {
		return nil, err
	}
	c, ok := r.raw["image"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("需要包含 src 的映射")
	}
	for k, v := range c {
		switch k {
		case "src", "states", "animation":
		case "width", "height":
			n, ok := v.(int)
			if !ok || n < 1 || n > 4096 {
				return nil, fmt.Errorf("%s 需要 1～4096 整数", k)
			}
			if k == "width" {
				img.Width = n
			} else {
				img.Height = n
			}
		case "fit":
			s, _ := v.(string)
			img.Fit = slices.Index([]string{"contain", "cover", "fill", "none", "scale-down"}, s)
			if img.Fit < 0 {
				return nil, fmt.Errorf("fit 无效")
			}
		default:
			return nil, fmt.Errorf("未知字段 %s", k)
		}
	}
	src := func(prop string, v any) error {
		switch x := v.(type) {
		case string:
			if !isDynamic(x) && !keyIDPattern.MatchString(x) {
				return fmt.Errorf("%s 只能使用资源 ID", prop)
			}
		case map[string]any:
		default:
			return fmt.Errorf("%s 缺少资源 ID 或绑定", prop)
		}
		return bindItem(ctx, r, prop, "string", v)
	}
	if err := src("bg_resource", c["src"]); err != nil {
		return nil, err
	}
	if raw, has := c["states"]; has {
		states, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("states 需要映射")
		}
		left := len(states)
		for _, s := range []string{"checked", "pressed", "disabled"} {
			if v, ok := states[s]; ok {
				left--
				if err := src("icon_"+s, v); err != nil {
					return nil, err
				}
			}
		}
		if left != 0 {
			return nil, fmt.Errorf("states 仅支持 checked、pressed、disabled")
		}
	}
	if a, ok := c["animation"]; ok {
		if err := ctx.BindAnimation(r.id, map[string]any{"animation": a, "entity": ctx.Entity()}); err != nil {
			return nil, err
		}
	}
	return &img, nil
}
