package main

import (
	"strings"

	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
)

// Values and limits travel together so that older drafts and new clients
// never have to guess which compiler budget is in effect.
type draftCapacity struct {
	Usage   map[string][2]int            `json:"usage"`
	Widgets map[string]scene.RouteCounts `json:"widgets"`
}

func capacityReport(s *scene.Stats) *draftCapacity {
	keys, text, maxKeys, maxText := s.MatrixUsage()
	usage := map[string][2]int{
		"dynamic":    {s.Dynamic, scene.MaxDynamicRoutes},
		"static":     {s.Static, scene.MaxStaticRoutes},
		"nodes":      {s.Nodes - s.Reserved, scene.MaxSceneNodes},
		"bytes":      {s.Bytes, scene.MaxSceneBytes},
		"keys":       {keys, maxKeys},
		"matrixText": {text, maxText},
	}
	if instances, bytes, vertices := s.ModelUsage(); instances > 0 {
		usage["models"] = [2]int{instances, scene.MaxModelInstances}
		usage["modelBytes"] = [2]int{bytes, scene.MaxModelBytes}
		usage["modelVertices"] = [2]int{vertices, scene.MaxModelVertices}
	}
	// Internal nodes use an ID suffix reserved by the layout compiler.
	for id, c := range s.Widgets {
		if host, _, ok := strings.Cut(id, ":"); ok {
			a := s.Widgets[host]
			s.Widgets[host] = scene.RouteCounts{Dynamic: a.Dynamic + c.Dynamic, Static: a.Static + c.Static}
			delete(s.Widgets, id)
		}
	}
	return &draftCapacity{usage, s.Widgets}
}

func (c *draftCapacity) styles(p *csslv.Program) {
	c.Usage["css"] = [2]int{p.SlotCount(), csslv.MaxStyleSlots}
}

func (c *draftCapacity) delta(prev *draftCapacity) any {
	if prev == nil {
		return c
	}
	patch := map[string]any{}
	for id, v := range c.Widgets {
		if old, ok := prev.Widgets[id]; !ok || old != v {
			patch[id] = v
		}
	}
	for id := range prev.Widgets {
		if _, ok := c.Widgets[id]; !ok {
			patch[id] = nil
		}
	}
	return object{"usage": c.Usage, "patch": patch}
}
