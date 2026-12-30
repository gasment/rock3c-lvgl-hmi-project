package main

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

type subscription struct {
	Native     bool     `json:"native,omitempty"`
	Builtin    bool     `json:"builtin,omitempty"`
	Op         string   `json:"op"`
	Revision   uint64   `json:"revision"`
	Generation uint64   `json:"generation"`
	Pages      []string `json:"pages"`
}
type wireFrame struct {
	ListRevision    uint32                    `json:"list_revision,omitempty"`
	RefreshBackdrop bool                      `json:"refresh_backdrop,omitempty"`
	Scene           *scene.Program            `json:"scene,omitempty"`
	Op              string                    `json:"op"`
	Revision        uint64                    `json:"revision"`
	Generation      uint64                    `json:"generation"`
	Seq             uint64                    `json:"seq"`
	Routes          map[uint32]binding.Anchor `json:"routes,omitempty"`
	Values          map[uint32]any            `json:"values"`
	Errors          map[uint32]string         `json:"errors,omitempty"`
	ComputedErrors  map[string]string         `json:"computed_errors,omitempty"`
	At              int64                     `json:"at_us"`
	Eval            int64                     `json:"eval_us"`
}

func layoutBindings(p project) (binding.Document, error) {
	var layout struct {
		Bindings []binding.Definition `json:"bindings"`
	}
	err := json.Unmarshal(p.Layout, &layout)
	layout.Bindings = append(layout.Bindings, p.EditorBindings...)
	if err == nil && p.Styles != nil {
		layout.Bindings = appendStyles(layout.Bindings, p.Styles)
	}
	return binding.Document{Version: binding.Version, Revision: p.Revision, Bindings: layout.Bindings}, err
}

func validateBindings(p project) error {
	doc, err := layoutBindings(p)
	if err != nil {
		return err
	}
	_, err = binding.Compile(doc, nil)
	return err
}

// A subscriber owns the only mutable copy of its snapshot. HA IDs are
// accumulated alongside the existing SSE deltas until the next batch.
type streamData struct {
	resume        previewResume
	themeOverride string
	overlay       map[string]string
	draft         *project
	styleEpoch    [3]uint64
	snapshot      binding.Snapshot
	localTimes    map[string]entityTimes
	delta         haDelta
}

func (d *streamData) collect(g *gateway) (binding.Snapshot, []string) {
	g.mu.Lock()
	local := g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
	reset := d.delta.reset
	epoch := [3]uint64{g.project.Revision, g.cssVariables.Revision, g.automationStyleEpoch}
	cssDirty := reset || d.styleEpoch != epoch
	var css map[string]string
	if cssDirty {
		p := g.project
		if d.draft != nil {
			p = *d.draft
		}
		overlay := g.panelCSS
		if d.draft != nil {
			overlay = d.overlay
		}
		css = g.styleVariablesLocked(p, overlay)
		d.styleEpoch = epoch
	}
	ids := d.delta.ids
	if ids == nil {
		ids = map[string]struct{}{}
	}
	if d.localTimes == nil {
		d.localTimes = make(map[string]entityTimes, len(local))
	}
	for k := range d.localTimes {
		if _, ok := local[k]; !ok {
			ids[k] = struct{}{}
			delete(d.localTimes, k)
		}
	}
	for k, v := range local {
		d.localTimes[k] = g.localTimesLocked(k, v)
	}
	// A draft theme changes the view only, never the device's history.
	if d.draft != nil && d.themeOverride != "" {
		v := local[themeCurrentEntity]
		v.State = d.themeOverride
		local[themeCurrentEntity] = v
	}
	theme := local[themeCurrentEntity].State
	remote := map[string]entity{}
	times := map[string]entityTimes{}
	if reset {
		remote = maps.Clone(g.remote)
		times = maps.Clone(g.haTimes)
	} else {
		for k := range ids {
			if v, ok := g.remote[k]; ok {
				remote[k] = v
				times[k] = g.haTimes[k]
			}
		}
	}
	d.delta = haDelta{}
	g.mu.Unlock()
	var changed []string
	if reset {
		d.snapshot = binding.Snapshot{States: make(map[string]binding.Entity, len(remote)+len(local))}
		changed = append(changed, "*")
	}
	states := d.snapshot.States
	if cssDirty && !reset {
		for k, v := range css {
			if old, ok := d.snapshot.CSS[k]; !ok || old != v {
				changed = append(changed, "css:"+k)
			}
		}
		for k := range d.snapshot.CSS {
			if _, ok := css[k]; !ok {
				changed = append(changed, "css:"+k)
			}
		}
	}
	if cssDirty {
		d.snapshot.CSS = css
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	keys := false
	update := func(k string, v entity, stamp entityTimes) {
		old, ok := states[k]
		next := observedEntity(k, v, stamp, old, now)
		if !ok {
			keys = true
		}
		if !ok || !reflect.DeepEqual(old, next) {
			states[k] = next
			changed = append(changed, k)
		}
	}
	for k := range ids {
		_, l := local[k]
		_, r := remote[k]
		if _, ok := states[k]; ok && !l && !r {
			delete(states, k)
			keys = true
			changed = append(changed, k)
		}
	}
	for k, v := range remote {
		if _, ok := local[k]; !ok {
			update(k, v, times[k])
		}
	}
	for k, v := range local {
		update(k, v, d.localTimes[k])
	}
	if keys {
		changed = append(changed, "@keys")
	}
	if d.snapshot.Theme["name"] != theme {
		d.snapshot.Theme = map[string]any{"name": theme}
		changed = append(changed, "@theme")
	}
	return d.snapshot, changed
}

type streamPlan struct {
	aliases  *widgetAliases
	lists    *matrixLists
	scene    *scene.Program
	engine   *binding.Engine
	sub      subscription
	epoch    uint64
	seq      uint64
	routes   map[uint32]binding.Anchor
	values   map[uint32]any
	errors   map[uint32]string
	computed map[string]string
}

func (g *gateway) plan(sub subscription) (*streamPlan, error) {
	g.mu.Lock()
	p := g.project
	g.mu.Unlock()
	if sub.Op != "subscribe" || sub.Generation == 0 || len(sub.Pages) == 0 || len(sub.Pages) > 128 || p.Revision != sub.Revision {
		return nil, errors.New("订阅参数或布局版本不符")
	}
	doc, err := layoutBindings(p)
	if err != nil {
		return nil, err
	}
	doc.Bindings = slices.DeleteFunc(doc.Bindings, func(b binding.Definition) bool { return !slices.Contains(sub.Pages, b.Target.Page) })
	if sub.Native {
		if sub.Builtin || p.Scene == nil || !slices.Equal(sub.Pages, []string{p.Scene.Page}) {
			return nil, errors.New("场景订阅无效")
		}
		ids := map[uint32]bool{}
		for _, id := range p.Scene.IDs {
			ids[id] = true
		}
		doc.Bindings = slices.DeleteFunc(doc.Bindings, func(b binding.Definition) bool { return !ids[b.ID] })
	}
	if sub.Builtin && slices.Contains(sub.Pages, "status") {
		doc.Bindings = statusBindings(doc.Bindings)
	}
	g.automation.mu.Lock()
	public, epoch := g.automation.document.Computed, g.automation.bindingEpoch
	g.automation.mu.Unlock()
	if !sub.Native {
		p.aliases = nil
	}
	engine, err := p.compileDisplay(doc, public)
	if err != nil {
		return nil, err
	}
	s := &streamPlan{engine: engine, sub: sub, epoch: epoch, routes: map[uint32]binding.Anchor{}, values: map[uint32]any{}, errors: map[uint32]string{}}
	if sub.Native {
		s.scene = p.Scene
		s.aliases = p.aliases
		s.lists = p.lists
	}
	for _, b := range doc.Bindings {
		s.routes[b.ID] = b.Target
	}
	return s, nil
}

func (p *streamPlan) frame(snapshot binding.Snapshot, changed []string) *wireFrame {
	start := time.Now()
	if p.lists != nil {
		snapshot = snapshot.WithCollections()
	}
	out := p.engine.Evaluate(snapshot, changed...)
	f := &wireFrame{Op: "patch", Revision: p.sub.Revision, Generation: p.sub.Generation, Seq: p.seq + 1, Values: map[uint32]any{}, Errors: map[uint32]string{}, At: start.UnixMicro(), Eval: time.Since(start).Microseconds()}
	full := p.seq == 0 || slices.Contains(changed, "*")
	// Theme automations can publish the selected CSS group in a later batch.
	// Keep the invalidation in the same frame as the corresponding styles.
	cssChanged := false
	if p.scene != nil {
		f.RefreshBackdrop = full
		for _, key := range changed {
			if key == "@theme" || strings.HasPrefix(key, "css:--group-") {
				f.RefreshBackdrop = true
				break
			}
			cssChanged = cssChanged || strings.HasPrefix(key, "css:")
		}
	}
	if full {
		f.Op = "snapshot"
		if p.seq == 0 {
			f.Scene = p.scene
		}
		f.Routes = p.routes
	}
	for _, r := range out {
		if p.scene != nil {
			a := p.routes[r.ID]
			key := a.Property
			if key == "checked" && r.Error != "" {
				// An unavailable entity cannot acknowledge a pending switch.
				r.Value = nil
			}
			if a.Item != "" || key == "checked_button" || key == "selected_button" {
				if r.Error != "" {
					// Animation styles carry an explicit stop value. Dropping it
					// could leave a stale loop running after a template failure.
					if key != "anim_bg" && key != "anim_image" {
						r.Value = nil
					}
				} else if a.Part == "" || a.Part == "main" {
					// The key's width is a weight. Inner parts use CSS pixel widths.
					if err := p.scene.ValidateMatrixValue(a.Widget, a.Item, key, r.Value); err != nil {
						r.Value, r.Error = nil, err.Error()
					}
				}
			}
			if scene.IsChartFont(key) || key == "font_resource" || key == "bg_resource" || (a.Item != "" && (key == "icon_checked" || key == "icon_pressed" || key == "icon_disabled")) {
				id, _ := r.Value.(string)
				want := "image"
				if key == "font_resource" || scene.IsChartFont(key) {
					want = "font"
				}
				if r.Error != "" {
					r.Value = nil
				} else if r.Value != nil && !(id == "none" && want == "image") && p.scene.Resources[id].Kind != want {
					r.Value = nil
					r.Error = "资源 ID 未注册或类型不匹配"
				}
			}
		}
		if !full && p.values[r.ID] == r.Value && p.errors[r.ID] == r.Error {
			continue
		}
		// A theme can also be applied by writing individual palette variables.
		if cssChanged && !f.RefreshBackdrop {
			key := p.routes[r.ID].Property
			f.RefreshBackdrop = key == "image_tint" || strings.HasSuffix(key, "_color") || strings.HasSuffix(key, "_opa")
		}
		p.values[r.ID], p.errors[r.ID] = r.Value, r.Error
		f.Values[r.ID] = r.Value
		if r.Error != "" {
			f.Errors[r.ID] = r.Error
		}
	}
	f.ComputedErrors = p.engine.ComputedErrors()
	p.aliases.publish(p.engine)
	f.ListRevision = p.lists.captureDisplay(snapshot, changed, full, p.engine)
	if !full && f.ListRevision == 0 && !f.RefreshBackdrop && len(f.Values) == 0 && maps.Equal(p.computed, f.ComputedErrors) {
		return nil
	}
	p.computed = f.ComputedErrors
	p.seq++
	return f
}

var streamLimit = make(chan struct{}, 4)

func (g *gateway) bindingStream(w http.ResponseWriter, r *http.Request) {
	if !g.display(r) || r.Header.Get("Origin") != "" {
		failure(w, 403, "仅限本机面板")
		return
	}
	select {
	case streamLimit <- struct{}{}:
		defer func() { <-streamLimit }()
	default:
		failure(w, 429, "订阅已满")
		return
	}
	up := websocket.Upgrader{HandshakeTimeout: 3 * time.Second}
	ws, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(8192)
	requests := make(chan subscription, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(requests)
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(35 * time.Second)) })
		for {
			var sub subscription
			if ws.ReadJSON(&sub) != nil {
				return
			}
			ws.SetReadDeadline(time.Now().Add(35 * time.Second))
			select {
			case requests <- sub:
			case <-done:
				return
			}
		}
	}()
	wake := make(chan struct{}, 1)
	d := streamData{delta: haDelta{reset: true}}
	g.mu.Lock()
	g.deltaListeners[wake] = &d.delta
	g.mu.Unlock()
	defer func() { g.mu.Lock(); delete(g.deltaListeners, wake); g.mu.Unlock() }()
	ping := time.NewTicker(12 * time.Second)
	defer ping.Stop()
	var p *streamPlan
	var clock secondClock
	defer clock.stop()
	var batch <-chan time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) != nil {
				return
			}
			continue
		case sub, ok := <-requests:
			if !ok || p != nil && sub.Generation <= p.sub.Generation {
				return
			}
			p, err = g.plan(sub)
			if err != nil {
				ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1008, "invalid subscription or revision"), time.Now().Add(time.Second))
				return
			}
			batch = nil
		case <-wake:
			if p != nil && batch == nil {
				batch = time.After(5 * time.Millisecond)
			}
			continue
		case <-clock.tick:
			clock.tick = nil
			if batch != nil {
				continue
			}
		case <-batch:
			batch = nil
			g.mu.Lock()
			revision := g.project.Revision
			g.mu.Unlock()
			if revision != p.sub.Revision {
				ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1008, "reload layout"), time.Now().Add(time.Second))
				return
			}
			g.automation.mu.Lock()
			epoch := g.automation.bindingEpoch
			g.automation.mu.Unlock()
			if epoch != p.epoch {
				seq := p.seq
				p, err = g.plan(p.sub)
				if err != nil {
					return
				}
				p.seq = seq
				g.mu.Lock()
				d.delta.reset = true
				g.mu.Unlock()
			}
		}
		f := p.frame(d.collect(g))
		clock.bindings(p.engine, d.snapshot, false)
		if f == nil {
			continue
		}
		ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if ws.WriteJSON(f) != nil {
			return
		}
	}
}
