package binding

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"rock3c_lvgl_hmi/backend/csslv"
)

// Selectors aren't scene anchors. A widget's properties share the same
// selection, even across sibling-input phases and dynamic list slots.
type selectorKey struct{ widget, source string }

var entityID = regexp.MustCompile("^[a-z0-9_]+\\.[a-z0-9_]+$")

// UnboundEntity is an explicit selection, distinct from a missing variable,
// a malformed ID, and an entity that has not yet arrived from HA.
const UnboundEntity = "none"

// ValidEntityRef checks the static shape; Compile validates dynamic selectors.
func ValidEntityRef(src string) bool { return entityID.MatchString(src) || IsDynamicEntity(src) }

func IsDynamicEntity(src string) bool {
	src = strings.TrimSpace(src)
	return src == UnboundEntity || strings.HasPrefix(src, "var(") || strings.HasPrefix(src, "[[[")
}

func compileSelector(src string, vars map[string]any, cache map[string]*goja.Program) (expression, error) {
	src = strings.TrimSpace(src)
	if src == UnboundEntity {
		return compile(Source{Mode: "static", Type: "string", Value: src}, cache)
	}
	s := Source{Mode: "template", Type: "string", Source: src, Variables: vars}
	if strings.HasPrefix(src, "var(") {
		s.Mode = "css"
		name, _, _ := strings.Cut(strings.TrimSuffix(src[4:], ")"), ",")
		name = strings.TrimSpace(name)
		if !strings.HasSuffix(src, ")") || !csslv.Variable.MatchString(name) {
			return expression{}, fmt.Errorf("需要 var(--name) 或 var(--name, 默认实体 ID)")
		}
		if _, err := csslv.Resolve(src, map[string]string{name: name}, func(string) {}); err != nil {
			return expression{}, err
		}
	}
	return compile(s, cache)
}

func (e *Engine) bindSelector(n *node, widget string, cache map[string]*goja.Program) error {
	vars := n.expr.EntityVariables
	if vars == nil {
		vars = n.expr.Variables
	}
	sel, err := e.selector(selectorKey{widget, n.expr.Entity}, vars, cache)
	if err != nil {
		return err
	}
	n.selector = sel
	sel.consumers = append(sel.consumers, n)
	return nil
}

// A widget with only static labels may still need the alias in its event context.
func (e *Engine) AddEntity(widget, source string, vars map[string]any) error {
	_, err := e.selector(selectorKey{widget, source}, vars, make(map[string]*goja.Program))
	return err
}

func (e *Engine) selector(key selectorKey, vars map[string]any, cache map[string]*goja.Program) (*node, error) {
	if e.selectors == nil {
		e.selectors = map[selectorKey]*node{}
	}
	sel := e.selectors[key]
	if sel == nil {
		x, err := compileSelector(key.source, vars, cache)
		if err != nil {
			return nil, err
		}
		sel = &node{expr: x}
		e.selectors[key] = sel
	}
	return sel, nil
}

// SelectedEntity returns the same ID used by the last display batch. This
// also keeps the action snapshot for a dynamic list tied to the visible rows.
func (e *Engine) SelectedEntity(widget, source string) string {
	if !IsDynamicEntity(source) {
		return source
	}
	if e != nil {
		if n := e.selectors[selectorKey{widget, source}]; n != nil {
			id, _ := n.last.(string)
			return id
		}
	}
	return ""
}

func (n *node) dependencies() []string {
	read := n.reads
	if n.selector != nil {
		read = maps.Clone(read)
		if read == nil {
			read = deps{}
		}
		maps.Copy(read, n.selector.reads)
	}
	return slices.Sorted(maps.Keys(read))
}

func (e *Engine) selectEntities(inputs *batchInputs, full bool, dirty map[*node]bool) {
	var tasks []*evaluation
	var pending sync.WaitGroup
	for _, sel := range e.selectors {
		if !full && !dirty[sel] && sel.last != nil {
			continue
		}
		task := &evaluation{n: sel, read: deps{}}
		sel.expr.deferred = e.retries[sel].running
		tasks = append(tasks, task)
		run := func() {
			v, err := sel.expr.eval(inputs, e.values, task.read, false)
			id, _ := v.(string)
			id = strings.TrimSpace(id)
			if id == UnboundEntity {
				id = ""
			} else if err == nil && !entityID.MatchString(id) {
				err = fmt.Errorf("需要返回 domain.object_id 格式的实体 ID 或 none")
			}
			if err != nil {
				id = ""
			}
			task.value, task.err = id, err
		}
		if sel.expr.code == nil {
			run()
		} else {
			pending.Add(1)
			workers() <- func() { defer pending.Done(); run() }
		}
	}
	pending.Wait()
	for _, task := range tasks {
		n := task.n
		e.track(n, task.read, task.err != nil)
		// An unresolved selector must not leave an actionable old alias.
		e.recordTimeout(n, task.err)
		msg := ""
		if task.err != nil {
			msg = task.err.Error()
		}
		if n.last != task.value || n.lastError != msg {
			n.last, n.lastError = task.value, msg
			for _, consumer := range n.consumers {
				dirty[consumer] = true
			}
		}
		delete(dirty, n)
	}
}
