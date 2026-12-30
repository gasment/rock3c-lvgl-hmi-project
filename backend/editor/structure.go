package editor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/layout"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

// sourceFor is shared by scalar fields and structure compilers. It only
// interprets the source wrapper; type checking remains in binding.Compile and
// in the structure compiler where a value has special semantics.
func sourceFor(typ string, v any, entity string) (binding.Source, error) {
	s := binding.Source{Type: typ, Mode: "static", Value: v}
	switch x := v.(type) {
	case string:
		t := strings.TrimSpace(x)
		if strings.HasPrefix(t, "[[[") {
			s.Mode, s.Source, s.Entity, s.Value = "template", t, entity, nil
		} else if strings.HasPrefix(t, "var(") {
			s.Mode, s.Source, s.Value = "css", t, nil
		}
	case map[string]any:
		if !bindEntity(&s, x) {
			return s, fmt.Errorf("需要 {entity, path?}")
		}
	case bool, int, float64:
	default:
		return s, fmt.Errorf("需要标量、模板、变量或实体")
	}
	return s, nil
}

type structureContext struct {
	b *builder
	n *scene.Node
	c map[string]any
	d widget.Definition
}

func (x *structureContext) WidgetID() string       { return x.n.ID }
func (x *structureContext) WidgetKind() string     { return x.n.Type }
func (x *structureContext) Entity() string         { return scalar(x.c["entity"]) }
func (x *structureContext) Config() map[string]any { return x.c }
func (x *structureContext) SetExtension(ext widget.NodeExtension) {
	if ext != nil {
		ext.Extend(x.n)
	}
}
func (x *structureContext) Source(typ string, value any) (binding.Source, error) {
	return sourceFor(typ, value, x.Entity())
}

// A private label uses the same bindings, typography and resource IDs as a
// standalone label. Its host owns visibility and it has no editor tree entry.
func (x *structureContext) AddLabel(part string, text any, styles any) error {
	// A colon cannot appear in authored IDs or expanded component prefixes.
	id := x.n.ID + ":" + part
	if x.b.ids[id] {
		return fmt.Errorf("内部标签 ID 冲突 %s", id)
	}
	x.b.ids[id] = true
	label := x.b.registry.byType["label"]
	values, err := mergeStyles(styles)
	if err != nil {
		return err
	}
	for k := range values {
		if k != "transition" && k != "align-content" && k != "opacity" && !slices.Contains(label.TextStyles, k) {
			return fmt.Errorf("不支持文本样式 %s", k)
		}
	}
	for k, v := range map[string]any{"text-align": "center", "align-content": "center", "color": "#94a3b8"} {
		if _, ok := values[k]; !ok {
			values[k] = v
		}
	}
	cfg := map[string]any{"text": text, "entity": x.Entity(), "variables": x.c["variables"], "styles": map[string]any{"container": values}, "width": "100%", "height": "100%"}
	if x.n.Options[0]&2 != 0 {
		cfg["width"] = "auto"
	}
	if x.n.Options[0]&4 != 0 {
		cfg["height"] = "auto"
	}
	child, err := x.b.lowerConfigured(label, Element{ID: id}, "", 2, layout.Absolute, cfg)
	if err != nil {
		return err
	}
	child.node.Attrs["data-internal-label"] = part
	x.n.Children = append(x.n.Children, child.node)
	return nil
}

func (x *structureContext) BindItem(item, property string, source binding.Source) error {
	x.b.bindItem(x.n.ID, item, property, source)
	return nil
}
func (x *structureContext) BindAnimation(item string, config map[string]any) error {
	return x.b.itemAnimation(config, x.n.ID, item)
}
func (x *structureContext) AddButtonAction(action widget.ButtonAction) {
	if x.b.result.ButtonActions == nil {
		x.b.result.ButtonActions = map[string][]widget.ButtonAction{}
	}
	x.b.result.ButtonActions[x.n.ID] = append(x.b.result.ButtonActions[x.n.ID], action)
}
func (x *structureContext) RegisterActions() {
	if x.b.result.Actions == nil {
		x.b.result.Actions = map[string]map[string]any{}
	}
	x.b.result.Actions[x.n.ID] = x.c
}

func (x *structureContext) AddItemStyle(item, part, state string, raw any) error {
	row, isRow := raw.(widget.RowStyle)
	if isRow {
		raw = row.Value
	}
	values, err := mergeStyles(raw)
	if err != nil {
		return err
	}
	var css strings.Builder
	for _, k := range slices.Sorted(maps.Keys(values)) {
		switch k {
		case "animation", "transition", "opacity", "background", "background-color", "border", "border-radius", "border-color", "border-width", "border-style", "box-shadow", "padding", "padding-top", "padding-bottom", "padding-left", "padding-right":
		default:
			if part == "container" {
				return fmt.Errorf("不支持按键容器样式 %s，文字请放在 text、text2、text3 或 text4", k)
			}
			switch k {
			case "width", "height", "min-width", "max-width", "min-height", "max-height":
				values[k] = cssLength(values[k])
			case "margin", "margin-top", "margin-right", "margin-bottom", "margin-left", "left", "top", "right", "bottom", "align-self", "justify-self":
				if k == "align-self" || k == "justify-self" {
					v := strings.TrimSpace(scalar(values[k]))
					if !csslv.IsTemplate(v) && !strings.HasPrefix(v, "var(") && !slices.Contains([]string{"start", "center", "end"}, v) {
						return fmt.Errorf("%s 需要 start/center/end", k)
					}
				}
				if strings.HasPrefix(k, "margin") || strings.HasSuffix(k, "self") {
					if x.n.ButtonMatrix == nil || x.n.ButtonMatrix.Layout == nil || k == "justify-self" && x.n.ButtonMatrix.Layout.Direction != 4 {
						return fmt.Errorf("%s 需要匹配的键内布局", k)
					}
				}
			case "image-color", "image-animation":
				if part != "image" {
					return fmt.Errorf("%s 需要放在 image 样式下", k)
				}
			case "stroke", "stroke-width", "stroke-linecap":
				if part != "line" {
					return fmt.Errorf("%s 需要放在 line 样式下", k)
				}
				if k == "stroke-width" {
					values[k] = cssLength(values[k])
				}
			case "font-family", "font-weight", "color", "letter-spacing", "text-align", "text-decoration", "text-decoration-line", "white-space", "text-overflow", "overflow-wrap":
				if part == "line" || part == "image" {
					return fmt.Errorf("%s 不支持 %s", part, k)
				}
			case "font-size":
				if part == "line" || part == "image" {
					return fmt.Errorf("%s 不支持 %s", part, k)
				}
				values[k] = cssLength(values[k])
			default:
				return fmt.Errorf("不支持文字样式 %s", k)
			}
		}
		value := scalar(values[k])
		if isRow && csslv.UsesRow(value) {
			value = x.b.styleTemplate(csslv.Template{Entity: x.Entity(), Body: strings.TrimSpace(value), RowPath: row.Path, RowCount: len(x.n.ButtonMatrix.Keys)})
		} else {
			value = x.b.styleValue(x.Entity(), value)
		}
		fmt.Fprintf(&css, "%s:%s;", k, value)
	}
	if css.Len() > 0 {
		if isRow {
			for i := range x.n.PartStyles {
				prev := &x.n.PartStyles[i]
				if prev.Item == item && prev.Part == part && prev.State == state {
					prev.Style += css.String()
					return nil
				}
			}
		}
		x.n.PartStyles = append(x.n.PartStyles, scene.PartStyle{Item: item, Part: part, State: state, Style: css.String()})
	}
	return nil
}

func (b *builder) applyStructures(n *scene.Node, d widget.Definition, c map[string]any) error {
	if len(d.Structures) == 0 {
		return nil
	}
	ctx := &structureContext{b: b, n: n, c: c, d: d}
	for _, structure := range d.Structures {
		if err := structure.Compile(ctx); err != nil {
			return err
		}
	}
	styles, ok := c["styles"].(map[string]any)
	if !ok && c["styles"] != nil {
		return fmt.Errorf("styles 需要属性映射")
	}
	for _, part := range d.Parts {
		raw, exists := styles[part.Name]
		if !exists {
			continue
		}
		states, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("styles.%s 需要状态映射", part.Name)
		}
		if part.Layout {
			continue
		} // Shared layout and item groups are validated by the structure compiler.
		for _, state := range slices.Sorted(maps.Keys(states)) {
			if part.Native == "main" && state == "default" {
				continue // already merged into the element's normal CSS
			}
			if !slices.Contains(part.States, state) {
				return fmt.Errorf("未知状态 %s.%s", part.Name, state)
			}
			values, err := mergeStyles(states[state])
			if err != nil {
				return err
			}
			var css strings.Builder
			for _, k := range slices.Sorted(maps.Keys(values)) {
				fmt.Fprintf(&css, "%s:%s;", k, b.styleValue(ctx.Entity(), scalar(values[k]), c["variables"]))
			}
			if css.Len() > 0 {
				name := part.Native
				if name == "" {
					name = part.Name
				}
				n.PartStyles = append(n.PartStyles, scene.PartStyle{Part: name, State: state, Style: css.String()})
			}
		}
	}
	return nil
}

func (b *builder) bindItem(id, item, property string, source binding.Source) {
	b.result.Bindings = append(b.result.Bindings, binding.Definition{
		ID: uint32(len(b.result.Bindings) + 1),
		Target: binding.Anchor{
			Page: "root", Widget: id, Property: property, Item: item,
		},
		Source: source,
	})
}

func (b *builder) bindPart(id, part, state, property string, source binding.Source) {
	b.result.Bindings = append(b.result.Bindings, binding.Definition{
		ID: uint32(len(b.result.Bindings) + 1),
		Target: binding.Anchor{
			Page: "root", Widget: id, Property: property, Part: part, State: state,
		},
		Source: source,
	})
}
