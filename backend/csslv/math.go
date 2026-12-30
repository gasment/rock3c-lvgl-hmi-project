package csslv

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Evaluate dimensionally compatible CSS math only. A percentage plus a
// length needs a live layout reference and cannot become one native slot.
type quantity struct {
	n    float64
	unit string
}

func mathValue(s string, depth int) (quantity, error) {
	s = strings.TrimSpace(s)
	bad := func() (quantity, error) {
		return quantity{}, fmt.Errorf("不支持的 CSS 数学表达式或混合单位 %q", s)
	}
	if depth > 32 || s == "" {
		return bad()
	}
	level, at, prec := 0, -1, 3
	for i, c := range s {
		switch c {
		case '(':
			level++
		case ')':
			level--
			if level < 0 {
				return bad()
			}
		case '+', '-', '*', '/':
			if level != 0 || i == 0 {
				continue
			}
			p := 2
			if c == '+' || c == '-' {
				if s[i-1] != ' ' || i+1 >= len(s) || s[i+1] != ' ' {
					continue
				}
				p = 1
			}
			if p <= prec {
				at = i
				prec = p
			}
		}
	}
	if level != 0 {
		return bad()
	}
	if at >= 0 {
		a, e := mathValue(s[:at], depth+1)
		if e != nil {
			return a, e
		}
		b, e := mathValue(s[at+1:], depth+1)
		if e != nil {
			return b, e
		}
		switch s[at] {
		case '+', '-':
			if a.unit != b.unit {
				return bad()
			}
			if s[at] == '-' {
				b.n = -b.n
			}
			a.n += b.n
		case '*':
			if a.unit != "" && b.unit != "" {
				return bad()
			}
			a.n *= b.n
			a.unit += b.unit
		case '/':
			if b.unit != "" || b.n == 0 {
				return bad()
			}
			a.n /= b.n
		}
		return a, nil
	}
	if name, args, ok := strings.Cut(s, "("); ok {
		if !strings.HasSuffix(args, ")") {
			return bad()
		}
		args = args[:len(args)-1]
		if name == "" || name == "calc" {
			return mathValue(args, depth+1)
		}
		if name != "clamp" && name != "min" && name != "max" {
			return bad()
		}
		parts := split(args, ',')
		if len(parts) == 0 || name == "clamp" && len(parts) != 3 {
			return bad()
		}
		var v quantity
		var nums []float64
		for i, p := range parts {
			q, e := mathValue(p, depth+1)
			if e != nil || i > 0 && q.unit != v.unit {
				return bad()
			}
			nums = append(nums, q.n)
			if i == 0 {
				v = q
			} else if name == "min" {
				v.n = min(v.n, q.n)
			} else if name == "max" {
				v.n = max(v.n, q.n)
			}
		}
		if name == "clamp" {
			v.n = max(nums[0], min(nums[1], nums[2]))
		}
		return v, nil
	}
	unit := ""
	for _, u := range []string{"px", "%", "deg"} {
		if strings.HasSuffix(s, u) {
			unit = u
			break
		}
	}
	n, e := strconv.ParseFloat(strings.TrimSuffix(s, unit), 64)
	if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return bad()
	}
	return quantity{n, unit}, nil
}
