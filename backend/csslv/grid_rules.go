package csslv

import (
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
)

type target struct {
	n  node
	el *html.Node
}

func pageTargets(parent *html.Node, nodes []node) ([]target, error) {
	var targets []target
	var add func(*html.Node, []node) error
	add = func(parent *html.Node, nodes []node) error {
		for _, n := range nodes {
			if n.Tag == "" {
				n.Tag = "div"
			}
			if !tagRE.MatchString(n.Tag) {
				return fmt.Errorf("无效标签 %s", n.Tag)
			}
			el := &html.Node{Type: html.ElementNode, Data: n.Tag, Attr: []html.Attribute{{Key: "id", Val: n.ID}, {Key: "class", Val: n.Class}, {Key: "data-type", Val: n.Type}}}
			for k, v := range n.Attrs {
				if k != "id" && k != "class" && k != "data-type" {
					el.Attr = append(el.Attr, html.Attribute{Key: k, Val: v})
				}
			}
			parent.AppendChild(el)
			targets = append(targets, target{n, el})
			if err := add(el, n.Children); err != nil {
				return err
			}
		}
		return nil
	}
	err := add(parent, nodes)
	return targets, err
}

type GridRules struct{ rules []rule }

func flexSlotProperty(key string) bool {
	switch key {
	case "flex-flow", "flex-direction", "flex-wrap", "justify-content", "align-items", "align-content":
		return true
	}
	return false
}

// ParseGridRules extracts structural declarations needed before auto-placement.
func ParseGridRules(sheet string) (*GridRules, error) {
	rules, err := parseRules(sheet, false)
	if err != nil {
		return nil, err
	}
	g := &GridRules{}
	for _, r := range rules {
		switch r.key {
		case "grid-template-areas", "grid-area":
			if r.state != "" {
				return nil, fmt.Errorf("%s 不支持状态选择器", r.key)
			}
		case "display", "grid-template-columns", "grid-template-rows", "grid-column", "grid-row", "justify-self", "align-self":
		default:
			if !flexSlotProperty(r.key) {
				continue
			}
		}
		if r.state == "" {
			g.rules = append(g.rules, r)
		}
	}
	return g, nil
}

type GridStyle map[string]rule

func (s GridStyle) Merge(values map[string]any) {
	s.merge(values, false)
}

func (s GridStyle) MergeFlexSlots(values map[string]any) {
	s.merge(values, true)
}

func (s GridStyle) merge(values map[string]any, fixedSlots bool) {
	for key, r := range s {
		if fixedSlots != flexSlotProperty(key) {
			continue
		}
		if values[key] == nil || r.important {
			values[key] = r.value
		}
	}
}

func (g *GridRules) Match(tree json.RawMessage) (map[string]GridStyle, error) {
	var nodes []node
	if err := json.Unmarshal(tree, &nodes); err != nil {
		return nil, err
	}
	root := &html.Node{Type: html.ElementNode, Data: "html"}
	(&html.Node{Type: html.DocumentNode}).AppendChild(root)
	section := &html.Node{Type: html.ElementNode, Data: "section", Attr: []html.Attribute{{Key: "data-page", Val: "root"}}}
	root.AppendChild(section)
	targets, err := pageTargets(section, nodes)
	if err != nil {
		return nil, err
	}
	if n := len(targets) * len(g.rules); n > maxSelectorMatches {
		return nil, fmt.Errorf("Grid CSS 选择器匹配数量超限（%d / %d）", n, maxSelectorMatches)
	}
	styles := map[string]GridStyle{}
	for _, t := range targets {
		winners := GridStyle{}
		for _, r := range g.rules {
			if r.selector.Match(t.el) && r.wins(winners[r.key]) {
				winners[r.key] = r
			}
		}
		if v := winners["display"].value; v != "grid" && v != "flex" {
			delete(winners, "display")
		}
		if len(winners) > 0 {
			styles[t.n.ID] = winners
		}
	}
	return styles, nil
}
