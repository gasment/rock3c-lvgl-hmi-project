package main

import (
	"hash/maphash"
	"maps"
	"strings"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
)

// The gateway mutex protects publication. A running VM may retain its view
// across HA changes or delays. Never edit a published partition in place.
const actionParts = 64

var actionSeed = maphash.MakeSeed()

func actionPart(id string) uint64 { return maphash.String(actionSeed, id) % actionParts }

type actionRegistry struct {
	parts [actionParts]map[string]binding.Entity
	size  int
}

type actionCache struct {
	remote *actionRegistry
	dirty  map[string]struct{}
	// Only entities lacking source timestamps need observation history.
	observed map[string]binding.Entity
}

func (c *actionCache) resetRemote() {
	c.remote = nil
	c.dirty = nil
	c.observed = nil
}

func (c *actionCache) invalidate(id string) {
	if c.remote == nil {
		return
	}
	if c.dirty == nil {
		c.dirty = make(map[string]struct{})
	}
	c.dirty[id] = struct{}{}
	// Bound retained deletions even if there are no more dynamic readers.
	if len(c.dirty) > 1024 {
		c.remote = nil
		c.dirty = nil
	}
}

func (c *actionCache) entity(id string, e entity, stamp entityTimes, now string) binding.Entity {
	v := observedEntity(id, e, stamp, c.observed[id], now)
	if stamp.Changed == "" || stamp.Updated == "" {
		if c.observed == nil {
			c.observed = make(map[string]binding.Entity)
		}
		c.observed[id] = v
	}
	return v
}

func (g *gateway) actionRemoteLocked(now string) *actionRegistry {
	c := &g.actionCache
	if c.remote == nil || len(c.dirty) == 0 && c.remote.size != len(g.remote) {
		v := &actionRegistry{size: len(g.remote)}
		for id, e := range g.remote {
			i := actionPart(id)
			if v.parts[i] == nil {
				v.parts[i] = make(map[string]binding.Entity)
			}
			v.parts[i][id] = c.entity(id, e, g.haTimes[id], now)
		}
		c.remote = v
	} else if len(c.dirty) > 0 {
		v := *c.remote
		var copied [actionParts]bool
		for id := range c.dirty {
			i := actionPart(id)
			if !copied[i] {
				v.parts[i] = maps.Clone(v.parts[i])
				copied[i] = true
			}
			if e, ok := g.remote[id]; ok {
				if v.parts[i] == nil {
					v.parts[i] = make(map[string]binding.Entity)
				}
				v.parts[i][id] = c.entity(id, e, g.haTimes[id], now)
			} else {
				delete(v.parts[i], id)
			}
		}
		v.size = len(g.remote)
		c.remote = &v
		clear(c.dirty)
	}
	return c.remote
}

func lookupActionEntity(local map[string]binding.Entity, remote *actionRegistry, id string) (binding.Entity, bool) {
	v, ok := local[id]
	if !ok && remote != nil {
		v, ok = remote.parts[actionPart(id)][id]
	}
	return v, ok
}
func (o *actionObservation) entity(id string) binding.Entity {
	v, _ := lookupActionEntity(o.snapshot.States, o.remote, id)
	return v
}
func (o *actionObservation) count() int {
	n := len(o.snapshot.States)
	if o.remote != nil {
		n += o.remote.size
		for id := range o.snapshot.States {
			if _, ok := o.remote.parts[actionPart(id)][id]; ok {
				n--
			}
		}
	}
	return n
}

// Observe CSS, theme, local overrides and HA in one consistent step. The
// preview and the panel share immutable HA values, never their CSS or theme.
func (x *actionExecution) observe(r actionReads) *actionObservation {
	o := &actionObservation{}
	if !r.js && !r.usesCSS && len(r.ids) == 0 {
		return o
	}
	g := x.g
	g.automation.mu.Lock()
	g.mu.Lock()
	project := g.project
	theme := g.resolvedTheme
	if d := x.rt.draft; d != nil {
		project = d.project
		if d.theme != "" {
			theme = d.theme
		}
	}
	o.styles = project.Styles
	o.theme = theme
	if r.js {
		o.snapshot.Theme = map[string]any{"name": theme}
	}
	if r.usesCSS || r.all {
		o.overrides = map[string]string{}
		maps.Copy(o.overrides, g.cssVariables.Values)
		maps.Copy(o.overrides, g.automationValues)
		maps.Copy(o.overrides, x.rt.values)
	}
	if r.all || len(r.ids) > 0 || r.alias && x.p.Entity != "" {
		g.actionEntitiesLocked(o, r, x.p.Entity)
	}
	g.mu.Unlock()
	g.automation.mu.Unlock()
	if o.overrides != nil {
		o.snapshot.CSS = o.styles.Variables(o.overrides)
	}
	return o
}

func (g *gateway) actionEntitiesLocked(o *actionObservation, r actionReads, alias string) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var local map[string]entity
	// Synthetic panel entities are generated on demand (including runtime).
	load := func(id string) {
		if id == "" {
			return
		}
		if _, ok := o.snapshot.States[id]; ok {
			return
		}
		if !r.all && strings.HasPrefix(id, "panel.") {
			if local == nil {
				local = make(map[string]entity)
			}
			g.addPanelEntitiesLocked(local, id)
		}
		e, ok := local[id]
		if !ok && !r.all {
			e, ok = g.publishedLocalLocked(id)
		}
		if ok {
			v := g.localBindingLocked(id, e)
			if id == themeCurrentEntity {
				v.State = o.theme
			}
			o.snapshot.States[id] = v
		} else if e, ok := g.remote[id]; ok {
			o.snapshot.States[id] = g.actionCache.entity(id, e, g.haTimes[id], now)
		}
	}
	if r.all {
		o.remote = g.actionRemoteLocked(now)
		local = g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
		o.snapshot.States = make(map[string]binding.Entity, len(local))
		for id := range local {
			load(id)
		}
	} else {
		o.snapshot.States = make(map[string]binding.Entity, len(r.ids)+1)
		for _, id := range r.ids {
			load(id)
		}
		if r.alias {
			load(alias)
		}
	}
}
