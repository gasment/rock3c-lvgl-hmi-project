package binding

import (
	"reflect"
	"strings"

	"github.com/dop251/goja"
)

// Private marker, removed in Engine.track before indexing subscriptions.
const draftVolatile = "@draft-volatile"

// DraftEngine is tab-local. Only immutable bytecode and previously computed
// scalars are reusable. Never share a JS realm with the panel or another tab.
type DraftEngine struct {
	programs map[string]*goja.Program
	engine   *Engine
	defs     []Definition
	public   []Computed
	prev     Snapshot
}

func (d *DraftEngine) Validate(defs []Definition) error {
	return d.ValidateWidget(defs, "", "")
}

// ValidateWidget also covers widgets that use their entity only in an
// interaction. They have no dynamic display definition to compile.
func (d *DraftEngine) ValidateWidget(defs []Definition, widget, entity string) error {
	if d.programs == nil || len(d.programs) > 4096 {
		d.programs = map[string]*goja.Program{}
	}
	e, err := compileWithPrograms(Document{Version: Version, Bindings: defs}, nil, d.programs)
	if err == nil && IsDynamicEntity(entity) {
		_, err = e.selector(selectorKey{widget, entity}, nil, d.programs)
	}
	return err
}

// Anchor order may change on insertion or sorting. Remap by semantic identity,
// never by numeric route ID. The editor snapshot owns no long-lived JS globals.
func (d *DraftEngine) Evaluate(defs []Definition, public []Computed, s Snapshot) ([]Result, error) {
	if d.programs == nil {
		d.programs = map[string]*goja.Program{}
	}
	dirty := map[*node]bool{}
	samePublic := reflect.DeepEqual(d.public, public)
	if d.engine == nil || !samePublic || !(d.updateScalars(defs, dirty) || d.insertStatic(defs, dirty)) {
		clear(dirty)
		next, err := compileWithPrograms(Document{Version: Version, Bindings: defs}, public, d.programs)
		if err != nil {
			return nil, err
		}
		if d.engine != nil && samePublic {
			old := make(map[Anchor]int, len(d.defs))
			for i, b := range d.defs {
				old[b.Target] = i
			}
			next.initialized = true
			next.minute = d.engine.minute
			next.values, next.failures = d.engine.values, d.engine.failures
			for i, n := range next.nodes {
				var prev *node
				if i < len(public) {
					prev = d.engine.nodes[i]
				} else {
					b := defs[i-len(public)]
					if j, ok := old[b.Target]; ok && sameSource(b.Source, d.defs[j].Source) {
						prev = d.engine.nodes[len(public)+j]
					}
				}
				if prev == nil || (n.input != nil && dirty[n.input]) {
					dirty[n] = true
					continue
				}
				n.last, n.lastError = prev.last, prev.lastError
				n.valid = prev.valid
				if r, ok := d.engine.retries[prev]; ok {
					if next.retries == nil {
						next.retries = make(map[*node]timeoutRetry)
					}
					next.retries[n] = r
				}
				next.track(n, prev.reads, false)
				n.volatile = prev.volatile
			}
		}
		next.draft = true
		d.engine, d.public, d.defs = next, public, defs
	}
	var changed []string
	for k, v := range s.States {
		if old, ok := d.prev.States[k]; !ok || !reflect.DeepEqual(v, old) {
			changed = append(changed, k)
			if !ok {
				changed = append(changed, "@keys")
			}
		}
	}
	for k := range d.prev.States {
		if _, ok := s.States[k]; !ok {
			changed = append(changed, k, "@keys")
		}
	}
	for k, v := range s.CSS {
		if old, ok := d.prev.CSS[k]; !ok || v != old {
			changed = append(changed, "css:"+k)
		}
	}
	for k := range d.prev.CSS {
		if _, ok := s.CSS[k]; !ok {
			changed = append(changed, "css:"+k)
		}
	}
	if !reflect.DeepEqual(s.Theme, d.prev.Theme) {
		changed = append(changed, "@theme")
	}
	check := func(n *node) {
		src := n.expr.Source.Source
		// Timeout retries follow the same deadlines as the panel. An
		// unrelated draft refresh must not restart an exhausted template.
		msg := n.lastError
		if n.key != "" {
			msg = d.engine.failures[n.key]
		}
		// Clock and random reads are tracked by the VM. Parsing a fixed
		// date, or skipping a branch with Date.now(), needs no refresh.
		volatile := n.volatile || n.expr.code != nil && (strings.Contains(src, "globalThis") ||
			strings.Contains(src, "eval") || strings.Contains(src, "Function"))
		if volatile && msg == "" {
			dirty[n] = true
		}
		n.expr.realm = nil
	}
	for _, n := range d.engine.nodes {
		check(n)
	}
	for _, n := range d.engine.selectors {
		check(n)
	}
	d.engine.evaluate(s, changed, dirty)
	d.prev = s
	out := make([]Result, 0, len(defs))
	for _, n := range d.engine.nodes[len(public):] {
		out = append(out, Result{n.id, n.last, n.dependencies(), n.lastError})
	}
	return out, nil
}

func sameSource(a, b Source) bool {
	return reflect.DeepEqual(a.Row, b.Row) && a.Mode == b.Mode && a.Type == b.Type && a.Input == b.Input && a.InputItem == b.InputItem && a.CarouselInput == b.CarouselInput && a.InputVariable == b.InputVariable &&
		a.Entity == b.Entity && a.Path == b.Path && a.Projection == b.Projection && a.Source == b.Source &&
		a.Scale == b.Scale && reflect.DeepEqual(a.Fallback, b.Fallback) && reflect.DeepEqual(a.Value, b.Value) &&
		(a.Style == b.Style || a.Style != nil && b.Style != nil && *a.Style == *b.Style) &&
		reflect.DeepEqual(a.Config, b.Config) && reflect.DeepEqual(a.Variables, b.Variables) && reflect.DeepEqual(a.EntityVariables, b.EntityVariables)
}

// A static insertion shifts numeric IDs (including later CSS projections).
// Preserve existing nodes, reverse subscriptions and sibling references if
// the original anchors form an unchanged subsequence. Otherwise recompile.
func (d *DraftEngine) insertStatic(defs []Definition, dirty map[*node]bool) bool {
	if len(defs) <= len(d.defs) {
		return false
	}
	base := len(d.public)
	next := make([]*node, base+len(defs))
	copy(next, d.engine.nodes[:base])
	seen := make(map[Anchor]bool, len(defs))
	j := 0
	for i, b := range defs {
		t := b.Target
		if t.Part == "" {
			t.Part = "main"
		}
		if t.State == "" {
			t.State = "default"
		}
		if b.ID != uint32(i+1) || seen[t] || t.Page == "" || t.Widget == "" || t.Property == "" {
			return false
		}
		seen[t] = true
		if j < len(d.defs) && d.defs[j].Target == b.Target {
			if !sameSource(b.Source, d.defs[j].Source) {
				return false
			}
			next[base+i] = d.engine.nodes[base+j]
			j++
			continue
		}
		if b.Mode != "static" || b.Style != nil || b.Input != "" {
			return false
		}
		x, err := compile(b.Source, d.programs)
		if err != nil {
			return false
		}
		x.configureDisplay(t.Property)
		n := &node{expr: x}
		next[base+i] = n
		dirty[n] = true
	}
	if j != len(d.defs) {
		return false
	}
	for i, n := range next[base:] {
		n.id = defs[i].ID
	}
	d.defs, d.engine.nodes = defs, next
	return true
}

// Ordinary text and geometry changes keep the same anchor graph. Validate the
// complete change set before committing any replacement to the current engine.
func (d *DraftEngine) updateScalars(defs []Definition, dirty map[*node]bool) bool {
	if len(d.defs) != len(defs) {
		return false
	}
	var edits []int
	for i, b := range defs {
		old := d.defs[i]
		if b.ID != old.ID || b.Target != old.Target {
			return false
		}
		if sameSource(old.Source, b.Source) {
			continue
		}
		if b.Mode != "static" || old.Mode != "static" || b.Style != nil || old.Style != nil ||
			b.Type != old.Type || b.Input != "" || old.Input != "" {
			return false
		}
		edits = append(edits, i)
	}
	next := make([]expression, len(edits))
	for j, i := range edits {
		x, err := compile(defs[i].Source, d.programs)
		if err != nil {
			return false
		}
		x.configureDisplay(defs[i].Target.Property)
		next[j] = x
	}
	for j, i := range edits {
		n := d.engine.nodes[len(d.public)+i]
		n.expr = next[j]
		dirty[n] = true
	}
	d.defs = defs
	return true
}
