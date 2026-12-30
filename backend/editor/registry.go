package editor

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/blank"
	"rock3c_lvgl_hmi/backend/editor/button"
	"rock3c_lvgl_hmi/backend/editor/buttonmatrix"
	"rock3c_lvgl_hmi/backend/editor/dropdown"
	dynamic "rock3c_lvgl_hmi/backend/editor/dynamic_buttonmatrix"
	"rock3c_lvgl_hmi/backend/editor/image"
	"rock3c_lvgl_hmi/backend/editor/label"
	"rock3c_lvgl_hmi/backend/editor/line"
	"rock3c_lvgl_hmi/backend/editor/line_chart"
	"rock3c_lvgl_hmi/backend/editor/model_3d"
	"rock3c_lvgl_hmi/backend/editor/pinpad"
	"rock3c_lvgl_hmi/backend/editor/popup"
	"rock3c_lvgl_hmi/backend/editor/roller"
	"rock3c_lvgl_hmi/backend/editor/slider"
	switchwidget "rock3c_lvgl_hmi/backend/editor/switch"
	"rock3c_lvgl_hmi/backend/editor/textarea"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type registry struct {
	ordered []widget.Definition
	byType  map[string]widget.Definition
}

var nameRE = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")
var widgets = newRegistry(
	blank.Definition(),
	label.Definition(),
	image.Definition(),
	buttonmatrix.Definition(),
	dynamic.Definition(),
	line.Definition(),
	line_chart.Definition(),
	switchwidget.Definition(),
	slider.Definition(),
	roller.Definition(),
	dropdown.Definition(),
	button.Definition(),
	popup.Definition(),
	textarea.Definition(),
	pinpad.Definition(),
	model_3d.Definition(),
)

// A malformed built-in definition is a programming error, never user input.
func newRegistry(defs ...widget.Definition) registry {
	r := registry{ordered: defs, byType: make(map[string]widget.Definition)}
	for i, d := range defs {
		if !nameRE.MatchString(d.Type) || slices.Contains([]string{"group", "component", "widget"}, d.Type) || !nameRE.MatchString(d.Prefix) || strings.TrimSpace(d.Label) == "" || r.byType[d.Type].Type != "" {
			panic("invalid or duplicate editor widget: " + d.Type)
		}
		if !scene.NativeWidget(d.Widget) || d.Children && !scene.AcceptsChildren(d.Widget) ||
			d.Root.Width <= 0 || d.Root.Height <= 0 || d.Nested.Width <= 0 || d.Nested.Height <= 0 {
			panic("invalid native widget or dimensions: " + d.Type)
		}
		seen := map[string]bool{}
		for j, f := range d.Fields {
			if seen[f.Property] || strings.TrimSpace(f.Label) == "" || scene.FieldType(d.Widget, f.Property) == "" {
				panic("invalid widget field: " + d.Type + "." + f.Property)
			}
			choices := scene.FieldChoices(d.Widget, f.Property)
			if len(choices) > 0 && !slices.Contains(choices, f.Initial) {
				panic("invalid initial choice: " + d.Type + "." + f.Property)
			}
			d.Fields[j].Choices = choices
			seen[f.Property] = true
		}
		for _, structure := range d.Structures {
			if seen[structure.Property] || strings.TrimSpace(structure.Label) == "" ||
				strings.TrimSpace(structure.Editor) == "" || structure.Compile == nil {
				panic("invalid widget structure: " + d.Type + "." + structure.Property)
			}
			seen[structure.Property] = true
		}
		partNames := map[string]bool{}
		for _, part := range d.Parts {
			if strings.TrimSpace(part.Name) == "" || partNames[part.Name] || (!part.Layout && len(part.States) == 0) {
				panic("invalid widget part: " + d.Type + "." + part.Name)
			}
			states := map[string]bool{}
			for _, state := range part.States {
				if strings.TrimSpace(state) == "" || states[state] {
					panic("invalid widget part state: " + d.Type + "." + part.Name + "." + state)
				}
				states[state] = true
			}
			partNames[part.Name] = true
		}
		r.ordered[i] = d
		r.byType[d.Type] = d
	}
	return r
}

func Catalog() []widget.Definition {
	out := slices.Clone(widgets.ordered)
	for i, d := range out {
		out[i].GroupStyles = slices.Clone(d.GroupStyles)
		out[i].TextStyles = slices.Clone(d.TextStyles)
		if d.Initial != nil {
			out[i].Initial = cloneValue(d.Initial).(map[string]any)
		}
		out[i].Fields = slices.Clone(d.Fields)
		for j, f := range d.Fields {
			out[i].Fields[j].Choices = slices.Clone(f.Choices)
		}
		out[i].Root.Style = maps.Clone(d.Root.Style)
		out[i].Nested.Style = maps.Clone(d.Nested.Style)
		out[i].Structures = slices.Clone(d.Structures)
		for j := range out[i].Structures {
			out[i].Structures[j].Default = cloneValue(d.Structures[j].Default)
			out[i].Structures[j].Schema = cloneValue(d.Structures[j].Schema)
		}
		out[i].Parts = slices.Clone(d.Parts)
		for j := range out[i].Parts {
			out[i].Parts[j].States = slices.Clone(d.Parts[j].States)
		}
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, item := range x {
			m[k] = cloneValue(item)
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, item := range x {
			s[i] = cloneValue(item)
		}
		return s
	case []string:
		return slices.Clone(x)
	case map[string]string:
		return maps.Clone(x)
	default:
		return v
	}
}

func (b *builder) bind(id, prop string, src binding.Source) {
	b.result.Bindings = append(b.result.Bindings, binding.Definition{
		ID: uint32(len(b.result.Bindings) + 1), Target: binding.Anchor{Page: "root", Widget: id, Property: prop}, Source: src,
	})
}

func (b *builder) bindFields(n *scene.Node, d widget.Definition, c map[string]any) error {
	id := n.ID
	for _, f := range d.Fields {
		v, ok := c[f.Property]
		if f.Resolve != nil {
			v, ok = f.Resolve(c)
		}
		if !ok {
			continue
		}
		if len(f.Choices) > 0 {
			name, _ := v.(string)
			idx := slices.Index(f.Choices, name)
			if idx < 0 {
				return fmt.Errorf("%s 可选值为 %s", f.Property, strings.Join(f.Choices, ", "))
			}
			b.bind(id, f.Property, binding.Source{Type: scene.FieldType(d.Widget, f.Property), Mode: "static", Value: idx})
			continue
		}
		var s binding.Source
		var e error
		if d.Widget == "label" && f.Property == "text" {
			s, e = textSource(v, c)
		} else {
			s, e = sourceFor(scene.FieldType(d.Widget, f.Property), v, scalar(c["entity"]))
		}
		if e != nil {
			return fmt.Errorf("%s %v", f.Property, e)
		}
		if f.Property == "text" {
			switch v.(type) {
			case bool, int, float64:
				s.Value = scalar(v)
			}
		}
		if (f.Resolve != nil || d.Widget == "input" && f.Property == "text") && s.Mode != "static" {
			n.Attrs["data-bound-"+f.Property] = "true"
		}
		b.bind(id, f.Property, s)
	}
	return nil
}

func bindEntity(s *binding.Source, ref map[string]any) bool {
	entity, _ := ref["entity"].(string)
	path, hasPath := ref["path"].(string)
	if strings.TrimSpace(entity) == "" || len(ref) != 1 && !(len(ref) == 2 && hasPath) {
		return false
	}
	s.Mode, s.Entity, s.Path, s.Value = "entity", entity, path, nil
	return true
}
