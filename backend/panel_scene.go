package main

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/binding"
)

// The shipped P5 fixture owns just these slots. Editor definitions override
// individual defaults; an empty installation still has a complete first frame.
func statusBindings(user []binding.Definition) []binding.Definition {
	replacements := map[binding.Anchor]binding.Definition{}
	used := map[uint32]bool{}
	for _, d := range user {
		key := d.Target
		if key.Part == "main" {
			key.Part = ""
		}
		if key.State == "default" {
			key.State = ""
		}
		replacements[key] = d
		used[d.ID] = true
	}
	var out []binding.Definition
	id := uint32(1)
	add := func(widget, prop string, src binding.Source) {
		a := binding.Anchor{Page: "status", Widget: widget, Property: prop}
		if d, ok := replacements[a]; ok {
			out = append(out, d)
			return
		}
		for used[id] {
			id++
		}
		out = append(out, binding.Definition{ID: id, Target: a, Source: src})
		id++
	}
	ids := []string{cpuTemperatureEntity, cpuUsageEntity, memoryUsedEntity, gpuTemperatureEntity, diskUsedEntity}
	for i := range 64 {
		if i == 30 || i == 31 {
			continue
		}
		add(fmt.Sprintf("metric%d", i), "value", binding.Source{
			Mode: "template", Type: "int", Entity: ids[i%len(ids)], Fallback: 0,
			Variables: map[string]any{"index": i},
			Source:    "[[[ return Math.floor(Math.abs(helpers.number(entity?.state)*10 + variables.index*53)) % 1000; ]]]",
		})
	}
	add("summary", "text", binding.Source{Mode: "template", Type: "string", Fallback: "LIVE", Source: "[[[ return 'LIVE  /  CPU ' + helpers.number(states['panel.cpu_usage']?.state).toFixed(1) + '%   /   ' + helpers.number(states['panel.cpu_temperature']?.state).toFixed(1) + ' C'; ]]]"})
	add("summary", "text_color", binding.Source{Mode: "static", Type: "color", Value: "#64D2FF"})
	return out
}
