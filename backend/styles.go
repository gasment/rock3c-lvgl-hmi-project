package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"rock3c_lvgl_hmi/backend/scene"
	"slices"
	"strconv"
)

// Published maps are immutable. Automation overrides persistent device
// variables, which override the layout's :root defaults.
func (g *gateway) styleVariablesLocked(p project, overlay ...map[string]string) map[string]string {
	return p.Styles.Variables(append([]map[string]string{g.cssVariables.Values, g.automationValues}, overlay...)...)
}
func blankWorkspace() project                              { return project{Layout: json.RawMessage(editor.Empty)} }
func widgetCatalog(w http.ResponseWriter, _ *http.Request) { jsonResponse(w, 200, editor.Catalog()) }
func isEditor(raw json.RawMessage) bool {
	var v struct{ Version int }
	return json.Unmarshal(raw, &v) == nil && v.Version == 4
}
func (g *gateway) compileStyles(p *project) error {
	return g.compileScene(p, nil)
}

// Pass the same lowered nodes to the preview and the native compiler.
func (g *gateway) compileScene(p *project, preview *[]scene.Node) error {
	var assets map[string]scene.Asset
	if p == &g.project && p.Scene != nil {
		assets = p.Scene.Resources
		g.restoreSVGAnimations(assets)
	}
	p.Scene = nil
	p.toast = nil
	p.EditorBindings = nil
	p.Actions = nil
	p.swipeNodes = nil
	p.lists = nil
	p.aliases = nil
	raw := p.Layout
	var e error
	if isEditor(raw) {
		result, err := editor.LowerRuntime(raw)
		if err != nil {
			return err
		}
		if preview != nil {
			*preview = result.Nodes
		}
		p.swipeNodes = indexSwipeNodes(result.Nodes)
		p.toast = result.Toast
		p.EditorBindings = result.Bindings
		p.aliases = newWidgetAliases(result.Nodes, result.Actions, result.ButtonActions)
		if assets == nil {
			assets, err = g.importResources(result.Resources)
			if err != nil {
				return err
			}
		}
		for _, icon := range p.toast.Icons {
			if icon != "" && icon != "none" && assets[icon].Kind != "image" {
				return fmt.Errorf("Toast 图标 %s 需要已注册的图片 ID", icon)
			}
		}
		p.Actions, err = compileWidgetActions(result.Actions)
		if err != nil {
			return err
		}
		if err = compileButtonActions(p.Actions, result.ButtonActions); err != nil {
			return err
		}
		p.lists = newMatrixLists(result.ButtonActions)
		for id, w := range p.Actions {
			if w.Roller != nil && w.Roller.Dynamic {
				cfg := result.Actions[id]
				if p.lists == nil {
					p.lists = &matrixLists{sources: map[string]matrixSource{}}
				}
				p.lists.sources[id] = matrixSource{cfg["entity"].(string), cfg["items_path"].(string)}
			}
		}
		raw = result.Raw
	} else {
		raw, e = scene.Expand(p.Layout)
		if e != nil {
			return e
		}
		if len(raw) > maxBody {
			return fmt.Errorf("展开后布局超过上限")
		}
		p.Layout = raw
		if e = validateLayout(raw); e != nil {
			return e
		}
	}
	p.Styles = nil // Never trust client-supplied native instructions.
	g.mu.Lock()
	globals := g.styleVariablesLocked(*p)
	g.mu.Unlock()
	styles, err := csslv.Compile(raw, globals)
	if err != nil {
		return err
	}
	// Inline dynamic resources occupy the same anchor as a static CSS rule.
	// Emit just one binding for that property.
	filterResourceSlots(styles, p.EditorBindings)
	p.Styles = styles
	doc, err := layoutBindings(*p)
	if err != nil {
		return err
	}
	if _, err = p.compileDisplay(doc, nil); err != nil {
		return err
	}
	p.Scene, err = scene.CompileResources(raw, doc, interactionTable(p.Actions), assets)
	return err
}
func filterResourceSlots(styles *csslv.Program, defs []binding.Definition) {
	if styles == nil {
		return
	}
	resourceTargets := map[binding.Anchor]bool{}
	for _, d := range defs {
		if d.Target.Property == "font_resource" || d.Target.Property == "bg_resource" {
			resourceTargets[d.Target] = true
		}
	}
	if len(resourceTargets) > 0 {
		styles.Slots = slices.DeleteFunc(styles.Slots, func(s csslv.Slot) bool {
			return resourceTargets[binding.Anchor{Page: s.Page, Widget: s.Widget, Item: s.Item, Part: s.Part, Property: s.Property, State: s.State}]
		})
	}
}
func appendStyles(defs []binding.Definition, program *csslv.Program) []binding.Definition {
	defs = slices.Grow(defs, len(program.Slots))
	used := map[uint32]bool{}
	for _, d := range defs {
		used[d.ID] = true
	}
	id := uint32(1)
	for _, s := range program.Slots {
		src := binding.Source{Type: s.Type, Mode: "static", Value: s.Value}
		if s.Expr != "" {
			src.Fallback, src.Value = s.Value, nil
			src.Mode = "css"
			src.Source = s.Expr
			src.Path = s.Codec
			if spec := s.Dynamic; spec != nil {
				src.Style = spec
				if spec.Name != "" {
					src.Mode, src.Entity, src.Source = "template", spec.Entity, spec.Body
				}
			}
		}
		dst := binding.Anchor{Page: s.Page, Widget: s.Widget, Item: s.Item, Part: s.Part, State: s.State, Property: s.Property}
		count := 1
		if src.Style != nil && src.Style.RowPath != "" {
			count = min(64, src.Style.RowCount)
		}
		for i := 0; i < count; i++ {
			for used[id] {
				id++
			}
			if src.Style != nil && src.Style.RowPath != "" {
				dst.Item = strconv.Itoa(i)
				src.Row = &binding.RowBinding{Path: src.Style.RowPath, Index: i}
			}
			defs = append(defs, binding.Definition{ID: id, Target: dst, Source: src})
			id++
		}
	}
	return defs
}
func (g *gateway) previewStyles(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Editor-Draft") == "1" && r.URL.Query().Get("live") == "" {
		g.previewEdit(w, r)
		return
	}
	var request struct {
		project
		Resume previewResume `json:"resume"`
	}
	if !decodeLimited(w, r, &request, 3*maxBody) {
		return
	}
	p := request.project
	if err := validateLayout(p.Layout); err != nil {
		failure(w, 400, err)
		return
	}
	var nodes []scene.Node
	if err := g.compileScene(&p, &nodes); err != nil {
		failure(w, 400, err)
		return
	}
	if nodes != nil {
		// Use the same compiled CSS slots as the native subscription. Resource
		// updates must not replace visibility updates for the same widget.
		p.EditorBindings = previewDefinitions(p.EditorBindings, p.Styles)
		if r.URL.Query().Get("live") == "1" {
			g.livePreview(w, r, p, nodes, request.Resume)
			return
		}
		g.bindingPreview.mu.Lock()
		snap := g.bindingSnapshot()
		g.bindingPreview.mu.Unlock()
		g.mu.Lock()
		snap.CSS = g.styleVariablesLocked(p)
		g.mu.Unlock()
		g.automation.mu.Lock()
		computed := g.automation.document.Computed
		g.automation.mu.Unlock()
		engine, e := p.compileDisplay(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, computed)
		if e != nil {
			failure(w, 400, e)
			return
		}
		visible := map[string]any{}
		resolved := map[string]any{}
		for _, r := range engine.Evaluate(snap) {
			a := p.EditorBindings[r.ID-1].Target
			if a.Property == "visible" {
				visible[a.Widget] = r
			} else {
				resolved[previewAddress(a)] = r
			}
		}
		if len(nodes) > 0 && nodes[len(nodes)-1].Type == "toast" {
			nodes = nodes[:len(nodes)-1]
		}
		response := object{"nodes": nodes, "visible": visible, "variables": snap.CSS, "resources": p.Scene.Resources, "resolved": resolved}
		capacity := capacityReport(p.Scene.Stats)
		capacity.styles(p.Styles)
		response["capacity"] = capacity
		if p.Styles != nil && p.Styles.PreviewCSS != "" {
			response["sheet"] = p.Styles.PreviewCSS
		}
		jsonResponse(w, 200, response)
		return
	}
	jsonResponse(w, 200, object{"lvgl_styles": p.Styles})
}

func previewAddress(a binding.Anchor) string {
	key := a.Widget + "/" + a.Property
	if (a.Part == "" || a.Part == "main") && (a.Property == "anim_image" || a.Property == "image_tint" || a.Property == "white_space" || a.Property == "text_overflow" || a.Property == "overflow_wrap") && a.State != "" && a.State != "default" {
		key += ":main:" + a.State
	}
	// Detached lists and other independently drawn parts must not overwrite
	// the host's font binding when they use the same resource property.
	partFont := a.Property == "font_resource" && a.Part != "" && a.Part != "main"
	if a.Part == "scrollbar" || matrixtext.IsText(a.Part) || a.Part == "container" || a.Part == "image" || a.Part == "line" || partFont {
		key += ":" + a.Part + ":" + a.State
	}
	if a.Item != "" {
		key += "/" + a.Item
	}
	return key
}
