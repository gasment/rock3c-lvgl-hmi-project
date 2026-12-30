//go:build js && wasm

package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
	"syscall/js"
	"time"
)

type object = map[string]any
type editSession struct {
	doc             editor.Document
	lower           editor.Draft
	styles          csslv.DraftStyles
	engine          binding.DraftEngine
	last            *editFrame
	validation      map[string]*validatedWidget
	capacity        *draftCapacity
	validatedAssets map[string]scene.Asset
	version         uint64
	defs            []binding.Definition
	program         *csslv.Program
	warning         string
}
type request struct {
	editRequest
	Op, Theme, Source, Entity string
	Effects                   bool
	Variables, Trigger        object
	States                    map[string]*binding.Entity
	Overrides                 map[string]string
	Assets                    map[string]scene.Asset
	Computed                  []binding.Computed
}
type preview struct {
	defs    []binding.Definition
	program *csslv.Program
	engine  *binding.Engine
	snap    binding.Snapshot
}

var edit editSession
var live preview
var states = map[string]binding.Entity{}

func masks(id string, r editor.Result) map[string]scene.Interaction {
	c := r.Actions[id]
	mask := func(c object, button bool) (int, int) {
		m, h := 0, 500
		if c["tap_action"] != nil {
			m |= 1
		}
		if c["hold_action"] != nil {
			m |= 2
		}
		if button && c["value_changed_action"] != nil {
			m |= 4
		}
		if v, ok := c["hold_trigger_time"].(int); ok {
			h = v
		}
		return m, h
	}
	m, h := mask(c, false)
	if len(r.ButtonActions[id]) > 0 {
		m = 0
	}
	if c["action_role"] == "page" {
		m |= 4
	}
	if c["action_role"] == "popup" {
		m |= 8
	}
	act := scene.Interaction{Mask: m, HoldMS: h}
	for _, b := range r.ButtonActions[id] {
		if a, d := mask(b.Config, true); a != 0 {
			act.Buttons = append(act.Buttons, scene.ButtonInteraction{ID: b.Item, Mask: a, HoldMS: d})
		}
	}
	if m == 0 && len(act.Buttons) == 0 {
		return nil
	}
	return map[string]scene.Interaction{id: act}
}
func (q *request) snapshot(p *csslv.Program) binding.Snapshot {
	t := q.Theme
	if t == "" {
		if states["panel.theme_current"].State == "dark" {
			t = "dark"
		} else {
			t = "light"
		}
	}
	globals := map[string]string{"--group-theme": t}
	maps.Copy(globals, q.Overrides)
	if q.Theme != "" {
		globals["--group-theme"] = t
	}
	snap := binding.Snapshot{States: states, Theme: object{"name": t}, CSS: p.Variables(globals)}
	if q.Theme != "" {
		snap.States = maps.Clone(states)
		e := snap.States["panel.theme_current"]
		e.ID = "panel.theme_current"
		e.Available = true
		e.State = t
		snap.States[e.ID] = e
	}
	return snap
}
func resolve(vals []binding.Result, defs []binding.Definition) (map[string]binding.Result, map[string]binding.Result) {
	vis, res := map[string]binding.Result{}, map[string]binding.Result{}
	for _, v := range vals {
		a := defs[v.ID-1].Target
		v.Dependencies = nil
		if a.Property == "visible" {
			vis[a.Widget] = v
		} else {
			res[previewAddress(a)] = v
		}
	}
	return vis, res
}
func due(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return max(1, time.Until(t).Milliseconds()+1)
}
func handle(q request) (object, error) {
	switch q.Op {
	case "catalog":
		return object{"catalog": editor.Catalog()}, nil
	case "stop":
		live = preview{}
		return object{}, nil
	case "eval":
		return evaluate(q)
	}
	var changed []string
	if q.States != nil {
		if q.Op == "init" {
			states = map[string]binding.Entity{}
		} else {
			states = maps.Clone(states)
		}
		for k, v := range q.States {
			_, ok := states[k]
			if (v != nil) != ok {
				changed = append(changed, "@keys")
			}
			if v == nil {
				delete(states, k)
			} else {
				v.ID = k
				states[k] = *v
			}
			changed = append(changed, k)
		}
	}
	if q.Op == "init" || q.Op == "states" {
		return object{}, nil
	}
	if q.Op == "refresh" {
		if live.engine == nil {
			return nil, fmt.Errorf("预览已关闭")
		}
		snap := q.snapshot(live.program)
		update := object{}
		if !reflect.DeepEqual(snap.Theme, live.snap.Theme) {
			changed = append(changed, "@theme", "panel.theme_current")
			update["theme"] = snap.Theme["name"]
		}
		if !maps.Equal(snap.CSS, live.snap.CSS) {
			for k, v := range snap.CSS {
				if old, ok := live.snap.CSS[k]; !ok || old != v {
					changed = append(changed, "css:"+k)
				}
			}
			for k := range live.snap.CSS {
				if _, ok := snap.CSS[k]; !ok {
					changed = append(changed, "css:"+k)
				}
			}
			update["variables"] = snap.CSS
		}
		live.snap = snap
		vis, res := resolve(live.engine.Evaluate(snap, changed...), live.defs)
		if len(vis) > 0 {
			update["visible"] = vis
		}
		if len(res) > 0 {
			update["resolved"] = res
		}
		return object{"frame": update, "due": due(live.engine.NextRefresh()), "needs": live.engine.OfflineDependencies()}, nil
	}
	s := &edit
	if q.Op == "check" {
		s = &editSession{}
	}
	if len(q.Layout) == 0 && (q.Base != s.version || s.last == nil) {
		return object{"conflict": true}, nil
	}
	// A clock tick or state delta does not change the scene. Reuse the
	// last successful draft unless the theme or the asset table changed.
	if q.Op == "edit" && len(q.Layout) == 0 && len(q.Edits) == 0 && s.program != nil &&
		reflect.DeepEqual(q.Assets, s.last.Resources) {
		snap := q.snapshot(s.program)
		if maps.Equal(s.last.Variables, snap.CSS) {
			values, err := s.engine.Evaluate(s.defs, q.Computed, snap)
			if err != nil {
				return nil, err
			}
			frame := *s.last
			frame.Visible, frame.Resolved = resolve(values, s.defs)
			patch := frame.diff(s.last)
			s.version++
			s.last = &frame
			return object{"version": s.version, "frame": patch, "due": due(s.engine.NextRefresh()), "warning": s.warning, "needs": s.engine.OfflineDependencies()}, nil
		}
	}
	doc, err := s.patch(q.editRequest)
	if err != nil {
		return nil, err
	}
	r, err := s.lower.Lower(doc)
	if err != nil {
		return nil, err
	}
	globals := q.snapshot(nil).CSS
	p, err := s.styles.Compile(cssNodes(r.Nodes), s.lower.Sheet, s.lower.GridResolved, s.lower.Templates, globals)
	if err != nil {
		return nil, err
	}
	filterResourceSlots(p, r.Bindings)
	if q.Assets == nil {
		q.Assets = s.validatedAssets
	}
	var warning string
	if err = s.validate(r, p, q.Assets); err != nil {
		// Missing local files must not prevent repairing a project.
		if q.Op == "check" && q.Effects {
			return nil, err
		}
		warning = err.Error()
		s.capacity = nil
	}
	defs := previewDefinitions(r.Bindings, p)
	snap := q.snapshot(p)
	var vals []binding.Result
	var next time.Time
	out := object{}
	nodes := r.Nodes
	if q.Op == "preview" {
		e, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: defs}, q.Computed)
		if err != nil {
			return nil, err
		}
		live = preview{defs, p, e, snap}
		vals = e.Evaluate(snap)
		out["needs"] = e.OfflineDependencies()
		next = e.NextRefresh()
		out["bindings"] = object{"actions": r.Actions, "buttonActions": r.ButtonActions, "toast": r.Toast}
	} else {
		vals, err = s.engine.Evaluate(defs, q.Computed, snap)
		if err != nil {
			return nil, err
		}
		next = s.engine.NextRefresh()
		out["needs"] = s.engine.OfflineDependencies()
		if n := len(nodes); n > 0 && nodes[n-1].Type == "toast" {
			nodes = nodes[:n-1]
		}
	}
	vis, res := resolve(vals, defs)
	frame := &editFrame{Capacity: s.capacity, Nodes: nodes, Resolved: res, Visible: vis, Variables: snap.CSS, Resources: q.Assets, Sheet: p.PreviewCSS}
	out["frame"] = frame
	if q.Op == "edit" {
		if len(q.Layout) == 0 && s.last != nil {
			out["frame"] = frame.diff(s.last)
		}
		s.version++
		s.doc, s.last = doc, frame
		s.defs, s.program, s.warning = defs, p, warning
		out["version"] = s.version
	}
	out["theme"], out["due"], out["warning"] = snap.Theme["name"], due(next), warning
	return out, nil
}
func invoke(_ js.Value, args []js.Value) (reply any) {
	defer func() {
		if err := recover(); err != nil {
			b, _ := json.Marshal(object{"error": fmt.Sprint(err)})
			reply = string(b)
		}
	}()
	var q request
	if err := json.Unmarshal([]byte(args[0].String()), &q); err != nil {
		panic(err)
	}
	result, err := handle(q)
	if err != nil {
		panic(err)
	}
	b, err := json.Marshal(result)
	if err != nil {
		panic(err)
	}
	return string(b)
}
func main() { js.Global().Set("offlineCore", js.FuncOf(invoke)); select {} }
