// Package editor lowers the versioned editing document into the scene compiler's
// element tree. Author YAML is kept verbatim in the persisted project.
package editor

import (
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"regexp"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/layout"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strconv"
	"strings"
)

const Empty = `{"version":4,"css":"","children":[]}`

type Element struct {
	UID      string    `json:"uid"`
	ID       string    `json:"id"`
	Type     string    `json:"type"`
	Ref      string    `json:"ref,omitempty"`
	YAML     string    `json:"yaml"`
	Children []Element `json:"children,omitempty"`
}
type Tab struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
type Document struct {
	Toast        string               `json:"toast,omitempty"`
	Keyboard     string               `json:"keyboard,omitempty"`
	CSSTabs      []Tab                `json:"cssTabs,omitempty"`
	ResourceTabs []Tab                `json:"resourceTabs,omitempty"`
	Resources    string               `json:"resources,omitempty"`
	Version      int                  `json:"version"`
	CSS          string               `json:"css"`
	Children     []Element            `json:"children"`
	Popups       []Element            `json:"popups,omitempty"`
	Components   map[string][]Element `json:"components,omitempty"`
}
type Result struct {
	Toast         *ToastConfig
	Resources     string
	Actions       map[string]map[string]any
	ButtonActions map[string][]widget.ButtonAction
	Nodes         []scene.Node
	Bindings      []binding.Definition
	Raw           json.RawMessage
}

var idPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")
var effectNames = []string{"none", "fade", "rise", "zoom", "left", "right", "top", "bottom", "cover-right", "sink-right"}

func Decode(raw json.RawMessage) (Document, error) {
	var d Document
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, err
	}
	if d.Version != 4 || d.Children == nil {
		return d, fmt.Errorf("需要 v4 children 数组")
	}
	for _, tabs := range [][]Tab{d.CSSTabs, d.ResourceTabs} {
		names := map[string]bool{}
		for _, t := range tabs {
			if strings.TrimSpace(t.Name) == "" || names[t.Name] || len(t.Name) > 192 {
				return d, fmt.Errorf("标签名称为空、重复或过长")
			}
			names[t.Name] = true
		}
	}
	if len(d.CSSTabs) > 0 {
		var parts []string
		for _, tab := range d.CSSTabs {
			parts = append(parts, tab.Text)
		}
		d.CSS = strings.Join(parts, "\n")
	}
	if len(d.ResourceTabs) > 0 {
		all := map[string]any{}
		for _, tab := range d.ResourceTabs {
			if strings.TrimSpace(tab.Text) == "" {
				continue
			}
			var part struct {
				Resources map[string]any `yaml:"resources"`
			}
			dec := yaml.NewDecoder(strings.NewReader(tab.Text))
			dec.KnownFields(true)
			if e := dec.Decode(&part); e != nil {
				return d, fmt.Errorf("%s: %w", tab.Name, e)
			}
			if part.Resources == nil || dec.Decode(new(any)) != io.EOF {
				return d, fmt.Errorf("%s 需要一份 resources 映射", tab.Name)
			}
			for id, s := range part.Resources {
				if _, dup := all[id]; dup {
					return d, fmt.Errorf("跨标签重复资源 ID %s", id)
				}
				all[id] = s
			}
		}
		raw, err := yaml.Marshal(map[string]any{"resources": all})
		if err != nil {
			return d, err
		}
		d.Resources = string(raw)
	}
	return d, nil
}
func scalar(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func intField(c map[string]any, key string, def, lo, hi int) (int, error) {
	v, ok := c[key]
	if !ok {
		return def, nil
	}
	n, e := strconv.Atoi(scalar(v))
	if e != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s 需要 %d 至 %d 的整数", key, lo, hi)
	}
	return n, nil
}
func cssLength(v any) string { return layout.Length(v) }
func readConfig(text string) (map[string]any, error) {
	c := map[string]any{}
	if strings.TrimSpace(text) == "" {
		return c, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	if e := dec.Decode(&c); e != nil {
		return nil, e
	}
	var next any
	if dec.Decode(&next) != io.EOF || c == nil {
		return nil, fmt.Errorf("每个容器需要一份 YAML 映射")
	}
	for _, k := range []string{"top", "fitWidth", "fitHeight"} {
		if v, ok := c[k]; ok {
			if _, ok := v.(bool); !ok {
				return nil, fmt.Errorf("%s 需要布尔值", k)
			}
		}
	}
	return c, nil
}
func motions(c map[string]any, opts []int32) error {
	for i, phase := range []string{"enter", "exit"} {
		effect := scalar(c[phase+"Effect"])
		if effect == "" {
			effect = "none"
		}
		id := slices.Index(effectNames, effect)
		if id < 0 || i == 0 && id == 9 || i == 1 && id == 8 {
			return fmt.Errorf("%s 动画无效", phase)
		}
		distance, drop, scale := 96, 0, 1.
		switch effect {
		case "rise":
			distance = 32 - i*4
			scale = .95
		case "zoom":
			scale = .85
		case "cover-right":
			distance = 1145
		case "sink-right":
			distance = 180
			drop = 70
			scale = .82
		}
		duration, e := intField(c, phase+"Duration", 400-i*40, 0, 10000)
		if e != nil {
			return e
		}
		distance, e = intField(c, phase+"Distance", distance, 0, 1280)
		if e != nil {
			return e
		}
		drop, e = intField(c, phase+"Drop", drop, 0, 800)
		if e != nil {
			return e
		}
		if v, ok := c[phase+"Scale"]; ok {
			scale, e = strconv.ParseFloat(scalar(v), 64)
			if e != nil || !(scale >= 0 && scale <= 2) {
				return fmt.Errorf("缩放系数需要 0–2")
			}
		}
		copy(opts[1+5*i:], []int32{int32(id), int32(duration), int32(distance), int32(drop), int32(scale*256 + .5)})
	}
	for i, key := range []string{"mixDuration", "fitGrowLead", "fitShrinkDelay"} {
		n, e := intField(c, key, []int{0, 200, 200}[i], []int{0, -10000, -10000}[i], 10000)
		if e != nil {
			return e
		}
		opts[11+i] = int32(n)
	}
	return nil
}
func mergeStyles(v any) (map[string]any, error) {
	return collectStyles(v, false)
}
func collectStyles(v any, grouped bool) (map[string]any, error) {
	out := map[string]any{}
	if v == nil {
		return out, nil
	}
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("样式需要键值映射或映射列表")
		}
		for k, v := range m {
			nested := grouped && (k == "text" || k == "container" || k == "font-family" || k == "background-image")
			if strings.ContainsAny(k, ";{}") || (!nested && !csslv.IsTemplate(scalar(v)) && strings.ContainsAny(scalar(v), ";{}")) || strings.HasPrefix(k, "--") {
				return nil, fmt.Errorf("样式声明无效 %s", k)
			}
			out[k] = v
		}
	}
	return out, nil
}

type item struct {
	node      scene.Node
	z         int
	placement layout.Item
}
type builder struct {
	draft      *Draft
	popupRoots bool
	hasInput   bool
	templates  map[string]csslv.Template
	skeleton   bool
	gridStyles map[string]csslv.GridStyle
	registry   registry
	groups     map[string]int32
	modes      map[string]int
	navigation pageNavigation
	doc        Document
	result     Result
	ids, uids  map[string]bool
	count      int
}

// Keep JS out of CSS syntax. The browser receives only a variable reference.
func (b *builder) styleValue(entity, value string, context ...any) string {
	if !csslv.IsTemplate(value) {
		return value
	}
	t := csslv.Template{Entity: entity, Body: strings.TrimSpace(value)}
	if len(context) > 0 {
		if variables, ok := context[0].(map[string]any); ok {
			raw, _ := json.Marshal(variables)
			t.VariablesJSON = string(raw)
		}
	}
	return b.styleTemplate(t)
}

func (b *builder) styleTemplate(t csslv.Template) string {
	name := fmt.Sprintf("--hmi-js-%d", len(b.templates)+1)
	b.templates[name] = t
	return "var(" + name + ")"
}

func (b *builder) walk(list []Element, prefix string, depth int, parent layout.Mode) ([]item, error) {
	if depth > 16 && len(list) > 0 {
		return nil, fmt.Errorf("最多嵌套 16 层")
	}
	var items []item
	if b.draft != nil && len(list) > 0 {
		items = make([]item, 0, len(list))
	}
	for _, el := range list {
		if b.registry.byType[el.Type].GlobalPopup != (depth == 1 && b.popupRoots) {
			return nil, fmt.Errorf("%s · 弹窗仅允许位于 popups 根层，弹窗层根节点必须为弹窗容器", el.ID)
		}
		b.count++
		if b.count > scene.MaxSceneNodes {
			return nil, fmt.Errorf("编辑器元素数量超限 %d / %d · %s", b.count, scene.MaxSceneNodes, el.ID)
		}
		if !idPattern.MatchString(el.ID) || !idPattern.MatchString(el.UID) || b.ids[prefix+el.ID] || b.uids[prefix+el.UID] {
			return nil, fmt.Errorf("元素 ID 或 UID 重复或格式错误 %q", el.ID)
		}
		b.ids[prefix+el.ID] = true
		b.uids[prefix+el.UID] = true
		if el.Type == "group" || el.Type == "component" {
			children, ns := el.Children, prefix
			if el.Type == "component" {
				var ok bool
				children, ok = b.doc.Components[el.Ref]
				if !ok || len(el.Children) > 0 {
					return nil, fmt.Errorf("组件引用无效 %s", el.Ref)
				}
				ns += el.ID + "__"
			}
			if el.YAML != "" {
				return nil, fmt.Errorf("逻辑分组或组件引用不承载独立样式")
			}
			sub, e := b.walk(children, ns, depth+1, parent)
			if e != nil {
				return nil, e
			}
			items = append(items, sub...)
			continue
		}
		d, registered := b.registry.byType[el.Type]
		if !registered {
			return nil, fmt.Errorf("未注册的元素 %s", el.Type)
		}
		if !d.Children && len(el.Children) > 0 {
			return nil, fmt.Errorf("%s · %s 不支持子元素", el.ID, d.Label)
		}
		it, e := b.lowerWidget(d, el, prefix, depth, parent)
		if e != nil {
			return nil, fmt.Errorf("%s · %w", el.ID, e)
		}
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, c item) int {
		return layout.Compare(a.placement, c.placement, a.z, c.z)
	})
	return items, nil
}
func (b *builder) lowerWidget(d widget.Definition, el Element, prefix string, depth int, parent layout.Mode) (item, error) {
	if b.draft != nil && el.UID != "" {
		return b.draft.widget(b, d, el, prefix, depth, parent)
	}
	var it item
	c, e := readConfig(el.YAML)
	if e != nil {
		return it, e
	}
	return b.lowerConfigured(d, el, prefix, depth, parent, c)
}

func (b *builder) lowerConfigured(d widget.Definition, el Element, prefix string, depth int, parent layout.Mode, c map[string]any) (item, error) {
	var it item
	var e error
	n := scene.Node{ID: prefix + el.ID, Type: d.Type, Tag: "div", Class: scalar(c["class"]), Attrs: map[string]string{"data-widget": d.Widget}, Options: make([]int32, 27)}
	if entity := scalar(c["entity"]); entity != "" {
		n.Attrs["data-entity"] = entity
	}
	if b.skeleton {
		children, err := b.walk(el.Children, prefix, depth+1, layout.Absolute)
		if err != nil {
			return it, err
		}
		for _, child := range children {
			n.Children = append(n.Children, child.node)
		}
		it.node = n
		return it, nil
	}
	startBindings := len(b.result.Bindings)
	if err := b.scrollbar(&n, d, c); err != nil {
		return it, err
	}
	if d.Widget == "pinpad" {
		if err := keyStyles(c); err != nil {
			return it, err
		}
	}
	// Single-button preparation moves the public fields into its private
	// matrix row. Remember authored carousel fields before that lowering.
	var carouselSlots map[[2]string]string
	if c["show_container"] != nil || c["container_show"] != nil {
		carouselSlots = visibilitySlots(d.Type, c)
	}
	if d.Prepare != nil {
		if err := d.Prepare(c, el.ID); err != nil {
			return it, err
		}
		if entity := scalar(c["entity"]); entity != "" {
			n.Attrs["data-entity"] = entity
		}
	}
	if err := b.bindFields(&n, d, c); err != nil {
		return it, err
	}
	if value, ok := c["touch"]; ok {
		cfg, ok := value.(map[string]any)
		policy, _ := cfg["gesture"].(string)
		if !ok || len(cfg) != 1 || (policy != "auto" && policy != "allow" && policy != "block") {
			return it, fmt.Errorf("touch.gesture 只支持 auto、allow 或 block")
		}
		if policy != "auto" {
			n.Attrs["data-gesture"] = policy
		}
	}
	// SCN options[0]: retain legacy top bit, reserve bit 13 after the overflow axes.
	layer, explicit := c["layer"]
	if !explicit {
		layer = "main"
		if c["top"] == true {
			layer = "top"
		}
	}
	switch layer {
	case "bottom":
		n.Options[0] |= 1 << 13
	case "main": // Default parent, including children of bottom/top roots.
	case "top":
		n.Options[0] |= 1
	default:
		return it, fmt.Errorf("layer 仅支持 bottom、main、top")
	}
	if depth != 1 && layer != "main" {
		return it, fmt.Errorf("仅根元素可指定 bottom 或 top，子元素随根元素所在图层")
	}
	if e := motions(c, n.Options); e != nil {
		return it, e
	}
	if e := b.schedule(c, &n); e != nil {
		return it, e
	}
	it.z, e = intField(c, "z", 0, -100000, 100000)
	if e != nil {
		return it, e
	}

	group, properties := d.StyleGroup, d.GroupStyles
	if len(d.TextStyles) > 0 {
		group, properties = "text", d.TextStyles
	}
	if group != "" {
		if err := groupedStyle(c, group, properties); err != nil {
			return it, err
		}
	}
	styles, _ := c["styles"].(map[string]any)
	values, e := mergeStyles(c["style"])
	if e != nil {
		return it, e
	}
	container := styles["container"]
	for _, part := range d.Parts {
		if part.Native == "main" {
			states, _ := styles[part.Name].(map[string]any)
			container = states["default"]
		}
	}
	extra, e := mergeStyles(container)
	if e != nil {
		return it, e
	}
	// A grouped background replaces the basic editor's default color.
	// LVGL uses that color slot for the first gradient stop.
	if _, ok := extra["background"]; ok {
		delete(values, "background-color")
	}
	// A higher-priority shorthand replaces both lower-priority axes.
	if _, ok := extra["overflow"]; ok {
		delete(values, "overflow-x")
		delete(values, "overflow-y")
	}
	if _, ok := extra["gap"]; ok {
		delete(values, "row-gap")
		delete(values, "column-gap")
	}
	for k, v := range extra {
		values[k] = v
	}
	for _, axis := range []string{"x", "y"} {
		key, prop := "overflow_"+axis, "overflow-"+axis
		if v, ok := c[key]; ok {
			if !d.Children {
				return it, fmt.Errorf("%s 只适用于容器", key)
			}
			if values["overflow"] == nil && values[prop] == nil {
				s, ok := v.(string)
				if !ok || strings.TrimSpace(s) == "" || strings.ContainsAny(s, ";{}") {
					return it, fmt.Errorf("%s 需要溢出模式", key)
				}
				values[prop] = s
			}
		}
	}
	b.gridStyles[n.ID].Merge(values)
	layoutCfg, _ := c["layout"].(map[string]any)
	slots, _ := layoutCfg["slots"].(map[string]any)
	if slots["compact"] == false && values["display"] != "grid" {
		b.gridStyles[n.ID].MergeFlexSlots(values)
	}
	if parent == layout.Grid {
		for _, k := range []string{"justify-self", "align-self"} {
			if csslv.IsTemplate(scalar(values[k])) {
				values[k] = b.styleValue(scalar(c["entity"]), scalar(values[k]), c["variables"])
			}
		}
	}
	it.placement, e = layout.ResolveBox(n.ID, c, values, parent, n.Options)
	if e != nil {
		return it, e
	}
	// Grid placement consumes the declaration. Keep its resolved names for
	// the editor overlay, including areas inherited from the global sheet.
	if areas := scalar(values["grid-template-areas"]); areas != "" && areas != "none" {
		n.Attrs["data-grid-areas"] = areas
	}
	plan, e := layout.New(c, values, n.Options[0]&2 != 0, n.Options[0]&4 != 0)
	if e != nil {
		return it, e
	}
	children, e := b.walk(el.Children, prefix, depth+1, plan.Mode)
	if e != nil {
		return it, e
	}
	if plan.SlotRows != 0 || plan.SlotColumns != 0 {
		if !d.Children || d.Widget != "box" {
			return it, fmt.Errorf("layout.slots 仅适用于 Flex 容器")
		}
		if capacity := plan.SlotRows * plan.SlotColumns; capacity > 0 {
			used := 0
			for _, child := range children {
				if !child.placement.Absolute {
					used++
				}
			}
			if used > capacity {
				return it, fmt.Errorf("Flex 槽位不足，%d 行 × %d 列最多容纳 %d 个自动布局控件，当前有 %d 个", plan.SlotRows, plan.SlotColumns, capacity, used)
			}
		}
		// Compact Flex needs the original counts to insert line breaks.
		if plan.Mode == layout.Flex {
			n.Options[0] |= int32(plan.SlotRows)<<16 | int32(plan.SlotColumns)<<24
		}
		if plan.FixedDirection != "" {
			// Expose the editing mode separately from the compiled Grid.
			n.Attrs["data-flex-fixed"] = plan.FixedDirection
			for axis, key := range map[string]string{"columns": "column_width", "rows": "row_height"} {
				if scalar(slots[key]) != "" {
					n.Attrs["data-flex-explicit-"+axis] = "1"
				}
			}
			n.Attrs["data-flex-rows"] = strconv.Itoa(plan.SlotRows)
			n.Attrs["data-flex-columns"] = strconv.Itoa(plan.SlotColumns)
			delete(n.Attrs, "data-grid-areas")
			for _, key := range []string{"justify-content", "align-items"} {
				if csslv.IsTemplate(scalar(values[key])) {
					values[key] = b.styleValue(scalar(c["entity"]), scalar(values[key]), c["variables"])
				}
			}
		}
	}
	if plan.Mode == layout.Grid {
		if values["grid-template-columns"] != nil && values["grid-template-rows"] != nil {
			n.Attrs["data-grid-fixed"] = "1"
		}
		specs := make([]layout.Item, len(children))
		for i := range children {
			specs[i] = children[i].placement
		}
		cells, err := plan.Place(specs)
		if err != nil {
			return it, err
		}
		columns, rows := max(1, plan.SlotColumns), max(1, plan.SlotRows)
		for i, cell := range cells {
			children[i].node.Style += cell.CSS()
			columns = max(columns, cell.Column+cell.Columns-1)
			rows = max(rows, cell.Row+cell.Rows-1)
		}
		if plan.FixedDirection != "" {
			// Fixed Flex uses each count byte independently. Zero leaves the
			// axis to native Grid, including explicitly requested 1fr tracks.
			adaptiveX, adaptiveY := plan.AdaptiveSlots()
			if adaptiveX {
				n.Options[0] |= int32(columns) << 24
			}
			if adaptiveY {
				n.Options[0] |= int32(rows) << 16
			}
			// The author may have enabled Flex with a global !important rule.
			// Once lowered, both renderers must use the same native tracks.
			values["display"] = "grid !important"
			delete(values, "justify-content")
			delete(values, "align-items")
			delete(values, "align-content")
		}
	}
	for key, prop := range map[string]string{"src": "background-image", "font": "font-family", "font_size": "font-size", "fit": "background-size", "position_image": "background-position"} {
		if _, overridden := values[prop]; overridden {
			continue
		}
		if ref, ok := c[key].(map[string]any); ok && (key == "src" || key == "font") {
			src := binding.Source{Type: "string"}
			if !bindEntity(&src, ref) {
				return it, fmt.Errorf("%s 需要 {entity, path?}", key)
			}
			target := "bg_resource"
			if key == "font" {
				target = "font_resource"
			}
			b.bind(n.ID, target, src)
			continue
		}
		if s := scalar(c[key]); s != "" {
			if key == "font_size" {
				s = cssLength(c[key])
			}
			values[prop] = s
		}
	}
	var keys []string
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// A YAML map has no declaration order. Apply shorthands before axis
	// and corner declarations, even if a longhand sorts ahead of them.
	for _, shorthand := range []string{"border-radius", "gap"} {
		if i := slices.Index(keys, shorthand); i > 0 {
			copy(keys[1:i+1], keys[:i])
			keys[0] = shorthand
		}
	}
	for _, k := range keys {
		v := scalar(values[k])
		if k == "background-image" || k == "font-family" {
			if strings.HasPrefix(v, "[[[") {
				prop := "bg_resource"
				if k == "font-family" {
					prop = "font_resource"
				}
				b.bind(n.ID, prop, binding.Source{Mode: "template", Type: "string", Entity: scalar(c["entity"]), Source: v})
				continue
			}
			if k == "background-image" && idPattern.MatchString(v) && v != "none" {
				v = "resource(" + v + ")"
			}
		}
		v = b.styleValue(scalar(c["entity"]), v, c["variables"])
		if strings.ContainsAny(k+v, ";{}") {
			return it, fmt.Errorf("样式无效")
		}
		n.Style += k + ":" + v + ";"
	}
	if b.draft != nil && len(children) > 0 {
		n.Children = make([]scene.Node, 0, len(children))
	}
	for _, ch := range children {
		n.Children = append(n.Children, ch.node)
	}
	n.YAML = el.YAML
	if err := b.animation(c, n.ID); err != nil {
		return it, err
	}
	if role, ok := c["action_role"]; ok && (depth != 1 || (role != "page" && role != "popup") || (role == "popup" && layer != "top")) {
		return it, fmt.Errorf("action_role 只支持根层 page 或置顶的根层 popup")
	}
	for _, key := range []string{"tap_action", "hold_action", "hold_trigger_time", "action_mode", "action_role"} {
		if _, ok := c[key]; ok {
			if b.result.Actions == nil {
				b.result.Actions = map[string]map[string]any{}
			}
			b.result.Actions[n.ID] = c
			break
		}
	}
	show, ok := c["show_container"]
	if !ok {
		show, ok = c["container_show"]
	} else if _, dup := c["container_show"]; dup {
		return it, fmt.Errorf("显隐条件重复")
	}
	var deferredVisibility *binding.Source
	if ok {
		src, e := widgetVisibility(show, carouselSlots)
		if e != nil {
			return it, e
		}
		if src.Mode == "template" {
			src.Entity = scalar(c["entity"])
			src.Variables, _ = c["variables"].(map[string]any)
		}
		if src.CarouselInput {
			// Defer only this route so the text dependency precedes it.
			if d.Type == "button" {
				src.InputItem = el.ID
			}
			deferredVisibility = &src
		} else {
			b.bind(n.ID, "visible", src)
		}
	}
	if e := b.applyStructures(&n, d, c); e != nil {
		return it, e
	}
	if deferredVisibility != nil {
		b.bind(n.ID, "visible", *deferredVisibility)
	}
	if n.Input != nil {
		c["_input"] = n.Input
		c["_pin"] = d.Widget == "pinpad"
		if d.Widget == "input" {
			b.hasInput = true
		}
	}
	if n.Popup != nil {
		c["mask"] = n.Popup
	}
	if vars, _ := c["variables"].(map[string]any); len(vars) > 0 {
		if binding.IsDynamicEntity(n.Attrs["data-entity"]) {
			raw, err := json.Marshal(vars)
			if err != nil {
				return it, err
			}
			n.Attrs["data-entity-variables"] = string(raw)
		}
		for i := startBindings; i < len(b.result.Bindings); i++ {
			src := &b.result.Bindings[i]
			if src.Target.Widget == n.ID && binding.IsDynamicEntity(src.Entity) {
				src.EntityVariables = vars
				if src.Variables == nil {
					src.Variables = vars
				}
			}
		}
	}
	it.node = n
	return it, nil
}
func Lower(raw json.RawMessage) (Result, error) {
	return widgets.lower(raw)
}

// Keep popup roots above even high-z top-layer widgets. Both forests share
// ID, nesting, template, scheduling and resource budgets.
func (b *builder) roots() ([]item, error) {
	items, err := b.walk(b.doc.Children, "", 1, layout.Absolute)
	if err != nil {
		return nil, err
	}
	b.popupRoots = true
	popups, err := b.walk(b.doc.Popups, "", 1, layout.Absolute)
	return append(items, popups...), err
}
func (r registry) lower(raw json.RawMessage) (Result, error) {
	return r.build(raw, false)
}

// Runtime scenes also serve independently saved device automations.
func LowerRuntime(raw json.RawMessage) (Result, error) { return widgets.build(raw, true) }
func (r registry) build(raw json.RawMessage, runtime bool) (Result, error) {
	d, e := Decode(raw)
	if e != nil {
		return Result{}, e
	}
	return r.buildDocument(d, runtime, nil)
}

func (r registry) buildDocument(d Document, runtime bool, draft *Draft) (Result, error) {
	var e error
	b := builder{draft: draft, registry: r, doc: d, ids: map[string]bool{}, uids: map[string]bool{}, groups: map[string]int32{}, modes: map[string]int{}}
	b.templates = map[string]csslv.Template{}
	if draft != nil && draft.bindingCount > 0 {
		b.result.Bindings = make([]binding.Definition, 0, draft.bindingCount+16)
	}
	d.CSS, e = csslv.ExtractTemplates(d.CSS, b.templates)
	if e != nil {
		return Result{}, e
	}
	if strings.Contains(d.CSS, "grid-") || strings.Contains(d.CSS, "flex") ||
		strings.Contains(d.CSS, "align-items") || strings.Contains(d.CSS, "justify-content") {
		rules, err := csslv.ParseGridRules(d.CSS)
		if err != nil {
			return Result{}, err
		}
		skeleton := builder{draft: draft, registry: r, doc: d, ids: map[string]bool{}, uids: map[string]bool{}, skeleton: true}
		items, err := skeleton.roots()
		if err != nil {
			return Result{}, err
		}
		var nodes []scene.Node
		for _, it := range items {
			nodes = append(nodes, it.node)
		}
		tree, err := json.Marshal(nodes)
		if err != nil {
			return Result{}, err
		}
		b.gridStyles, err = rules.Match(tree)
		if err != nil {
			return Result{}, err
		}
	}
	items, e := b.roots()
	if e != nil {
		return Result{}, e
	}
	if b.hasInput || d.Keyboard != "" {
		// A stored keyboard preference alone must not add bindings to an empty scene.
		target := &b
		if !b.hasInput {
			target = &builder{ids: b.ids, templates: map[string]csslv.Template{}, groups: map[string]int32{}, modes: map[string]int{}}
		}
		k, err := target.keyboard(d.Keyboard)
		if err != nil {
			return Result{}, fmt.Errorf("全局键盘: %w", err)
		}
		if b.hasInput {
			items = append(items, k)
		}
	}
	if runtime || d.Toast != "" {
		t, err := b.toast(d.Toast)
		if err != nil {
			return Result{}, fmt.Errorf("全局 Toast: %w", err)
		}
		items = append(items, t)
	}
	b.result.Resources = d.Resources
	b.result.Nodes = make([]scene.Node, 0, len(items))
	for _, it := range items {
		b.result.Nodes = append(b.result.Nodes, it.node)
	}
	if err := b.resolveNavigation(b.result.Nodes); err != nil {
		return Result{}, err
	}
	if draft != nil {
		draft.Sheet, draft.Templates, draft.GridResolved = d.CSS, b.templates, b.gridStyles != nil
		return b.result, nil
	}
	b.result.Raw, e = json.Marshal(map[string]any{"version": 4, "scene_page": "root", "grid_resolved": b.gridStyles != nil, "css": d.CSS, "templates": b.templates, "pages": map[string]any{"root": map[string]any{"containers": b.result.Nodes}}})
	return b.result, e
}
