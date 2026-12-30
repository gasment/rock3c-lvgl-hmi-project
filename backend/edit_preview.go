package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

// Editing sessions never own device access, a saved revision or a live engine.
// A missing/evicted base is a cache miss. Never apply a patch to another base.
type editSessions struct {
	sync.Mutex
	active map[string]*editSession
}
type editSession struct {
	sync.Mutex
	owner           string
	expires         time.Time
	version         uint64
	doc             editor.Document
	lower           editor.Draft
	styles          csslv.DraftStyles
	engine          binding.DraftEngine
	last            *editFrame
	validation      map[string]*validatedWidget
	capacity        *draftCapacity
	validatedAssets map[string]scene.Asset
	sizeBound       int
}
type editRequest struct {
	Layout  json.RawMessage
	Session string
	Base    uint64
	Edits   []struct {
		UID    string
		YAML   *string
		Parent string
		Add    *editor.Element
	}
}
type editFrame struct {
	Capacity  *draftCapacity            `json:"capacity,omitempty"`
	Nodes     []scene.Node              `json:"nodes"`
	Resolved  map[string]binding.Result `json:"resolved"`
	Visible   map[string]binding.Result `json:"visible"`
	Variables map[string]string         `json:"variables"`
	Resources map[string]scene.Asset    `json:"resources"`
	Sheet     string                    `json:"sheet,omitempty"`
}

const editTTL = 5 * time.Minute

func (pool *editSessions) get(id, owner string) (string, *editSession) {
	pool.Lock()
	defer pool.Unlock()
	now := time.Now()
	if pool.active == nil {
		pool.active = map[string]*editSession{}
	}
	var oldest string
	for k, v := range pool.active {
		if !v.expires.After(now) {
			delete(pool.active, k)
			continue
		}
		if oldest == "" || v.expires.Before(pool.active[oldest].expires) {
			oldest = k
		}
	}
	if id == "" {
		if len(pool.active) >= 4 {
			delete(pool.active, oldest)
		}
		id = token()
		pool.active[id] = &editSession{owner: owner}
		// Retire idle editors even when no further requests arrive.
		time.AfterFunc(editTTL, func() { pool.expire(id) })
	}
	s := pool.active[id]
	if s == nil || s.owner != owner {
		return "", nil
	}
	s.expires = now.Add(editTTL)
	return id, s
}
func (pool *editSessions) expire(id string) {
	pool.Lock()
	defer pool.Unlock()
	if s := pool.active[id]; s != nil {
		if left := time.Until(s.expires); left > 0 {
			time.AfterFunc(left, func() { pool.expire(id) })
		} else {
			delete(pool.active, id)
		}
	}
}

func (s *editSession) patch(req editRequest) (editor.Document, error) {
	if len(req.Layout) > 0 {
		return editor.Decode(req.Layout)
	}
	doc := s.doc
	byUID := map[string]*editor.Element{}
	var clone func([]editor.Element) []editor.Element
	clone = func(src []editor.Element) []editor.Element {
		out := slices.Clone(src)
		for i := range out {
			n := &out[i]
			byUID[n.UID] = n
			n.Children = clone(n.Children)
		}
		return out
	}
	doc.Children, doc.Popups = clone(doc.Children), clone(doc.Popups)
	added := false
	for _, e := range req.Edits {
		if added {
			return doc, fmt.Errorf("新增必须在批次末尾")
		}
		if e.Add != nil {
			if e.Add.UID == "" || e.YAML != nil || len(e.Add.Children) != 0 {
				return doc, fmt.Errorf("新增控件无效")
			}
			target := &doc.Children
			if e.Parent == "@popups" {
				target = &doc.Popups
			} else if e.Parent != "" {
				p := byUID[e.Parent]
				if p == nil {
					return doc, fmt.Errorf("父容器不存在")
				}
				target = &p.Children
			}
			*target = append(*target, *e.Add)
			added = true
		} else if n := byUID[e.UID]; n != nil && e.YAML != nil {
			n.YAML = *e.YAML
		} else {
			return doc, fmt.Errorf("更新控件无效")
		}
	}
	return doc, nil
}

func (g *gateway) previewEdit(w http.ResponseWriter, r *http.Request) {
	var req editRequest
	if !decodeLimited(w, r, &req, 3*maxBody) {
		return
	}
	id, s := g.editors.get(req.Session, cookie(r, adminCookie))
	if s == nil {
		failure(w, 409, "编辑会话过期")
		return
	}
	s.Lock()
	defer s.Unlock()
	if r.Context().Err() != nil {
		return
	}
	if req.Base != s.version || s.version == 0 && len(req.Layout) == 0 {
		failure(w, 409, "编辑草稿已更新")
		return
	}
	doc, err := s.patch(req)
	if err != nil {
		failure(w, 400, err)
		return
	}
	// Bound growth without re-encoding the entire tree on every keystroke.
	// Rebase on the exact normalized size when close to the limit.
	size := s.sizeBound
	if len(req.Layout) == 0 {
		raw, _ := json.Marshal(req.Edits)
		size += len(raw) + 32
	}
	if len(req.Layout) != 0 || size > 3*maxBody {
		raw, e := json.Marshal(doc)
		size = len(raw)
		if e != nil || size > 3*maxBody {
			failure(w, 400, "编辑布局过大")
			return
		}
	}
	frame, err := s.build(r.Context(), g, doc)
	if err != nil {
		var full *scene.CapacityError
		if errors.As(err, &full) {
			jsonResponse(w, 400, object{"error": err.Error(), "capacity": capacityReport(full.Stats)})
			return
		}
		failure(w, 400, err)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	s.version++
	frame.Capacity = s.capacity
	s.sizeBound = size
	w.Header().Set("X-Edit-Session", id)
	w.Header().Set("X-Edit-Base", fmt.Sprint(s.version))
	if due := s.engine.NextRefresh(); !due.IsZero() {
		w.Header().Set("X-Edit-Refresh-Ms", fmt.Sprint(max(1, time.Until(due).Milliseconds()+1)))
	}
	if s.last == nil || len(req.Layout) > 0 {
		jsonResponse(w, 200, frame)
	} else {
		jsonResponse(w, 200, frame.diff(s.last))
	}
	s.doc, s.last = doc, frame
}

func previewDefinitions(defs []binding.Definition, p *csslv.Program) []binding.Definition {
	if p == nil {
		return defs
	}
	var previewSlots csslv.Program
	previewSlots.Slots = make([]csslv.Slot, 0, min(512, len(p.Slots)/16))
	seen := map[string]bool{}
	for _, s := range p.Slots {
		// Overlay geometry and color use exactly the native values, including
		// alpha, rounding, variable changes and template projections.
		if s.Part == "scrollbar" {
			previewSlots.Slots = append(previewSlots.Slots, s)
			continue
		}
		switch s.Property {
		case "anim_image", "image_tint", "bg_resource", "font_resource", "image_fit", "image_position", "white_space", "text_overflow", "overflow_wrap":
			previewSlots.Slots = append(previewSlots.Slots, s)
		default:
			if d := s.Dynamic; d != nil && d.Name != "" && !seen[s.Widget+"/"+d.Name] {
				seen[s.Widget+"/"+d.Name] = true
				s.Property, s.Type, s.Codec = d.Name, "string", "preview"
				if d.Key == "animation" {
					s.Value = "none"
				}
				s.Part, s.Item, s.State = "", "", ""
				previewSlots.Slots = append(previewSlots.Slots, s)
			}
		}
	}
	return appendStyles(defs, &previewSlots)
}

func cssNodes(nodes []scene.Node) []csslv.DraftNode {
	out := make([]csslv.DraftNode, len(nodes))
	for i, n := range nodes {
		out[i] = csslv.DraftNode{ID: n.ID, Class: n.Class, Tag: n.Tag, Type: n.Type, Style: n.Style, Attrs: n.Attrs, Children: cssNodes(n.Children)}
		if len(n.PartStyles) > 0 {
			out[i].PartStyles = make([]csslv.PartDeclaration, 0, len(n.PartStyles))
		}
		for _, v := range n.PartStyles {
			out[i].PartStyles = append(out[i].PartStyles, csslv.PartDeclaration(v))
		}
	}
	return out
}

func (s *editSession) build(ctx context.Context, g *gateway, doc editor.Document) (*editFrame, error) {
	// Metadata checks read only the global manifest. Overlap those filesystem
	// operations with compilation, and join even on invalid YAML or cancellation.
	var assets map[string]scene.Asset
	var assetErr error
	var pending sync.WaitGroup
	if doc.Resources != "" {
		pending.Go(func() { assets, assetErr = g.importResources(doc.Resources) })
		defer pending.Wait()
	}
	result, err := s.lower.Lower(doc)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	g.mu.Lock()
	globals := g.styleVariablesLocked(project{})
	g.mu.Unlock()
	styles, err := s.styles.Compile(cssNodes(result.Nodes), s.lower.Sheet, s.lower.GridResolved, s.lower.Templates, globals)
	if err != nil {
		return nil, err
	}
	filterResourceSlots(styles, result.Bindings)
	pending.Wait()
	if assetErr != nil {
		return nil, assetErr
	}
	for _, icon := range result.Toast.Icons {
		if icon != "" && icon != "none" && assets[icon].Kind != "image" {
			return nil, fmt.Errorf("Toast 图标 %s 需要已注册的图片 ID", icon)
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = s.validate(result, styles, assets); err != nil {
		return nil, err
	}
	defs := previewDefinitions(result.Bindings, styles)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	g.bindingPreview.mu.Lock()
	snap := g.bindingSnapshot()
	g.bindingPreview.mu.Unlock()
	snap.CSS = styles.Variables(globals)
	g.automation.mu.Lock()
	computed := g.automation.document.Computed
	g.automation.mu.Unlock()
	values, err := s.engine.Evaluate(defs, computed, snap)
	if err != nil {
		return nil, err
	}
	frame := &editFrame{Nodes: result.Nodes, Resources: assets, Variables: snap.CSS, Visible: map[string]binding.Result{}, Resolved: make(map[string]binding.Result, len(values))}
	if styles != nil {
		frame.Sheet = styles.PreviewCSS
	}
	for _, r := range values {
		a := defs[r.ID-1].Target
		if a.Property == "visible" {
			frame.Visible[a.Widget] = r
		} else {
			frame.Resolved[previewAddress(a)] = r
		}
	}
	if n := len(frame.Nodes); n > 0 && frame.Nodes[n-1].Type == "toast" {
		frame.Nodes = frame.Nodes[:n-1]
	}
	return frame, nil
}

// The v4 editor emits only native widgets with widget-local anchors. The
// builder checks the global tree, names, group modes, slots and permissions.
// Revalidate changed routing tables with the same native compiler, accounting
// for the global budgets separately.
type validatedWidget struct {
	node  scene.Node
	css   *byte
	stats *scene.Stats
}

// Draft leaves share immutable matrix/slider payloads with earlier frames.
// Compare the small layout fields without recursively walking those payloads.
func sameEditNode(a, b scene.Node) bool {
	return a.ID == b.ID && a.YAML == b.YAML && a.Type == b.Type && a.Class == b.Class &&
		a.Tag == b.Tag && a.Style == b.Style && a.Text == b.Text && slices.Equal(a.Options, b.Options) &&
		maps.Equal(a.Attrs, b.Attrs) && slices.Equal(a.PartStyles, b.PartStyles) &&
		(a.Model3D == b.Model3D || reflect.DeepEqual(a.Model3D, b.Model3D)) &&
		(a.ButtonMatrix == b.ButtonMatrix || reflect.DeepEqual(a.ButtonMatrix, b.ButtonMatrix)) &&
		(a.Input == b.Input || reflect.DeepEqual(a.Input, b.Input)) &&
		(a.Roller == b.Roller || reflect.DeepEqual(a.Roller, b.Roller)) &&
		(a.Slider == b.Slider || reflect.DeepEqual(a.Slider, b.Slider)) &&
		(a.Popup == b.Popup || a.Popup != nil && b.Popup != nil && *a.Popup == *b.Popup) &&
		(len(a.Children) == 0 && len(b.Children) == 0 || reflect.DeepEqual(a.Children, b.Children))
}

func (s *editSession) validate(result editor.Result, p *csslv.Program, assets map[string]scene.Asset) error {
	next := make(map[string]*validatedWidget, len(s.validation))
	if !reflect.DeepEqual(s.validatedAssets, assets) {
		s.validation = nil
	}
	// Index only the invalidated controls. Unchanged definitions and style
	// slots need no allocation, even for large matrices and sets of states.
	changed := map[string]bool{}
	var check func([]scene.Node)
	check = func(list []scene.Node) {
		for _, n := range list {
			check(n.Children)
			// Private labels (e.g. a list's empty state) have their own
			// bindings and are validated below exactly once as well.
			n.Children = nil
			rec := s.validation[n.ID]
			if rec == nil || rec.css != s.styles.ID(n.ID) || !sameEditNode(rec.node, n) {
				changed[n.ID] = true
			}
		}
	}
	check(result.Nodes)
	defs := map[string][]binding.Definition{}
	for _, v := range result.Bindings {
		if changed[v.Target.Widget] {
			defs[v.Target.Widget] = append(defs[v.Target.Widget], v)
		}
	}
	styles := map[string][]csslv.Slot{}
	if p != nil {
		for _, v := range p.Slots {
			if changed[v.Widget] {
				styles[v.Widget] = append(styles[v.Widget], v)
			}
		}
	}
	sum := &scene.Stats{Widgets: make(map[string]scene.RouteCounts, len(s.validation))}
	if len(result.Nodes) == 0 {
		empty, err := scene.CompileDraft(nil, binding.Document{Version: binding.Version}, nil, assets)
		if err != nil {
			return err
		}
		sum.Add(empty.Stats)
	}
	var visit func([]scene.Node) error
	visit = func(nodes []scene.Node) error {
		for _, n := range nodes {
			children := n.Children
			n.Children = nil
			css := s.styles.ID(n.ID)
			rec := s.validation[n.ID]
			if changed[n.ID] {
				a := map[string]map[string]any{}
				if c := result.Actions[n.ID]; c != nil {
					a[n.ID] = c
				}
				actions, err := compileWidgetActions(a)
				if err != nil {
					return err
				}
				if rows := result.ButtonActions[n.ID]; len(rows) > 0 {
					// A hotspot may use a selector only for its action.
					if n.Model3D != nil {
						for _, row := range rows {
							if src, _ := row.Config["entity"].(string); binding.IsDynamicEntity(src) {
								if err = s.engine.ValidateWidget(nil, n.ID, src); err != nil {
									return fmt.Errorf("%s · devices.%s.entity: %w", n.ID, row.Item, err)
								}
							}
						}
					}
					if err = compileButtonActions(actions, map[string][]widget.ButtonAction{n.ID: rows}); err != nil {
						return err
					}
				}
				local := appendStyles(defs[n.ID], &csslv.Program{Slots: styles[n.ID]})
				if err = s.engine.ValidateWidget(local, n.ID, n.Attrs["data-entity"]); err != nil {
					return err
				}
				native, err := scene.CompileDraft([]scene.Node{n}, binding.Document{Version: binding.Version, Bindings: local}, interactionTable(actions), assets)
				if err != nil {
					return err
				}
				rec = &validatedWidget{n, css, native.Stats}
			}
			next[n.ID] = rec
			sum.Add(rec.stats)
			if err := visit(children); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(result.Nodes); err != nil {
		return err
	}
	if err := sum.Check(); err != nil {
		return err
	}
	s.capacity = capacityReport(sum)
	s.capacity.styles(p)
	s.validation = next
	s.validatedAssets = assets
	return nil
}

// Deltas carry child IDs only when sibling order changes. The browser retains
// the complete acknowledged frame independently of the mounted DOM.
type editIndex struct {
	nodes map[string]*scene.Node
	order map[string][]string
}

func indexFrame(frame *editFrame) editIndex {
	idx := editIndex{map[string]*scene.Node{}, map[string][]string{}}
	var walk func(string, []scene.Node)
	walk = func(id string, nodes []scene.Node) {
		if len(nodes) == 0 {
			return
		}
		children := make([]string, len(nodes))
		for i := range nodes {
			n := &nodes[i]
			children[i] = n.ID
			walk(n.ID, n.Children)
			idx.nodes[n.ID] = n
		}
		idx.order[id] = children
	}
	walk("", frame.Nodes)
	return idx
}
func (f *editFrame) diff(old *editFrame) any {
	if f.Sheet != old.Sheet || !reflect.DeepEqual(f.Variables, old.Variables) || !reflect.DeepEqual(f.Resources, old.Resources) {
		return f
	}
	a, b := indexFrame(f), indexFrame(old)
	replace := map[string]scene.Node{}
	for k, node := range a.nodes {
		n := *node
		n.Children = nil
		if old := b.nodes[k]; old != nil {
			prev := *old
			prev.Children = nil
			if sameEditNode(n, prev) {
				continue
			}
		}
		replace[k] = n
	}
	for k, v := range a.order {
		if slices.Equal(v, b.order[k]) {
			delete(a.order, k)
		}
		delete(b.order, k)
	}
	for k := range b.order {
		a.order[k] = []string{}
	}
	out := object{"delta": true, "replace": replace, "order": a.order}
	if f.Capacity != nil {
		out["capacity"] = f.Capacity.delta(old.Capacity)
	}
	for _, pair := range []struct {
		name      string
		cur, prev map[string]binding.Result
	}{{"visible", f.Visible, old.Visible}, {"resolved", f.Resolved, old.Resolved}} {
		patch := map[string]any{}
		for k, v := range pair.cur {
			// Numeric route IDs are transient; the canvas uses semantic addresses.
			if prev, ok := pair.prev[k]; !ok || v.Error != prev.Error || v.Value != prev.Value {
				patch[k] = v
			}
		}
		for k := range pair.prev {
			if _, ok := pair.cur[k]; !ok {
				patch[k] = nil
			}
		}
		out[pair.name] = patch
	}
	return out
}
