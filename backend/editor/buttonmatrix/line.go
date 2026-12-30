package buttonmatrix

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/editor/line"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

func compileLine(ctx widget.Context, id string, raw any) (*scene.KeyLine, error) {
	v, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("需要映射")
	}
	points, poly := v["points"]
	for k := range v {
		if poly && (k == "points" || k == "width" || k == "height") || !poly && (k == "direction" || k == "length") {
			continue
		}
		return nil, fmt.Errorf("不支持 %s，请选用 direction / length 或 points / width / height", k)
	}
	size := func(name string, fallback int) (int, error) {
		value, set := v[name]
		if !set {
			return fallback, nil
		}
		n, _ := value.(int)
		if n < 1 || n > 32767 {
			return 0, fmt.Errorf("%s 需要 1～32767 整数像素", name)
		}
		return n, nil
	}
	l := &scene.KeyLine{}
	if !poly {
		n, err := size("length", 64)
		if err != nil {
			return nil, err
		}
		d, has := v["direction"]
		switch {
		case !has || d == "horizontal":
			l.Width = n
		case d == "vertical":
			l.Height = n
		default:
			return nil, fmt.Errorf("direction 需要 horizontal 或 vertical")
		}
		return l, nil
	}
	var err error
	if l.Width, err = size("width", 0); err != nil {
		return nil, err
	}
	if l.Height, err = size("height", 0); err != nil {
		return nil, err
	}
	l.Count, err = line.BindPoints(ctx, id, points)
	return l, err
}
