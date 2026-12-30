package main

import (
	"maps"
	"net/http"
	"reflect"
	"sync"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
)

type entityTimes struct {
	Changed string `json:"last_changed"`
	Updated string `json:"last_updated"`
}

type previewState struct {
	mu       sync.Mutex
	previous map[string]binding.Entity
}

// The gateway supplies both timestamps for local entities. Only missing HA
// timestamps fall back to this consumer's observation history.
func observedEntity(id string, src entity, stamp entityTimes, old binding.Entity, now string) binding.Entity {
	same := (stamp.Changed == "" || stamp.Updated == "") && old.ID == id && reflect.DeepEqual(old.State, src.State)
	if stamp.Changed == "" {
		stamp.Changed = now
		if same {
			stamp.Changed = old.Changed
		}
	}
	if stamp.Updated == "" {
		stamp.Updated = now
		if same && reflect.DeepEqual(old.Attributes, map[string]any(src.Attributes)) {
			stamp.Updated = old.Updated
		}
	}
	available := src.State != nil && src.State != "unknown" && src.State != "unavailable"
	return binding.Entity{ID: id, State: src.State, Attributes: src.Attributes, Changed: stamp.Changed, Updated: stamp.Updated, Available: available}
}

func (g *gateway) localBindingLocked(id string, v entity) binding.Entity {
	return observedEntity(id, v, g.localTimesLocked(id, v), binding.Entity{}, "")
}

// Freeze local values and their timestamps together. HA comparisons and JS
// run outside the lock on immutable entity payloads.
func (g *gateway) bindingSnapshot() binding.Snapshot {
	g.mu.Lock()
	local := g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
	remote := maps.Clone(g.remote)
	times := maps.Clone(g.haTimes)
	states := make(map[string]binding.Entity, len(local)+len(remote))
	for id, v := range local {
		states[id] = g.localBindingLocked(id, v)
	}
	theme := local[themeCurrentEntity].State
	css := g.styleVariablesLocked(g.project)
	g.mu.Unlock()
	prev := g.bindingPreview.previous
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for id, v := range remote {
		if _, shadowed := local[id]; !shadowed {
			states[id] = observedEntity(id, v, times[id], prev[id], now)
		}
	}
	g.bindingPreview.previous = states
	return binding.Snapshot{States: states, Theme: map[string]any{"name": theme}, CSS: css}
}

// Preview is an administrator-only, bounded one-shot operation. It neither
// publishes a scene nor changes automation or device state.
func (g *gateway) previewBindings(w http.ResponseWriter, r *http.Request) {
	if !g.bindingPreview.mu.TryLock() {
		failure(w, 429, "预览正在执行")
		return
	}
	defer g.bindingPreview.mu.Unlock()
	var doc binding.Document
	if !decodeLimited(w, r, &doc, 256<<10) {
		return
	}
	if len(doc.Bindings) == 0 || len(doc.Bindings) > 64 {
		failure(w, 400, "每次预览允许 1 至 64 个绑定")
		return
	}
	g.automation.mu.Lock()
	public := g.automation.document.Computed
	g.automation.mu.Unlock()
	engine, err := binding.Compile(doc, public)
	if err != nil {
		failure(w, 400, err)
		return
	}
	results := engine.Evaluate(g.bindingSnapshot())
	jsonResponse(w, 200, object{"version": doc.Version, "revision": doc.Revision, "results": results, "computed_errors": engine.ComputedErrors()})
}
