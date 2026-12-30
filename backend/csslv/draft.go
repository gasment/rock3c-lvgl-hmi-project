package csslv

import (
	"maps"
	"slices"
)

// A cache hit requires the same winning inputs, including the selector matches
// in the NEW tree. This covers ancestry, siblings, :has and positional rules.
type DraftStyles struct {
	sheet     string
	grid      bool
	vars      map[string]string
	templates map[string]Template
	old, next map[string]draftStyle
	// Owned by this session. Stored per-node slots are independent copies.
	scratch []Slot
}

type draftStyle struct {
	identity *byte
	node     DraftNode
	matches  []int
	slots    []Slot
	cost     int
}

func (d *DraftStyles) Compile(nodes []DraftNode, sheet string, grid bool, templates map[string]Template, globals map[string]string) (*Program, error) {
	doc := styleDocument{CSS: sheet, Templates: templates, GridResolved: grid, Pages: map[string]struct{ Containers, Popups []node }{"root": {Containers: nodes}}}
	return compileDocument(doc, globals, d)
}
func (d *DraftStyles) begin(doc styleDocument, vars map[string]string) {
	if d.sheet != doc.CSS || d.grid != doc.GridResolved || !maps.Equal(d.vars, vars) || !maps.Equal(d.templates, doc.Templates) {
		d.old = nil
	}
	d.sheet, d.grid, d.vars, d.templates = doc.CSS, doc.GridResolved, vars, doc.Templates
	d.next = make(map[string]draftStyle, len(d.old))
}
func (d *DraftStyles) commit() { d.old, d.next = d.next, nil }
func matched(t target, rules []rule) []int {
	var out []int
	for i, r := range rules {
		if r.selector.Match(t.el) {
			out = append(out, i)
		}
	}
	return out
}
func (d *DraftStyles) hit(t target, rules []rule, p *Program, budget *int) bool {
	rec, ok := d.old[t.n.ID]
	if !ok {
		return false
	}
	n, o := t.n, rec.node
	if n.Style != o.Style || n.Class != o.Class || n.Type != o.Type || n.Tag != o.Tag || !maps.Equal(n.Attrs, o.Attrs) || !slices.Equal(n.PartStyles, o.PartStyles) || !slices.Equal(rec.matches, matched(t, rules)) {
		return false
	}
	*budget -= rec.cost
	p.Slots = append(p.Slots, rec.slots...)
	d.next[n.ID] = rec
	return true
}
func (d *DraftStyles) store(t target, rules []rule, slots []Slot, cost int) {
	n := t.n
	n.Children = nil
	d.next[n.ID] = draftStyle{new(byte), n, matched(t, rules), slices.Clone(slots), cost}
}

// ID changes on any cascade miss, including the value of a referenced variable.
func (d *DraftStyles) ID(widget string) *byte { return d.old[widget].identity }
