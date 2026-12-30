package main

import (
	"fmt"
	"sync"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

// The display stream and the live preview each own a separate alias table.
// Only publish IDs, never entity snapshots, JS state, or draft overrides.
type widgetAlias struct {
	id        string
	variables map[string]any
}
type aliasKey struct{ widget, source string }
type widgetAliases struct {
	mu      sync.RWMutex
	widgets map[aliasKey]*widgetAlias
}

func newWidgetAliases(nodes []scene.Node, actions map[string]map[string]any, items map[string][]widget.ButtonAction) *widgetAliases {
	var a *widgetAliases
	register := func(id, src string, c map[string]any) {
		if !binding.IsDynamicEntity(src) {
			return
		}
		if a == nil {
			a = &widgetAliases{widgets: map[aliasKey]*widgetAlias{}}
		}
		key := aliasKey{id, src}
		if a.widgets[key] == nil {
			a.widgets[key] = &widgetAlias{variables: automationObject(c["variables"])}
		}
	}
	var visit func([]scene.Node)
	visit = func(nodes []scene.Node) {
		for _, n := range nodes {
			register(n.ID, n.Attrs["data-entity"], actions[n.ID])
			// Distinct item selectors belong to the same visible widget.
			// Include selectors used only by an action and no display binding.
			for _, item := range items[n.ID] {
				if src, _ := item.Config["entity"].(string); src != "" {
					register(n.ID, src, item.Config)
				}
			}
			visit(n.Children)
		}
	}
	visit(nodes)
	return a
}

func (p project) compileDisplay(doc binding.Document, computed []binding.Computed) (*binding.Engine, error) {
	e, err := binding.Compile(doc, computed)
	if err != nil || p.aliases == nil {
		return e, err
	}
	for key, a := range p.aliases.widgets {
		if err := e.AddEntity(key.widget, key.source, a.variables); err != nil {
			return nil, fmt.Errorf("%s · entity: %w", key.widget, err)
		}
	}
	return e, nil
}

func (a *widgetAliases) publish(e *binding.Engine) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for key, v := range a.widgets {
		v.id = e.SelectedEntity(key.widget, key.source)
	}
}

func (rt *automationRuntime) widgetProgram(p automationProgram) automationProgram {
	if !binding.IsDynamicEntity(p.Entity) {
		return p
	}
	var a *widgetAliases
	if rt.draft != nil {
		a = rt.draft.project.aliases
	} else if rt.panel != nil {
		a = rt.panel.project.aliases
	}
	key := aliasKey{p.ID, p.Entity}
	p.Entity = ""
	if a != nil {
		a.mu.RLock()
		if v := a.widgets[key]; v != nil {
			p.Entity = v.id
		}
		a.mu.RUnlock()
	}
	return p
}
