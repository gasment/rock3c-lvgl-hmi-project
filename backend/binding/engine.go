package binding

import (
	"fmt"
	"maps"
	"math"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

type deps map[string]bool
type node struct {
	input     *node
	selector  *node
	consumers []*node
	id        uint32
	key       string
	expr      expression
	reads     deps
	last      any
	lastError string
	valid     bool // Last display value is successful, not a fallback.
	volatile  bool // Draft-only input, never exported as an entity dependency.
}

// Engine belongs to a single consumer. Supply a complete immutable snapshot
// and all changed IDs per batch. No JS executes on the entity producer.
type Engine struct {
	nodes       []*node
	selectors   map[selectorKey]*node
	reverse     map[string]map[*node]bool
	values      map[string]any
	failures    map[string]string
	retries     map[*node]timeoutRetry
	minute      time.Time
	initialized bool
	hasInputs   bool
	hasRows     bool
	draft       bool
}

func Compile(doc Document, public []Computed) (*Engine, error) {
	return compileWithPrograms(doc, public, map[string]*goja.Program{})
}

func compileWithPrograms(doc Document, public []Computed, cache map[string]*goja.Program) (*Engine, error) {
	if doc.Version != Version || len(public) > 64 {
		return nil, fmt.Errorf("协议版本或计算变量数量无效")
	}
	e := &Engine{reverse: map[string]map[*node]bool{}, values: map[string]any{}, failures: map[string]string{}}
	names := map[string]bool{}
	for _, c := range public {
		if !name.MatchString(c.ID) || names[c.ID] || c.Type == "color" {
			return nil, fmt.Errorf("计算变量 ID 重复、无效或类型不支持: %s", c.ID)
		}
		names[c.ID] = true
		x, err := compile(c.Source, cache)
		if err != nil {
			return nil, fmt.Errorf("computed.%s: %w", c.ID, err)
		}
		e.nodes = append(e.nodes, &node{key: c.ID, expr: x})
	}
	ids := map[uint32]bool{}
	targets := map[Anchor]*node{}
	// Intern projections even when the compiled scene was read back from JSON.
	type declaration struct {
		page, widget, item, cssSource string
		spec                          csslv.Dynamic
	}
	styles := map[declaration]*csslv.Dynamic{}
	for _, b := range doc.Bindings {
		t := b.Target
		if t.Part == "" {
			t.Part = "main"
		}
		if t.State == "" {
			t.State = "default"
		}
		if b.ID == 0 || ids[b.ID] || targets[t] != nil || t.Page == "" || t.Widget == "" || t.Property == "" {
			return nil, fmt.Errorf("锚点或绑定 ID 无效或重复: %d", b.ID)
		}
		ids[b.ID] = true
		if b.Style != nil && (b.Style.Name != "" || b.Style.Gradient) {
			k := declaration{page: t.Page, widget: t.Widget, spec: *b.Style}
			if b.Style.Name == "" {
				k.cssSource = b.Source.Source
			}
			if b.Row != nil {
				k.item = t.Item
			}
			if prev := styles[k]; prev != nil {
				b.Style = prev
			} else {
				// Projections share a declaration only within the same row.
				if b.Row != nil {
					spec := *b.Style
					b.Style = &spec
				}
				styles[k] = b.Style
			}
		}
		x, err := compile(b.Source, cache)
		x.configureDisplay(t.Property)
		if b.Row != nil {
			e.hasRows = true
			x.rowHidden = t.Property == "hidden"
			if matrixtext.Index(t.Property) > 0 {
				x.displayText = b.Type == "string"
			}
		}
		if err != nil {
			if b.Style != nil {
				return nil, fmt.Errorf("%s %s: %w", t.Widget, b.Style.Key, err)
			}
			return nil, fmt.Errorf("binding %d: %w", b.ID, err)
		}
		n := &node{id: b.ID, expr: x}
		if IsDynamicEntity(x.Entity) {
			if err := e.bindSelector(n, t.Widget, cache); err != nil {
				return nil, fmt.Errorf("%s · entity: %w", t.Widget, err)
			}
			if x.Mode == "entity" && x.Fallback == nil && t.Item != "" && matrixtext.IsText(t.Property) {
				// LVGL matrix keys reserve the empty string as the end marker.
				n.expr.Fallback = " "
			}
		}
		if b.Input != "" {
			ref := t
			ref.Property = b.Input
			if b.CarouselInput {
				ref.Item = b.InputItem
				if t.Property != "visible" || targets[ref] == nil || targets[ref].expr.Type != "string" {
					return nil, fmt.Errorf("%s 显隐条件缺少轮播文本 %s", t.Widget, b.Input)
				}
			}
			n.input = targets[ref]
			e.hasInputs = true
			if b.Mode != "template" || !name.MatchString(b.InputVariable) || n.input == nil || n.input.input != nil {
				return nil, fmt.Errorf("%s.%s 无效的同级数值来源 %s", t.Widget, t.Property, b.Input)
			}
			n.input.consumers = append(n.input.consumers, n)
		}
		targets[t] = n
		e.nodes = append(e.nodes, n)
	}
	// A declaration owns one VM regardless of its number of native slots.
	budget := 96
	realms := map[*csslv.Dynamic]*realm{}
	for _, n := range e.nodes {
		if spec := n.expr.Style; spec != nil && realms[spec] != nil {
			n.expr.realm = realms[spec]
			continue
		}
		if n.expr.code != nil && !n.expr.rowHidden && budget > 0 {
			n.expr.realm = &realm{}
			if n.expr.Style != nil {
				realms[n.expr.Style] = n.expr.realm
			}
			budget--
		}
	}
	return e, nil
}

func (e *Engine) track(n *node, read deps, failed bool) {
	if e.draft {
		n.volatile = read[draftVolatile] || failed && n.volatile
		delete(read, draftVolatile)
	}
	if failed {
		maps.Copy(read, n.reads)
	}
	if maps.Equal(n.reads, read) {
		return
	}
	for k := range n.reads {
		delete(e.reverse[k], n)
		if len(e.reverse[k]) == 0 {
			delete(e.reverse, k)
		}
	}
	for k := range read {
		if e.reverse[k] == nil {
			e.reverse[k] = map[*node]bool{}
		}
		e.reverse[k][n] = true
	}
	n.reads = read
}

// A fixed pool bounds CPU use across subscribers. Each job gets an isolated
// JS realm. Only the batch owner updates the index and the result cache.
type evaluation struct {
	n     *node
	read  deps
	value any
	err   error
}

var workers = sync.OnceValue(func() chan func() {
	jobs := make(chan func(), 32)
	for range 2 {
		go func() {
			for job := range jobs {
				job()
			}
		}()
	}
	return jobs
})

// Evaluate initializes every node once. Later batches only visit dependents.
// Pass "*" on snapshot replacement, "@keys" on membership changes, "@theme"
// on theme changes. Computed nodes form one layer before display bindings.
func (e *Engine) Evaluate(s Snapshot, changed ...string) []Result {
	return e.evaluate(s, changed, nil)
}

func (e *Engine) evaluate(s Snapshot, changed []string, dirty map[*node]bool) []Result {
	if e.hasRows {
		s = s.WithCollections()
	}
	inputs := &batchInputs{Snapshot: s, now: time.Now(), draft: e.draft}
	full := !e.initialized || slices.Contains(changed, "*")
	if dirty == nil {
		dirty = map[*node]bool{}
	}
	mark := func(k string) {
		for n := range e.reverse[k] {
			dirty[n] = true
		}
	}
	for _, k := range changed {
		mark(k)
	}
	if minute := inputs.now.Truncate(time.Minute); !minute.Equal(e.minute) {
		e.minute = minute
		mark(minuteKey)
	}
	e.collectRetries(inputs.now, full, dirty)
	var results []Result
	commit := func(out evaluation) {
		n, read, value, err := out.n, out.read, out.value, out.err
		// A failed consumer must not keep the previous light subscribed
		// after its selector changed. The selector tracks its own inputs.
		e.track(n, read, err != nil && n.selector == nil)
		pending := e.recordTimeout(n, err)
		msg := ""
		if err != nil {
			msg = err.Error()
			value = n.expr.Fallback
			// A list slot may now belong to another row. Never reuse its
			// old content, or a value from a previous dynamic entity.
			if pending && n.valid && n.expr.Row == nil {
				value = n.last
			} else {
				n.valid = false
			}
		} else {
			n.valid = true
		}
		if n.key != "" {
			n.last = value
			if msg != "" {
				e.failures[n.key] = msg
			} else {
				delete(e.failures, n.key)
			}
			if old, ok := e.values[n.key]; !ok || old != value {
				e.values[n.key] = value
				mark("computed:" + n.key)
			}
			return
		}
		if !full && n.expr.Mode == "entity" && n.last == value && n.lastError == msg {
			return
		}
		if len(n.consumers) > 0 && n.last != value {
			for _, consumer := range n.consumers {
				// An old readout must not be paired with a new point value.
				consumer.valid = false
				dirty[consumer] = true
			}
		}
		n.last, n.lastError = value, msg
		results = append(results, Result{n.id, value, n.dependencies(), msg})
	}
	// Only scenes with sibling inputs need the final dependent pass.
	phases := 2
	if e.hasInputs {
		phases++
	}
	for phase := 0; phase < phases; phase++ {
		if phase == 1 && len(e.selectors) != 0 {
			e.selectEntities(inputs, full, dirty)
		}
		public := phase == 0
		var batch []evaluation
		add := func(n *node) {
			if (n.key != "") == public && (n.input != nil) == (phase == 2) {
				if n.input != nil {
					if n.expr.CarouselInput {
						n.expr.inputValue = carouselCount(n.input.last)
					} else {
						n.expr.inputValue, _ = normalize("float", n.input.last)
					}
				}
				batch = append(batch, evaluation{n: n, read: deps{}})
			}
		}
		if full {
			for _, n := range e.nodes {
				add(n)
			}
		} else {
			for n := range dirty {
				add(n)
			}
		}
		var pending sync.WaitGroup
		// All projections of one declaration observe exactly the same JS
		// return value, including when the expression uses Math.random().
		var groups map[*csslv.Dynamic][]*evaluation
		for i := range batch {
			task := &batch[i]
			task.n.expr.deferred = e.retries[task.n].running
			if selector := task.n.selector; selector != nil {
				id, _ := selector.last.(string)
				if task.n.expr.Entity != id {
					task.n.valid = false
					delete(e.retries, task.n)
					task.n.expr.deferred = false
				}
				task.n.expr.Entity = id
				if row := task.n.expr.Row; row != nil && task.n.expr.Entity == "" {
					// Empty slots must never retain the previous list or observe "".
					task.value = row.Empty
					continue
				}
				if selector.lastError != "" {
					task.err = fmt.Errorf("entity: %s", selector.lastError)
					continue
				}
				if task.n.expr.Entity == "" && task.n.expr.Mode == "entity" {
					task.value = task.n.expr.unboundValue()
					continue
				}
			}
			if x := task.n.expr; x.Style != nil {
				if groups == nil {
					groups = make(map[*csslv.Dynamic][]*evaluation)
				}
				groups[x.Style] = append(groups[x.Style], task)
				continue
			}
			expr := &task.n.expr
			if row := expr.Row; row != nil {
				task.read[expr.Entity] = true

				key, item, exists := inputs.Collection(expr.Entity, row.Path).Row(row.Index)
				if !exists {
					task.value = row.Empty
					continue
				}
				if expr.rowHidden {
					task.value = false
					continue
				}
				expr.rowKey, expr.rowItem = key, item
			}
			run := func() {
				task.value, task.err = expr.eval(inputs, e.values, task.read, public)
				if expr.Row != nil {
					expr.rowKey, expr.rowItem = nil, nil
				}
			}
			if expr.code == nil {
				run()
			} else {
				pending.Add(1)
				workers() <- func() { defer pending.Done(); run() }
			}
		}
		for _, group := range groups {
			x := group[0].n.expr
			if row := x.Row; row != nil {
				key, item, exists := inputs.Collection(x.Entity, row.Path).Row(row.Index)
				for _, task := range group {
					task.read[x.Entity] = true
				}
				if !exists {
					continue
				}
				x.rowKey, x.rowItem = key, item
			}
			run := func() { x.evalStyle(inputs, e.values, group) }
			if x.code == nil {
				run()
			} else {
				pending.Add(1)
				workers() <- func() { defer pending.Done(); run() }
			}
		}
		pending.Wait()
		for _, task := range batch {
			commit(task)
		}
	}
	if !full || e.hasInputs {
		slices.SortFunc(results, func(a, b Result) int { return int(a.ID) - int(b.ID) })
	}
	e.armRetries()
	e.initialized = true
	return results
}

func (x expression) evalStyle(s *batchInputs, values map[string]any, group []*evaluation) {
	read := group[0].read
	var v any = x.Source.Source
	var err error
	if x.Mode == "template" {
		v, err = x.run(s, values, read, false)
	}
	var raw string
	var slots map[string]csslv.Slot
	if err == nil {
		raw, err = csslv.Resolve(fmt.Sprint(v), s.CSS, func(k string) { read["css:"+k] = true })
	}
	if err == nil {
		slots, raw, err = x.Style.Evaluate(raw)
	}
	for i, task := range group {
		if i > 0 {
			maps.Copy(task.read, read)
		}
		task.err = err
		if err != nil {
			continue
		}
		target := task.n.expr
		if target.Path == "preview" {
			task.value = raw
			continue
		}
		slot, ok := slots["/"+target.Path]
		if !ok {
			task.err = fmt.Errorf("%s 返回值改变了原生属性或单位", x.Style.Key)
			continue
		}
		task.value, task.err = normalize(target.Type, slot.Value)
	}
}

// Observes follows the actual branch taken by templates in the last batch.
func (e *Engine) Observes(id string) bool { return len(e.reverse[id]) != 0 }

func (e *Engine) ComputedErrors() map[string]string { return maps.Clone(e.failures) }

func (x expression) eval(s *batchInputs, values map[string]any, read deps, public bool) (any, error) {
	if x.Mode == "static" {
		return x.Value, nil
	}
	var v any
	var err error
	if x.Mode == "css" {
		v = x.Source.Source
	} else if x.Mode == "entity" {
		read[x.Entity] = true
		ent, ok := s.States[x.Entity]
		// A disconnected light sensor may retain its last numeric attributes.
		// Keep the subscription, but do not mistake them for a fresh reading.
		if (x.Projection == "ambient_lux" || x.Projection == "ambient_level") && (!ok || !ent.Available) {
			return x.unboundValue(), nil
		}
		if !ok {
			return nil, fmt.Errorf("实体不存在: %s", x.Entity)
		}
		ent.ID = x.Entity
		v, err = x.direct(ent)
		if x.Type == "bool" && x.fields[0] == "state" {
			switch v {
			case "on":
				v = true
			case "off":
				v = false
			}
		}
	} else {
		v, err = x.run(s, values, read, public)
	}
	if err != nil {
		return nil, err
	}
	if str, ok := v.(string); ok && (x.Mode == "css" || strings.HasPrefix(str, "var(")) {
		raw, e := csslv.Resolve(str, s.CSS, func(k string) { read["css:"+k] = true })
		if e != nil {
			return nil, e
		}
		codec := ""
		if x.Mode == "css" {
			codec = x.Path
		}
		if codec == "" && x.Type == "color" {
			a, e := csslv.Convert("alpha", raw)
			if e != nil || a != 255 {
				return nil, fmt.Errorf("独立颜色锚点需要不透明颜色")
			}
			codec = "rgb"
		}
		v, e = csslv.Convert(codec, raw)
		if e != nil {
			return nil, e
		}
		if x.Type == "bool" {
			v, e = strconv.ParseBool(raw)
			if e != nil {
				return nil, e
			}
		}
	}
	// Display numeric and boolean entity/template scalars without a JS wrapper.
	if x.displayText {
		switch v.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, bool:
			v = fmt.Sprint(v)
		}
	}
	if x.lineLimit > 0 {
		if s, ok := v.(string); ok && (len(s) > x.lineLimit || strings.ContainsAny(s, "\r\n\x00")) {
			return nil, fmt.Errorf("选项控件需要单行内容，最长 %d 字节", x.lineLimit)
		}
	}
	if x.Scale > 0 {
		num, e := normalize("float", v)
		if e != nil {
			return nil, e
		}
		v = math.Round(num.(float64) * float64(x.Scale))
	}
	if x.Projection != "" {
		v, err = csslv.Project(x.Projection, v)
		if err != nil {
			return nil, err
		}
	}
	return normalize(x.Type, v)
}

// Count the already evaluated TC1 rows, never the fallback. Text fields
// cannot contain record separators. No JS or HA reads are repeated here.
func carouselCount(v any) int {
	raw, _ := v.(string)
	if !strings.HasPrefix(raw, "\x1eTC1:") {
		return 0
	}
	_, body, _ := strings.Cut(raw[1:], "\x1e")
	n := 0
	for row := range strings.SplitSeq(body, "\x1e") {
		_, rest, _ := strings.Cut(row, "\x1f")
		_, flags, _ := strings.Cut(rest, "\x1f")
		if strings.HasPrefix(flags, "1\x1f") {
			n++
		}
	}
	return n
}
