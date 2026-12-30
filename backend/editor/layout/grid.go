package layout

import (
	"fmt"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
)

// Cell is independent of LVGL handles. Rows and columns are one-based.
type Cell struct {
	Column, Row, Columns, Rows int
	XAlign, YAlign             string
}

// Column-first placement transposes the entire rectangle. Alignment always
// describes the physical axes, so it stays unchanged during the search.
func (c *Cell) transpose() {
	c.Column, c.Row = c.Row, c.Column
	c.Columns, c.Rows = c.Rows, c.Columns
}

func (c Cell) CSS() string {
	if c.Column == 0 {
		return ""
	}
	return fmt.Sprintf(";grid-column:%d / span %d;grid-row:%d / span %d;justify-self:%s;align-self:%s;", c.Column, c.Columns, c.Row, c.Rows, c.XAlign, c.YAlign)
}

// A fixed Flex slot retains the child's intrinsic dimensions. Direction
// assigns the main/cross defaults to the corresponding Grid cell axes.
func slotAlign(v any) string {
	a := strings.TrimPrefix(scalar(v), "flex-")
	if a == "center" || a == "end" || strings.HasPrefix(a, "var(") {
		return a
	}
	return "start"
}

// Place reserves fixed cells before partial and automatic items. The returned
// slice follows input order. Absolute children never occupy a cell.
func (p Plan) Place(items []Item) ([]Cell, error) {
	if p.Mode != Grid {
		return nil, nil
	}
	cells := make([]Cell, len(items))
	columnFirst := strings.HasPrefix(p.FixedDirection, "column")
	reverse := strings.HasSuffix(p.FixedDirection, "-reverse")
	xAlign, yAlign := "start", "start"
	if p.FixedDirection != "" {
		xAlign, yAlign = slotAlign(p.Style["justify-content"]), slotAlign(p.Style["align-items"])
		if columnFirst {
			xAlign, yAlign = yAlign, xAlign
		}
	}
	cols, rows := p.tracks[0], p.tracks[1]
	limitX, limitY := cols, rows
	if cols == 0 {
		limitX = 64
	}
	if rows == 0 {
		limitY = 64
	}
	count := 0
	for i, v := range items {
		if v.Absolute {
			continue
		}
		count++
		c := Cell{Columns: 1, Rows: 1, XAlign: v.XAlign, YAlign: v.YAlign}
		if v.Area != "" && v.Area != "auto" {
			if v.Column != "" || v.Row != "" {
				return nil, fmt.Errorf("%s grid-area 与手动行列不能同时指定", v.ID)
			}
			a, ok := p.areas[v.Area]
			if !ok {
				return nil, fmt.Errorf("%s grid-area %q 未在父级 grid-template-areas 中定义", v.ID, v.Area)
			}
			c.Column, c.Row, c.Columns, c.Rows = a.Column, a.Row, a.Columns, a.Rows
		}
		var err error
		if v.Column != "" {
			c.Column, c.Columns, err = csslv.GridCell(v.Column)
		}
		if err == nil && v.Row != "" {
			c.Row, c.Rows, err = csslv.GridCell(v.Row)
		}
		if err != nil || c.Column+c.Columns-1 > limitX || c.Row+c.Rows-1 > limitY {
			return nil, fmt.Errorf("%s 网格行列或跨度超出范围", v.ID)
		}
		if c.XAlign == "" {
			c.XAlign = xAlign
		}
		if c.YAlign == "" {
			c.YAlign = yAlign
		}
		for _, a := range []string{c.XAlign, c.YAlign} {
			if !(strings.HasPrefix(a, "var(") && !strings.ContainsAny(a, ";{}")) && !slices.Contains([]string{"start", "center", "end", "stretch"}, a) {
				return nil, fmt.Errorf("%s 网格对齐无效", v.ID)
			}
		}
		if columnFirst {
			c.transpose()
		}
		cells[i] = c
	}
	// Transpose the placement search for column flow. The caller still
	// receives cells in document order, with physical column and row values.
	if columnFirst {
		cols, rows = rows, cols
		limitX, limitY = limitY, limitX
	}
	if cols == 0 {
		cols = 1
		if rows != 0 {
			cols = max(1, (count+rows-1)/rows)
		}
		for _, c := range cells {
			cols = max(cols, c.Column+c.Columns-1)
		}
		if cols > 64 {
			return nil, fmt.Errorf("自动列数超限")
		}
	}
	var used [64]uint64
	for fixed := 2; fixed >= 0; fixed-- {
		for k := range cells {
			i := k
			if reverse {
				i = len(cells) - 1 - k
			}
			c := cells[i]
			if items[i].Absolute {
				continue
			}
			axes := 0
			if c.Column > 0 {
				axes++
			}
			if c.Row > 0 {
				axes++
			}
			if axes != fixed {
				continue
			}
			// Search the existing tracks first. Grow an inferred axis only
			// when explicit reservations or spans leave no suitable hole.
			placed := false
			for width := cols; width <= limitX && !placed; width++ {
				for y := 1; y+c.Rows-1 <= limitY && !placed; y++ {
					if c.Row > 0 && c.Row != y {
						continue
					}
					for x := 1; x+c.Columns-1 <= width; x++ {
						if c.Column > 0 && c.Column != x {
							continue
						}
						if width > cols && x+c.Columns-1 < width {
							continue
						}
						mask := (uint64(1)<<c.Columns - 1) << (x - 1)
						free := true
						for j := y - 1; j < y-1+c.Rows; j++ {
							if used[j]&mask != 0 {
								free = false
								break
							}
						}
						if !free {
							continue
						}
						for j := y - 1; j < y-1+c.Rows; j++ {
							used[j] |= mask
						}
						cells[i].Column = x
						cells[i].Row = y
						cols = max(cols, x+c.Columns-1)
						rows = max(rows, y+c.Rows-1)
						placed = true
						break
					}
				}
			}
			if !placed {
				return nil, fmt.Errorf("%s 网格槽位不足或与其他元素重叠", items[i].ID)
			}
		}
	}
	if columnFirst {
		cols, rows = rows, cols
		for i := range cells {
			cells[i].transpose()
		}
	}
	for axis, key := range []string{"grid-template-columns", "grid-template-rows"} {
		if p.tracks[axis] == 0 {
			p.Style[key] = p.trackSpec(axis, max(1, []int{cols, rows}[axis]))
		}
	}
	return cells, nil
}
