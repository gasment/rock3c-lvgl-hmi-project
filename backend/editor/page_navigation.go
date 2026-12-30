package editor

import (
	"fmt"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
)

// The navigation matrix and its pages can occur in either order. Resolve
// after lowering (including cached draft leaves), never in the binding loop.
type pageNavigation struct {
	owners     []pageOwner
	conditions map[string]map[string]any
}
type pageOwner struct {
	id, group, variable string
}

func pageVariable(value any) string {
	s := strings.TrimSpace(scalar(value))
	if strings.HasPrefix(s, "var(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[4 : len(s)-1])
	}
	if csslv.Variable.MatchString(s) {
		return s
	}
	return ""
}

func (p *pageNavigation) record(n *scene.Node, c map[string]any) error {
	if n.Options[23] == 1 {
		if p.conditions == nil {
			p.conditions = make(map[string]map[string]any)
		}
		v, ok := c["show_container"]
		if !ok {
			v = c["container_show"]
		}
		p.conditions[n.ID], _ = v.(map[string]any)
	}
	raw, ok := c["page_group"]
	if !ok || raw == "" {
		return nil
	}
	name, valid := raw.(string)
	if !valid || strings.TrimSpace(name) == "" || len(name) > 128 {
		return fmt.Errorf("page_group 需要非空显隐组名（最多 128 字节）")
	}
	if n.Type != "buttonmatrix" || c["one_checked"] != true {
		return fmt.Errorf("page_group 仅支持固定按钮矩阵且需要 one_checked: true")
	}
	source := strings.TrimSpace(scalar(c["checked_button"]))
	variable := pageVariable(source)
	if variable == "" || !strings.HasPrefix(source, "var(") {
		return fmt.Errorf("page_group 需要 checked_button: var(--变量名)")
	}
	p.owners = append(p.owners, pageOwner{n.ID, name, variable})
	return nil
}

// SCN3/4 mode 3 is an ordered exclusive group. Word 26 holds a one-based
// key rank in this mode (only mode 2 consumes the word as stagger ms).
func (b *builder) resolveNavigation(nodes []scene.Node) error {
	p := b.navigation
	if len(p.owners) == 0 {
		return nil
	}
	byID := map[string]*scene.Node{}
	pages := map[int32][]*scene.Node{}
	var index func([]scene.Node)
	index = func(list []scene.Node) {
		for i := range list {
			n := &list[i]
			if n.ButtonMatrix != nil {
				byID[n.ID] = n
			}
			if len(n.Options) >= 27 && n.Options[23] == 1 {
				pages[n.Options[22]] = append(pages[n.Options[22]], n)
			}
			index(n.Children)
		}
	}
	index(nodes)
	seen := map[string]string{}
	for _, owner := range p.owners {
		if other := seen[owner.group]; other != "" {
			return fmt.Errorf("%s 与 %s 重复指定 page_group %s", owner.id, other, owner.group)
		}
		seen[owner.group] = owner.id
		group := pages[b.groups[owner.group]]
		if len(group) == 0 {
			return fmt.Errorf("%s · page_group %s 找不到 exclusive 显隐组", owner.id, owner.group)
		}
		matrix := byID[owner.id]
		if matrix == nil {
			return fmt.Errorf("%s · page_group 缺少矩阵", owner.id)
		}
		rank := map[string]int32{}
		for i, k := range matrix.ButtonMatrix.Keys {
			rank[k.ID] = int32(i + 1)
		}
		for _, n := range group {
			show := p.conditions[n.ID]
			key := scalar(show["equals"])
			if n == matrix || pageVariable(show["variable"]) != owner.variable || rank[key] == 0 {
				return fmt.Errorf("%s · %s 的 page_group 需要 show_container 使用 variable: %s，equals 对应按键 ID", n.ID, owner.id, owner.variable)
			}
			// Never mutate a reusable cached leaf when the matrix changes.
			n.Options = slices.Clone(n.Options)
			n.Options[23], n.Options[26] = 3, rank[key]
		}
	}
	return nil
}
