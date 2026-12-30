package layout

import (
	"fmt"
	"regexp"
	"strings"
)

var areaName = regexp.MustCompile("^(?:--|-?[_\\p{L}])[-_\\p{L}\\p{N}]*$")

// parseAreas compiles a quoted CSS row list to one-based, rectangular cells.
func parseAreas(src string) (map[string]Cell, [2]int, error) {
	var size [2]int
	areas := map[string]Cell{}
	counts := map[string]int{}
	for s := strings.TrimSpace(src); s != ""; {
		q := s[0]
		end := strings.IndexByte(s[1:], q) + 1
		if (q != '"' && q != '\'') || end == 0 || strings.ContainsAny(s[1:end], "\r\n") {
			return nil, size, fmt.Errorf("每行需要成对的单引号或双引号")
		}
		fields := strings.Fields(s[1:end])
		s = strings.TrimSpace(s[end+1:])
		if len(fields) == 0 || len(fields) > 64 || size[1] >= 64 || size[0] != 0 && size[0] != len(fields) {
			return nil, size, fmt.Errorf("每行列数需相同，行列范围 1～64")
		}
		size[0] = len(fields)
		size[1]++
		for i, name := range fields {
			if strings.Trim(name, ".") == "" {
				continue
			}
			switch strings.ToLower(name) {
			case "auto", "span", "default", "inherit", "initial", "unset", "revert", "revert-layer", "none":
				return nil, size, fmt.Errorf("不能使用保留字 %q", name)
			}
			if !areaName.MatchString(name) {
				return nil, size, fmt.Errorf("无效区域名 %q，请用空格分隔单元格", name)
			}
			c := areas[name]
			x, y := i+1, size[1]
			if c.Column == 0 {
				c.Column, c.Row = x, y
			}
			right := max(c.Column+c.Columns-1, x)
			c.Column = min(c.Column, x)
			c.Columns, c.Rows = right-c.Column+1, y-c.Row+1
			areas[name] = c
			counts[name]++
		}
	}
	if size[1] == 0 {
		return nil, size, fmt.Errorf("缺少区域行")
	}
	for name, c := range areas {
		if counts[name] != c.Columns*c.Rows {
			return nil, size, fmt.Errorf("区域 %q 必须是连续矩形", name)
		}
	}
	return areas, size, nil
}
