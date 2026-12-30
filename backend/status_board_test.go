package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
)

// The hardware fixture is compiled only into the integration test binary.
// It subscribes read-only to the installed gateway and never opens hardware.
func statusFixture() project {
	var defs []binding.Definition
	add := func(id uint32, widget, prop string, x binding.Source) {
		defs = append(defs, binding.Definition{ID: id, Target: binding.Anchor{Page: "status", Widget: widget, Property: prop}, Source: x})
	}
	for i := range 64 {
		if i == 30 || i == 31 {
			continue
		}
		x := binding.Source{Mode: "entity", Type: "int", Entity: fmt.Sprintf("panel.sample_%d", i), Fallback: 0}
		switch i % 4 {
		case 0:
		case 1:
			x.Path = "entity.attributes.level"
		case 2:
			x.Mode = "template"
			x.Source = "[[[ return Math.floor((entity.state + computed.thermal) % 1000); ]]]"
		case 3:
			x.Mode = "template"
			x.Variables = map[string]any{"sensor": "panel.cpu_usage", "factor": i + 1}
			x.Source = "[[[ const n=helpers.number(states[variables.sensor]?.state); return Math.floor((entity.attributes.level + n * variables.factor) % 1000); ]]]"
		}
		add(uint32(i+101), fmt.Sprintf("metric%d", i), "value", x)
	}
	add(201, "summary", "text", binding.Source{Mode: "template", Type: "string", Source: "[[[ return 'LIVE  /  CPU ' + helpers.number(states['panel.cpu_usage']?.state).toFixed(1) + '%   /   ' + computed.thermal.toFixed(1) + ' C'; ]]]", Fallback: "OFFLINE"})
	add(202, "summary", "text_color", binding.Source{Mode: "template", Type: "color", Source: "[[[ return states['panel.sample_0'].state > 500 ? '#64D2FF' : '#30D158'; ]]]", Fallback: "#FFFFFF"})
	p := emptyProject()
	var raw object
	json.Unmarshal(p.Layout, &raw)
	raw["bindings"] = defs
	p.Revision = 1
	p.Layout, _ = json.Marshal(raw)
	return p
}

func statusVariables() []binding.Computed {
	return []binding.Computed{{ID: "thermal", Source: binding.Source{Mode: "template", Type: "float", Source: "[[[return helpers.number(states['panel.cpu_temperature']?.state);]]]"}}}
}
func TestStatusBoard(t *testing.T) {
	if os.Getenv("HMI_STATUS_BOARD") != "1" {
		t.Skip("manual DSI fixture")
	}
	key, err := os.ReadFile("/var/lib/rock3c-lvgl-hmi/display-key")
	if err != nil {
		t.Fatal(err)
	}
	g := &gateway{project: statusFixture(), displayKey: strings.TrimSpace(string(key)), system: map[string]entity{}, deltaListeners: map[chan struct{}]*haDelta{}, backlightPrefs: defaultBacklightSettings("")}
	g.automation.document.Computed = statusVariables()
	mode := os.Getenv("HMI_VIS_CASE")
	if dir := os.Getenv("HMI_SCENE_DIR"); dir != "" {
		g.data = t.TempDir()
		g.project = emptyProject()
		saveTestScene(t, g, dir, os.Getenv("HMI_LAYERS"))
		if sock := os.Getenv("HMI_ACTION_SOCKET"); sock != "" {
			setupActionBoard(t, g, sock)
		}
		if mode != "" {
			visibilityFixture(t, g, mode)
		}
	}
	if err := validateBindings(g.project); err != nil {
		t.Fatal(err)
	}
	request := func(method, path string) *http.Response {
		req, _ := http.NewRequest(method, "http://127.0.0.1:8765"+path, nil)
		req.Header.Set("X-HMI-Display-Key", g.displayKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("gateway request failed %v", err)
		}
		return resp
	}
	live := request("GET", "/api/live?mode=delta")
	defer live.Body.Close()
	type delta struct {
		Full     bool
		Entities map[string]entity
		Removed  []string `json:"removed_entities"`
	}
	feed := make(chan delta, 16)
	go func() {
		defer close(feed)
		sc := bufio.NewScanner(live.Body)
		sc.Buffer(make([]byte, 65536), 16<<20)
		for sc.Scan() {
			if raw, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var d delta
				if json.Unmarshal([]byte(raw), &d) != nil {
					return
				}
				feed <- d
			}
		}
	}()
	ids := []string{cpuTemperatureEntity, cpuUsageEntity, memoryUsedEntity, gpuTemperatureEntity, diskUsedEntity}
	rng := rand.New(rand.NewPCG(2026, 1214))
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var visTick <-chan time.Time
	var epoch time.Time
	lastStage := -1
	if mode != "" {
		v := time.NewTicker(50 * time.Millisecond)
		defer v.Stop()
		visTick = v.C
	}
	var ticks, events int
	var levels [64]int
	for {
		select {
		case now := <-visTick:
			if epoch.IsZero() {
				continue
			}
			g.mu.Lock()
			stage := visSource(g, mode, now.Sub(epoch))
			if stage != lastStage {
				traceStage(stage)
				lastStage = stage
			}
			g.notify()
			g.mu.Unlock()
		case d, ok := <-feed:
			if !ok {
				t.Fatal("SSE closed")
			}
			events++
			g.mu.Lock()
			for _, id := range ids {
				if d.Full {
					delete(g.system, id)
				}
				if v, ok := d.Entities[id]; ok {
					g.system[id] = v
				}
			}
			for _, id := range d.Removed {
				delete(g.system, id)
			}
			g.notify()
			g.mu.Unlock()
		case <-tick.C:
			if events == 0 {
				continue
			}
			g.mu.Lock()
			for i := range levels {
				src := g.system[ids[i%len(ids)]]
				var value float64
				fmt.Sscan(fmt.Sprint(src.State), &value)
				levels[i] = (levels[i] + int(value) + rng.IntN(51) + i + 1) % 1000
				g.system[fmt.Sprintf("panel.sample_%d", i)] = entity{levels[i], object{"level": (levels[i]*7 + int(value)) % 1000}}
			}
			ticks++
			if ticks == 1 && mode != "" {
				epoch = time.Now()
				visSource(g, mode, 0)
			}
			if ticks == 1 || ticks%50 == 0 {
				fmt.Printf("SOURCE ticks=%d events=%d cpu=%v temp=%v memory=%v gpu=%v disk=%v\n", ticks, events, g.system[ids[1]].State, g.system[ids[0]].State, g.system[ids[2]].State, g.system[ids[3]].State, g.system[ids[4]].State)
			}
			g.notify()
			g.mu.Unlock()
			if ticks == 1 {
				mux := http.NewServeMux()
				mux.HandleFunc("GET /api/panel/bindings", g.bindingStream)
				go func() { fmt.Println(http.ListenAndServe("127.0.0.1:18765", mux)) }()
			}
			if ticks == 1 || ticks%50 == 0 {
				request("POST", "/api/display/touch").Body.Close()
			}
		}
	}
}
