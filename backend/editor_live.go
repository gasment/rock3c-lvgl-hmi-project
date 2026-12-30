package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

// Each draft has its own dependency graph and snapshot. The first record
// supplies geometry, subsequent records only carry changed results or CSS.
func (g *gateway) livePreview(w http.ResponseWriter, r *http.Request, p project, nodes []scene.Node, resume previewResume) {
	wake := make(chan struct{}, 1)
	d := streamData{draft: &p, delta: haDelta{reset: true}, resume: resume}
	if theme := r.URL.Query().Get("theme"); theme == "light" || theme == "dark" {
		d.themeOverride = theme
	}
	draft := g.openActionDraft(r, p, &d, wake)
	defer g.closeActionDraft(draft)
	g.mu.Lock()
	g.deltaListeners[wake] = &d.delta
	g.mu.Unlock()
	defer func() { g.mu.Lock(); delete(g.deltaListeners, wake); g.mu.Unlock() }()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	ctrl := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	send := func(v any) bool {
		_ = ctrl.SetWriteDeadline(time.Now().Add(8 * time.Second))
		defer ctrl.SetWriteDeadline(time.Time{})
		return enc.Encode(v) == nil && ctrl.Flush() == nil
	}
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	var engine *binding.Engine
	var epoch uint64
	var css, session map[string]string
	var initialized uint64
	type value struct {
		Value any    `json:"value"`
		Error string `json:"error,omitempty"`
	}
	last := map[string]value{}
	var lastPage, lastPopup string
	var swipeEpoch uint32
	var lastTheme any
	seen := map[string]value{}
	first := true
	var clock secondClock
	defer clock.stop()
	var interval <-chan time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		if !first {
			select {
			case <-r.Context().Done():
				return
			case <-ping.C:
				if !g.admin(r) || !send(object{}) {
					return
				}
				continue
			case <-interval:
			case <-clock.tick:
				clock.tick = nil
			case <-wake:
				select {
				case <-r.Context().Done():
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
		}
		snap, changed := d.collect(g)
		if p.lists != nil {
			snap = snap.WithCollections()
		}
		g.automation.mu.Lock()
		computed, next := g.automation.document.Computed, g.automation.bindingEpoch
		if due := g.collectDraft(draft); !due.IsZero() {
			if timer == nil {
				timer = time.NewTimer(time.Until(due))
			} else {
				timer.Reset(time.Until(due))
			}
			interval = timer.C
		} else if timer != nil {
			timer.Stop()
			interval = nil
		}
		// Track completed initial observations, including rules waiting on HA.
		var ready uint64
		for i, state := range draft.rt.state {
			if state.initialized && draft.rt.programs[i].Entity != "" {
				ready |= 1 << i
			}
		}
		frame := object{}
		if first || swipeEpoch != g.automation.swipes.Epoch {
			swipeEpoch = g.automation.swipes.Epoch
			frame["gestures"] = g.automation.swipes.view()
		}
		if first || initialized != ready || epoch != next || !maps.Equal(session, draft.rt.values) {
			initialized = ready
			session = maps.Clone(draft.rt.values)
			var ids []string
			for i, p := range draft.rt.programs {
				if ready&(1<<i) != 0 {
					ids = append(ids, p.ID)
				}
			}
			frame["session"] = object{"values": session, "initial": ids, "epoch": next}
		}
		page := draft.page
		actionError := draft.lastError
		draft.lastError = ""
		toast := draft.toastUpdate
		draft.toastUpdate = nil
		cmds := draft.animation
		draft.animation = nil
		watchClock := slices.Contains(draft.rt.watched, panelDateTimeEntity)
		disabled := draft.disabled
		draft.disabled = nil
		g.automation.mu.Unlock()
		if engine == nil || epoch != next {
			var err error
			engine, err = p.compileDisplay(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, computed)
			if err != nil {
				send(object{"error": err.Error()})
				return
			}
			epoch = next
			changed = []string{"*"}
		}
		updates := map[string]value{}
		resolved := map[string]value{}
		for id, off := range disabled {
			resolved[id+"/action_disabled"] = value{Value: off}
		}
		var open string
		closed := map[string]bool{}
		if due := engine.NextRefresh(); len(changed) > 0 || (!due.IsZero() && !due.After(time.Now())) {
			for _, res := range engine.Evaluate(snap, changed...) {
				a := p.EditorBindings[res.ID-1].Target
				id := a.Widget
				v := value{res.Value, res.Error}
				if a.Property != "visible" {
					resolved[previewAddress(a)] = v
					continue
				}
				if old, ok := seen[id]; p.Actions[id].GlobalPopup && (!ok || old.Value != v.Value) {
					if v.Value == true {
						if p.Scene.Handles[id] > p.Scene.Handles[open] {
							open = id
						}
					} else {
						closed[id] = true
					}
				}
				seen[id] = v
			}
			p.aliases.publish(engine)
			if rev := p.lists.captureDisplay(snap, changed, first, engine); rev != 0 {
				frame["listRevision"] = rev
			}
		}
		g.automation.mu.Lock()
		if !first || draft.seed.Popup == nil {
			if open != "" {
				draft.popup = open
			} else if closed[draft.popup] {
				draft.popup = ""
			}
		}
		popup := draft.popup
		g.automation.mu.Unlock()
		for id, widget := range p.Actions {
			if widget.Role != "" {
				if _, ok := seen[id]; !ok {
					seen[id] = value{Value: true}
				}
			}
		}
		for id, v := range seen {
			role := p.Actions[id].Role
			if p.Actions[id].GlobalPopup {
				v.Value = id == popup
			}
			if (role == "page" && id != page) || (role == "popup" && id != popup) {
				v.Value = false
			}
			if prev, ok := last[id]; !ok || prev != v {
				updates[id] = v
				last[id] = v
			}
		}
		if toast != nil {
			frame["toast"] = toast
		}
		if actionError != "" {
			frame["actionError"] = actionError
		}
		if first || lastTheme != snap.Theme["name"] {
			lastTheme = snap.Theme["name"]
			frame["theme"] = lastTheme
		}
		if len(cmds) > 0 {
			frame["animation"] = cmds
		}
		if len(resolved) > 0 {
			frame["resolved"] = resolved
		}
		if first {
			frame["resources"] = p.Scene.Resources
		}
		if first || lastPage != page || lastPopup != popup {
			frame["page"], frame["popup"] = page, popup
			lastPage, lastPopup = page, popup
		}
		if first {
			frame["draft"] = draft.id
			frame["interactions"] = interactionTable(p.Actions)
			frame["nodes"] = nodes
			if p.Styles != nil && p.Styles.PreviewCSS != "" {
				frame["sheet"] = p.Styles.PreviewCSS
			}
		}
		if first || len(updates) > 0 {
			frame["visible"] = updates
		}
		if first || !maps.Equal(css, snap.CSS) {
			css = snap.CSS
			frame["variables"] = css
		}
		clock.bindings(engine, snap, watchClock)
		if len(frame) > 0 && !send(frame) {
			return
		}
		first = false
	}
}
