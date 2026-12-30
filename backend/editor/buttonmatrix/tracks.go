package buttonmatrix

import (
	"fmt"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
)

// Compile track sizes once. Columns follow the same flattened order as Keys,
// so the renderer never needs to distinguish shared and per-row YAML.
func compileTracks(cfg map[string]any, m *scene.ButtonMatrix) error {
	if v, ok := cfg["row_height"]; ok {
		if list, ok := v.([]any); ok && !m.Dynamic {
			if len(list) != len(m.Rows) {
				return fmt.Errorf("row_height 需要 %d 项，与 rows 行数一致", len(m.Rows))
			}
			for r, raw := range list {
				h, _ := raw.(int)
				if h < 1 || h > 4096 {
					return fmt.Errorf("row_height 第 %d 行需要 1～4096 整数像素", r+1)
				}
				m.RowHeights = append(m.RowHeights, h)
			}
		} else {
			m.RowHeight, _ = v.(int)
			if m.RowHeight < 1 || m.RowHeight > 4096 {
				return fmt.Errorf("row_height 需要 1～4096 整数像素")
			}
		}
	}
	v, ok := cfg["column_width"]
	if !ok {
		return nil
	}
	if m.Dynamic {
		return fmt.Errorf("动态矩阵不支持 column_width")
	}
	widths, ok := v.([]any)
	if !ok || len(widths) == 0 {
		return fmt.Errorf("column_width 需要非空一维或二维数组")
	}
	_, nested := widths[0].([]any)
	if nested && len(widths) != len(m.Rows) {
		return fmt.Errorf("column_width 需要 %d 行，与 rows 行数一致", len(m.Rows))
	}
	for r, count := range m.Rows {
		line := widths
		if nested {
			line, _ = widths[r].([]any)
		}
		if len(line) != count {
			return fmt.Errorf("column_width 第 %d 行需要 %d 项，不等列请使用二维数组", r+1, count)
		}
		for c, raw := range line {
			n, ok := raw.(int)
			if s, isString := raw.(string); isString {
				if strings.HasSuffix(s, "fr") {
					weight, err := csslv.GridFraction(s)
					if err != nil {
						return fmt.Errorf("column_width 第 %d 行第 %d 列: %w", r+1, c+1, err)
					}
					m.ColumnWidths = append(m.ColumnWidths, -weight)
					continue
				}
				if strings.HasSuffix(s, "px") {
					var err error
					n, err = strconv.Atoi(strings.TrimSuffix(s, "px"))
					ok = err == nil
				}
			}
			if !ok || n < 1 || n > 4096 {
				return fmt.Errorf("column_width 第 %d 行第 %d 列需要 1～4096 整数像素或 1fr～99fr", r+1, c+1)
			}
			m.ColumnWidths = append(m.ColumnWidths, n)
		}
	}
	return nil
}
