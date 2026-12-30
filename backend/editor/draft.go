package editor

import (
	"fmt"
	"slices"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/layout"
	"rock3c_lvgl_hmi/backend/editor/widget"
)

// Draft belongs to one editing tab. No draft object is consulted by LowerRuntime.
// Re-run tree validation, parent layout, selector matching and placement each pass.
// Only leaves have no dependency on the lowering of children.
type Draft struct {
	Sheet         string
	Templates     map[string]csslv.Template
	GridResolved  bool
	parsed, next  map[string]map[string]any
	leaves, built map[string]*draftLeaf
	bindingCount  int
}

type draftLeaf struct {
	yaml, kind, uid string
	parent          layout.Mode
	depth, offset   int
	grid            bool
	item            item
	bindings        []binding.Definition
	actions         map[string]any
	buttons         []widget.ButtonAction
	templates       []csslv.Template
}

func (d *Draft) Lower(doc Document) (Result, error) {
	d.next = make(map[string]map[string]any, len(d.parsed))
	d.built = make(map[string]*draftLeaf, len(d.leaves))
	defer func() { d.next, d.built = nil, nil }()
	r, err := widgets.buildDocument(doc, true, d)
	if err == nil {
		d.bindingCount = len(r.Bindings)
		d.parsed, d.leaves = d.next, d.built
	}
	return r, err
}

func (d *Draft) widget(b *builder, def widget.Definition, el Element, prefix string, depth int, parent layout.Mode) (item, error) {
	id := prefix + el.ID
	c := d.next[el.YAML]
	if c == nil {
		c = d.parsed[el.YAML]
	}
	if c == nil {
		var err error
		c, err = readConfig(el.YAML)
		if err != nil {
			return item{}, err
		}
	}
	d.next[el.YAML] = c
	if b.skeleton {
		return b.lowerConfigured(def, el, prefix, depth, parent, c)
	}
	if def.Children || len(el.Children) != 0 {
		return b.lowerConfigured(def, el, prefix, depth, parent, cloneValue(c).(map[string]any))
	}
	grid := len(b.gridStyles[id]) > 0
	entry := d.leaves[id]
	start, offset := len(b.result.Bindings), len(b.templates)
	if entry != nil && entry.yaml == el.YAML && entry.kind == el.Type && entry.uid == el.UID && entry.parent == parent && entry.depth == depth &&
		(len(entry.templates) == 0 || entry.offset == offset) && !grid && !entry.grid {
		it := entry.item
		if _, nav := c["page_group"]; nav || it.node.Options[23] != 0 {
			it.node.Options = slices.Clone(it.node.Options)
			if err := b.schedule(c, &it.node); err != nil {
				return item{}, err
			}
		}
		if it.node.Input != nil && def.Widget == "input" {
			b.hasInput = true
		}
		for _, ch := range it.node.Children {
			b.ids[ch.ID] = true
		}
		for _, t := range entry.templates {
			b.templates[fmt.Sprintf("--hmi-js-%d", len(b.templates)+1)] = t
		}
		for _, v := range entry.bindings {
			v.ID = uint32(len(b.result.Bindings) + 1)
			b.result.Bindings = append(b.result.Bindings, v)
		}
		if entry.actions != nil {
			if b.result.Actions == nil {
				b.result.Actions = map[string]map[string]any{}
			}
			b.result.Actions[id] = entry.actions
		}
		if len(entry.buttons) > 0 {
			if b.result.ButtonActions == nil {
				b.result.ButtonActions = map[string][]widget.ButtonAction{}
			}
			b.result.ButtonActions[id] = entry.buttons
		}
		d.built[id] = entry
		return it, nil
	}
	it, err := b.lowerConfigured(def, el, prefix, depth, parent, cloneValue(c).(map[string]any))
	if err != nil {
		return item{}, err
	}
	entry = &draftLeaf{yaml: el.YAML, kind: el.Type, uid: el.UID, parent: parent, depth: depth, offset: offset, grid: grid, item: it,
		bindings: slices.Clone(b.result.Bindings[start:]), actions: b.result.Actions[id], buttons: b.result.ButtonActions[id]}
	for i := offset + 1; i <= len(b.templates); i++ {
		entry.templates = append(entry.templates, b.templates[fmt.Sprintf("--hmi-js-%d", i)])
	}
	d.built[id] = entry
	return it, nil
}
