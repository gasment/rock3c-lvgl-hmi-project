package csslv

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
	"golang.org/x/net/html"
)

const MaxStyleSlots = 65536
const maxSelectorMatches = 2000000

type Program struct {
	PreviewCSS string                                  `json:"-"`
	Groups     map[string]map[string]map[string]string `json:"groups,omitempty"`
	Defaults   map[string]string                       `json:"defaults,omitempty"`
	Slots      []Slot                                  `json:"slots,omitempty"`
}

// SlotCount includes the per-row bindings expanded from compact list styles.
func (p *Program) SlotCount() int {
	if p == nil {
		return 0
	}
	n := len(p.Slots)
	for i := range p.Slots {
		if d := p.Slots[i].Dynamic; d != nil && d.RowPath != "" {
			n += d.RowCount - 1
		}
	}
	return n
}

type Slot struct {
	Dynamic  *Dynamic `json:"dynamic,omitempty"`
	Item     string   `json:"item,omitempty"`
	Part     string   `json:"part,omitempty"`
	Page     string   `json:"page"`
	Widget   string   `json:"widget"`
	State    string   `json:"state,omitempty"`
	Property string   `json:"property"`
	Type     string   `json:"type"`
	// Explicit null clears a previous slot when decoding into a reused project.
	Value any    `json:"value"`
	Expr  string `json:"expr,omitempty"`
	Codec string `json:"codec,omitempty"`
}
type PartDeclaration struct{ Item, Part, State, Style string }
type DraftNode struct {
	PartStyles                  []PartDeclaration
	ID, Class, Tag, Type, Style string
	Attrs                       map[string]string
	Children                    []node
}
type node = DraftNode
type rule struct {
	group, variant    string
	selector          cascadia.Sel
	order             int
	state, key, value string
	important         bool
}

var importantRE = regexp.MustCompile("(?i)!\\s*important\\s*$")
var stateRE = regexp.MustCompile(":(active|hover|focus|disabled|checked|focus-visible)$")
var tagRE = regexp.MustCompile("^[a-z][a-z0-9-]*$")

func parseRules(src string, inline bool) ([]rule, error) {
	if len(src) > 256<<10 {
		return nil, fmt.Errorf("CSS 超过 256 KiB")
	}
	p := css.NewParser(parse.NewInputString(src), inline)
	var out, selectors []rule
	if inline {
		selectors = []rule{{}}
	}
	for {
		g, _, data := p.Next()
		var b strings.Builder
		for _, v := range p.Values() {
			b.Write(v.Data)
		}
		s := strings.TrimSpace(b.String())
		switch g {
		case css.ErrorGrammar:
			if p.Err() != io.EOF {
				return nil, p.Err()
			}
			return out, nil
		case css.CommentGrammar:
		case css.QualifiedRuleGrammar, css.BeginRulesetGrammar:
			if len(s) > 512 || strings.Count(s, "(") > 12 || len(selectors) >= 128 {
				return nil, fmt.Errorf("选择器超限")
			}
			r := rule{}
			if m := stateRE.FindStringSubmatch(s); m != nil {
				r.state = map[string]string{"active": "pressed", "hover": "hovered", "focus": "focused", "disabled": "disabled", "checked": "checked", "focus-visible": "focus_key"}[m[1]]
				s = strings.TrimSuffix(s, m[0])
				if s == "" || strings.ContainsAny(s[len(s)-1:], " >+~") {
					s += "*"
				}
			}
			if m := groupSelector.FindStringSubmatch(s); m != nil {
				r.group, r.variant = m[1], m[2]+m[3]+m[4]
				s = ":root"
			}
			sel, e := cascadia.Parse(s)
			if e != nil {
				return nil, fmt.Errorf("选择器 %q: %w", s, e)
			}
			r.selector = sel
			selectors = append(selectors, r)
		case css.EndRulesetGrammar:
			selectors = nil
		case css.DeclarationGrammar, css.CustomPropertyGrammar:
			for _, r := range selectors {
				r.order = len(out)
				r.key = string(data)
				r.important = importantRE.MatchString(s)
				r.value = strings.TrimSpace(importantRE.ReplaceAllString(s, ""))
				if len(r.value) > 4096 || len(out) >= 4096 {
					return nil, fmt.Errorf("声明超限")
				}
				out = append(out, r)
			}
		default:
			return nil, fmt.Errorf("未支持的 CSS 规则 %s", data)
		}
	}
}
func (r rule) wins(old rule) bool {
	if old.key == "" {
		return true
	}
	if r.important != old.important {
		return r.important
	}
	if r.selector == nil {
		return true
	}
	if old.selector == nil {
		return false
	}
	a, b := r.selector.Specificity(), old.selector.Specificity()
	if r.state != "" {
		a[1]++
	}
	if old.state != "" {
		b[1]++
	}
	if a == b {
		return r.order >= old.order
	}
	return !a.Less(b)
}

type builder struct {
	uniform              bool
	nativeBackground     bool
	transitionBackground bool
	solidTemplates       map[string]bool
	signedPadding        bool
	vars                 map[string]string
	slots                map[string]Slot
	winners              map[string]rule
	rule                 rule
	page, id             string
}

func (b *builder) put(prop, kind string, v any) {
	key := b.rule.state + "/" + prop
	if !b.rule.wins(b.winners[key]) {
		return
	}
	b.winners[key] = b.rule
	b.slots[key] = Slot{Page: b.page, Widget: b.id, State: b.rule.state, Property: prop, Type: kind, Value: v}
}
func (b *builder) value(prop, codec, v string) error {
	kind := "int"
	if codec == "asset" {
		kind = "string"
	}
	if codec == "rgb" {
		kind = "color"
	}
	if varStart.MatchString(v) {
		key := b.rule.state + "/" + prop
		if b.rule.wins(b.winners[key]) {
			b.put(prop, kind, nil)
			s := b.slots[key]
			s.Expr = v
			s.Codec = codec
			b.slots[key] = s
		}
		return nil
	}
	val, e := Convert(codec, v)
	if e != nil {
		return e
	}
	b.put(prop, kind, val)
	return nil
}

// Compile mirrors the editor element tree, without executing HTML or JS.
type styleDocument struct {
	Templates    map[string]Template
	GridResolved bool `json:"grid_resolved"`
	CSS          string
	Pages        map[string]struct{ Containers, Popups []node }
}

func Compile(layout json.RawMessage, globals map[string]string) (*Program, error) {
	var doc styleDocument
	if err := json.Unmarshal(layout, &doc); err != nil {
		return nil, err
	}
	return compileDocument(doc, globals, nil)
}
func compileDocument(doc styleDocument, globals map[string]string, draft *DraftStyles) (*Program, error) {
	if doc.Templates == nil {
		doc.Templates = map[string]Template{}
	}
	sheet, err := ExtractTemplates(doc.CSS, doc.Templates)
	if err != nil {
		return nil, err
	}
	doc.CSS = sheet
	rules, e := parseRules(doc.CSS, false)
	if e != nil {
		return nil, e
	}
	p := &Program{Defaults: map[string]string{}}
	if strings.Contains(doc.CSS, "var(--hmi-js-sheet-") {
		p.PreviewCSS = doc.CSS
	}
	root := &html.Node{Type: html.ElementNode, Data: "html"}
	(&html.Node{Type: html.DocumentNode}).AppendChild(root)
	normal, e := p.collectVariables(rules)
	if e != nil {
		return nil, e
	}
	vars := p.Variables(globals)
	if draft != nil {
		draft.begin(doc, vars)
		p.Slots = draft.scratch[:0]
	}
	budget := maxSelectorMatches
	// Many selectors and row styles may share the same template source.
	solidTemplates := make(map[string]bool)
	for _, page := range slices.Sorted(maps.Keys(doc.Pages)) {
		data := doc.Pages[page]
		parent := &html.Node{Type: html.ElementNode, Data: "section", Attr: []html.Attribute{{Key: "data-page", Val: page}}}
		root.AppendChild(parent)
		targets, err := pageTargets(parent, append(data.Containers, data.Popups...))
		if err != nil {
			return nil, err
		}
		for _, t := range targets {
			start, remaining := len(p.Slots), budget
			if draft != nil && draft.hit(t, normal, p, &budget) {
				if budget < 0 {
					return nil, fmt.Errorf("%s/%s CSS 选择器匹配数量超限（%d / %d）", page, t.n.ID, maxSelectorMatches-budget, maxSelectorMatches)
				}
				if len(p.Slots) > MaxStyleSlots {
					return nil, fmt.Errorf("%s/%s CSS 样式槽超限（%d / %d）", page, t.n.ID, len(p.Slots), MaxStyleSlots)
				}
				continue
			}
			gradientParts := map[string]bool{}
			sharedTimings := map[string][]string{}
			for _, decl := range t.n.PartStyles {
				if strings.Contains(decl.Style, "background") && (strings.Contains(decl.Style, "linear-gradient(") || strings.Contains(decl.Style, "--hmi-js-") || strings.Contains(decl.Style, "transition")) {
					gradientParts[decl.Part] = true
				}
			}
			for j := -1; j < len(t.n.PartStyles); j++ {
				style, part, state := t.n.Style, "", ""
				base := normal
				if t.n.Attrs["data-toast"] != "" {
					base = nil
				}
				if j >= 0 {
					desc := t.n.PartStyles[j]
					style, part, state = desc.Style, desc.Part, desc.State
					if part != "scrollbar" && part != "cursor" && part != "placeholder" && part != "image" && part != "line" && part != "items" && !matrixtext.IsText(part) && part != "container" && part != "main" && part != "indicator" && part != "knob" && part != "bubble" && !(part == "selected" && t.n.Attrs["data-widget"] == "roller") && !((part == "selected" || part == "list") && t.n.Attrs["data-widget"] == "dropdown") {
						return nil, fmt.Errorf("不支持部件 %s", part)
					}
					base = nil
				}
				b := builder{
					page: page, id: t.n.ID, vars: vars, slots: map[string]Slot{}, winners: map[string]rule{},
					solidTemplates: solidTemplates,
					signedPadding:  part == "knob", uniform: part != "",
					nativeBackground: part == "container" || part == "image" || part == "line" || matrixtext.IsText(part) || part == "" || part == "main" || part == "indicator" || part == "knob" || part == "bubble" || part == "selected" || part == "list",
				}
				circular := t.n.Attrs["data-slider"] == "circular"
				arcPaint := circular && (part == "" || part == "main" || part == "indicator")
				inline, e := parseRules(style, true)
				if e != nil {
					return nil, fmt.Errorf("%s: %w", b.id, e)
				}
				b.transitionBackground = gradientParts[part]
				for _, set := range [][]rule{base, inline} {
					for _, r := range set {
						if r.key == "transition" && strings.Contains(strings.ToLower(r.value), "background") && (r.selector == nil || r.selector.Match(t.el)) {
							b.transitionBackground = true
						}
					}
				}
				for i := range inline {
					inline[i].order += len(rules)
				}
				for _, set := range [][]rule{base, inline} {
					budget -= len(set)
					if budget < 0 {
						return nil, fmt.Errorf("%s/%s CSS 选择器匹配数量超限（%d / %d）", page, b.id, maxSelectorMatches-budget, maxSelectorMatches)
					}
					for _, r := range set {
						if doc.GridResolved && j < 0 && r.selector != nil && (r.key == "grid-template-areas" || r.key == "grid-area") {
							continue
						}
						// Fixed Flex has already converted its parent direction and
						// alignment into per-child native Grid placements.
						if j < 0 && t.n.Attrs["data-flex-fixed"] != "" && r.selector != nil && flexSlotProperty(r.key) {
							continue
						}
						if r.selector != nil && !r.selector.Match(t.el) {
							continue
						}
						if arcPaint {
							// Arc paints have no gradient stops or rectangular outline.
							// Use the solid-color codec even for a variable or JS result.
							if err := arcRule(&r, part); err != nil {
								return nil, fmt.Errorf("%s/%s: %w", page, b.id, err)
							}
						} else if circular && part == "knob" && r.key == "border-radius" && r.value == "50%" {
							r.value = "32767px"
						}
						if r.key == "animation" && !b.nativeBackground {
							return nil, fmt.Errorf("%s.%s 不支持背景动画", b.id, part)
						}
						if r.key == "transition" {
							if r.state != "" || state != "" && state != "default" {
								return nil, fmt.Errorf("%s 的 transition 请写在普通样式或 default 下", b.id)
							}
							b.rule = r
							if err := b.transition(r.value); err != nil {
								return nil, fmt.Errorf("%s: %w", b.id, err)
							}
							continue
						}
						if part == "scrollbar" {
							switch r.key {
							case "width", "border-radius", "background-color", "opacity", "padding", "padding-left", "padding-right", "padding-top", "padding-bottom", "border", "border-width", "border-color", "border-style":
							case "background":
								r.key = "background-color"
								if r.value == "none" {
									r.value = "transparent"
								}
							default:
								return nil, fmt.Errorf("%s.styles.scrollbar 不支持 %s", b.id, r.key)
							}
						}
						if (part == "image" || part == "line" || matrixtext.IsText(part)) && r.key == "background" && r.value == "none" {
							r.value = "transparent"
						}
						b.rule = r
						if t.n.Attrs["data-widget"] != "dropdown" && (part == "bubble" || part == "indicator" || part == "knob" || part == "main" && t.n.Attrs["data-widget"] != "input" && t.n.Attrs["data-widget"] != "roller") {
							padding := r.key == "padding" || strings.HasPrefix(r.key, "padding-")
							if !(padding && part != "indicator") && !slices.Contains([]string{"animation", "background", "background-color", "border", "border-width", "border-style", "border-color", "border-radius", "box-shadow", "outline", "outline-width", "outline-color", "outline-offset", "outline-style", "opacity"}, r.key) {
								if !(part == "bubble" && (r.key == "font-family" || r.key == "color" || r.key == "font-size" || r.key == "letter-spacing")) && (t.n.Attrs["data-toast"] != "text" || !slices.Contains([]string{"color", "letter-spacing", "text-align", "font-size"}, r.key)) {
									return nil, fmt.Errorf("%s.%s.%s 不支持 %s", b.id, part, state, r.key)
								}
							}
						}
						if handled, err := b.dynamic(r, doc.Templates, t.n.Attrs); handled {
							if err != nil {
								return nil, fmt.Errorf("%s/%s %s: %w", page, b.id, r.key, err)
							}
							continue
						}
						if (part == "image" || part == "line" || matrixtext.IsText(part)) && (r.key == "right" || r.key == "bottom") {
							if err := b.length("offset_"+r.key, r.value, true, false); err != nil {
								return nil, err
							}
							continue
						}
						if err := b.apply(r.key, r.value); err != nil {
							return nil, fmt.Errorf("%s/%s %s: %s — %w", page, b.id, r.key, r.value, err)
						}
					}
				}
				// A key-local shorthand replaces the complete shared timeline.
				// Emit zero overrides only for properties declared on the shared key.
				if j >= 0 && t.n.PartStyles[j].Item != "" && b.winners["/tr_bg"].key == "transition" {
					for _, prop := range sharedTimings[part] {
						key := "/" + prop
						if _, has := b.slots[key]; !has {
							b.slots[key] = Slot{Page: page, Widget: b.id, Property: prop, Type: "int", Value: 0}
						}
					}
				}
				// A state rule still competes with default declarations, including
				// inline styles and !important. LVGL would always prefer the state.
				for key, s := range b.slots {
					if s.State != "" && !b.winners[key].wins(b.winners["/"+s.Property]) {
						delete(b.slots, key)
					}
				}
				if tr := b.slots["/tr_transform"]; tr.Value != nil && tr.Value != 0 {
					for key, slot := range b.slots {
						if slot.Dynamic != nil && slot.Dynamic.Key == "transform" {
							slot.Dynamic.TranslateOnly = true
							if slot.Dynamic.Name != "" && (slot.Property == "transform_rotation" || strings.HasPrefix(slot.Property, "transform_scale_")) {
								delete(b.slots, key)
								continue
							}
						}
						if slot.Property == "transform_rotation" || strings.HasPrefix(slot.Property, "transform_scale_") {
							return nil, fmt.Errorf("%s 的 transform 过渡仅支持 translate、translateX、translateY 和 none", b.id)
						}
					}
				}
				b.compactCorners()
				if err := b.flow(); err != nil {
					return nil, fmt.Errorf("%s/%s: %w", page, b.id, err)
				}
				for _, key := range slices.Sorted(maps.Keys(b.slots)) {
					slot := b.slots[key]
					if arcPaint && strings.HasPrefix(slot.Property, "tr_") && slot.Property != "tr_bg" && slot.Property != "tr_opacity" &&
						(part != "" || !slices.Contains([]string{"tr_width", "tr_height", "tr_transform", "tr_left", "tr_top"}, slot.Property)) {
						return nil, fmt.Errorf("%s 圆环的轨道与填充仅支持背景色和透明度过渡", b.id)
					}
					if (slot.Property == "tr_width" || slot.Property == "tr_height") && part != "" && part != "main" {
						return nil, fmt.Errorf("%s.%s 尺寸过渡仅支持控件本体，独立按钮请使用 style.transition", b.id, part)
					}
					if part == "scrollbar" && slot.Property == "width_pct" {
						return nil, fmt.Errorf("%s.styles.scrollbar.width 需要像素尺寸", b.id)
					}
					if part == "scrollbar" || part == "list" || part == "selected" || part == "bubble" || part == "main" || part == "indicator" || part == "knob" || part == "cursor" || part == "placeholder" || part == "items" && (t.n.Attrs["data-widget"] == "pinpad" || t.n.Attrs["data-widget"] == "softkeyboard") {
						slot.Part = part
						if part != "main" && slot.Property == "opa_layered" {
							slot.Property = "opa"
						}
						if strings.HasPrefix(slot.Property, "radius_") {
							return nil, fmt.Errorf("%s.%s 需要统一圆角", b.id, part)
						}
					} else if part == "image" || part == "line" || matrixtext.IsText(part) {
						if strings.HasSuffix(slot.Property, "_pct") {
							return nil, fmt.Errorf("%s.%s.%s 需要像素尺寸", b.id, part, strings.TrimSuffix(slot.Property, "_pct"))
						}
						if strings.HasPrefix(slot.Property, "radius_") {
							return nil, fmt.Errorf("%s.%s 需要统一圆角", b.id, part)
						}
						if slot.Property == "bg_grad_dir" && slot.Value == 0 && slot.Expr == "" && !gradientParts[part] {
							continue
						}
						slot.Item = t.n.PartStyles[j].Item
						slot.Part = part
					} else if part != "" {
						slot.Item = t.n.PartStyles[j].Item
						// Omit redundant resets on solid-only virtual parts.
						if slot.Property == "bg_grad_dir" && slot.Value == 0 && slot.Expr == "" && !gradientParts[part] {
							continue
						}
						switch slot.Property {
						case "bg_grad_dir", "bg_grad_color", "bg_main_opa", "bg_grad_opa", "bg_main_stop", "bg_grad_stop", "bg_grad_angle":
						case "pad_left", "pad_top", "pad_bottom", "pad_right", "anim_bg", "tr_bg", "tr_border", "tr_opacity", "opa_layered":
						case "bg_color", "bg_opa", "border_color", "border_opa", "border_width", "radius", "text_color", "text_opa", "text_letter_space", "text_line_space", "shadow_color", "shadow_opa", "shadow_width", "shadow_offset_x", "shadow_offset_y", "shadow_spread":
						default:
							return nil, fmt.Errorf("%s.%s.%s 不支持 %s", b.id, part, state, slot.Property)
						}
						slot.Part = part
					}
					// Resolve after the cascade, including a later color declaration.
					if (slot.Property == "shadow_color" || slot.Property == "shadow_opa") && slot.Value == "currentColor" {
						prop := strings.Replace(slot.Property, "shadow_", "text_", 1)
						src, ok := b.slots[slot.State+"/"+prop]
						if !ok {
							src, ok = b.slots["/"+prop]
						}
						if ok {
							slot.Value, slot.Expr, slot.Codec, slot.Dynamic = src.Value, src.Expr, src.Codec, src.Dynamic
						} else if prop == "text_color" {
							slot.Value = "#000000"
						} else {
							slot.Value = 255
						}
					}
					if slot.Expr != "" && slot.Dynamic == nil {
						v, e := Resolve(slot.Expr, vars, func(string) {})
						if e == nil {
							slot.Value, e = Convert(slot.Codec, v)
						}
						if e != nil {
							return nil, fmt.Errorf("%s/%s %s: %w", page, b.id, key, e)
						}
					}
					if len(p.Slots) >= MaxStyleSlots {
						return nil, fmt.Errorf("%s/%s CSS 样式槽超限（%d / %d）", page, b.id, len(p.Slots)+1, MaxStyleSlots)
					}
					if part != "" {
						slot.State = state
					}
					if slot.Item == "" && part != "" && strings.HasPrefix(slot.Property, "tr_") {
						sharedTimings[part] = append(sharedTimings[part], slot.Property)
					}
					p.Slots = append(p.Slots, slot)
				}
			}
			if draft != nil {
				draft.store(t, normal, p.Slots[start:], remaining-budget)
			}
		}
	}
	// Row templates stay compact in the saved CSS program. Count the real
	// binding cost before expanding them in either editor or native mode.
	projected := len(p.Slots)
	for _, slot := range p.Slots {
		if d := slot.Dynamic; d != nil && d.RowPath != "" {
			if slot.Item != "" || d.RowCount < 1 || d.RowCount > 64 || d.Name == "" {
				return nil, fmt.Errorf("%s 列表样式参数无效", slot.Widget)
			}
			projected += d.RowCount - 1
			if projected > MaxStyleSlots {
				return nil, fmt.Errorf("%s/%s 列表展开后 CSS 样式槽超限（%d / %d）", slot.Page, slot.Widget, projected, MaxStyleSlots)
			}
		}
	}
	if draft != nil {
		draft.commit()
		draft.scratch = p.Slots
	}
	if len(p.Slots) == 0 && len(p.Defaults) == 0 {
		return nil, nil
	}
	return p, nil
}
