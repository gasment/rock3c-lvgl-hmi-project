package line_chart

import (
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"testing"
)

type chartContext struct {
	widget.Context
	config   obj
	shape    shape
	bindings []binding.Definition
}

func (c *chartContext) Config() obj                           { return c.config }
func (c *chartContext) SetExtension(ext widget.NodeExtension) { c.shape = ext.(shape) }
func (c *chartContext) Source(typ string, v any) (binding.Source, error) {
	return binding.Source{Type: typ, Mode: "static", Value: v}, nil
}
func (c *chartContext) BindItem(item, prop string, s binding.Source) error {
	c.bindings = append(c.bindings, binding.Definition{Source: s, Target: binding.Anchor{Item: item, Property: prop}})
	return nil
}
func TestDefaultsAndPrecedence(t *testing.T) {
	d := Definition()
	c := &chartContext{config: obj{}}
	if d.Children || d.Widget != "chart" || compile(c) != nil || c.shape != (shape{7, 1}) || len(c.bindings) > 0 {
		t.Fatal("empty chart")
	}
	c.config = obj{"point_count": 4, "show_state": true,
		"styles": obj{"line": []any{obj{"width": 1}, obj{"line_5": obj{"width": 2}}}},
		"points": []any{
			obj{"value": 10, "value_line_1": nil, "value_line_5": 0, "show_state_line_5": false,
				"styles": obj{"line": obj{"width": 3, "line_5": obj{"width": 4}}, "line_5": obj{"width": 5}}},
			obj{"value_line_5": 2, "styles": obj{"line": obj{"width": 3, "line_5": obj{"width": 4}}}},
			obj{"value_line_5": 3},
		}}
	if err := compile(c); err != nil {
		t.Fatal(err)
	}
	if c.shape != (shape{4, 2}) {
		t.Fatal(c.shape)
	}
	got := obj{}
	for _, b := range c.bindings {
		got[b.Target.Property] = b.Value
	}
	if got["chart_0_value"] != nil || got["chart_4_value"] != "0" || got["chart_4_show_state"] != "0" ||
		got["chart_4_line_width"] != "5" || got["chart_5_line_width"] != "4" || got["chart_6_line_width"] != "2" {
		t.Fatal(got)
	}
}
