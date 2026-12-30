package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
	"strings"
	"testing"
	"time"
)

func TestBackdropThemeFrames(t *testing.T) {
	engine, err := binding.Compile(binding.Document{Version: binding.Version}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := streamPlan{engine: engine, scene: &scene.Program{}}
	for i, key := range []string{"*", "@theme", "css:--group-theme", "css:--group-palette", "css:--clock", "panel.runtime"} {
		f := p.frame(binding.Snapshot{}, []string{key})
		if (f != nil && f.RefreshBackdrop) != (i < 4) {
			t.Fatalf("%s: %+v", key, f)
		}
	}
}
func TestBindingTimes(t *testing.T) {
	a := observedEntity("panel.x", entity{1, object{"v": 0}}, entityTimes{}, binding.Entity{}, "a")
	b := observedEntity("panel.x", entity{1, object{"v": 1}}, entityTimes{}, a, "b")
	c := observedEntity("panel.x", entity{"unavailable", nil}, entityTimes{}, b, "c")
	if !a.Available || b.Changed != "a" || b.Updated != "b" || c.Changed != "c" || c.Available {
		t.Fatal(a, b, c)
	}
}
func TestBindingPreview(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	g.sessions["preview"] = time.Now().Add(time.Minute)
	g.mu.Unlock()
	var ha haState
	if err := json.Unmarshal([]byte(`{"entity_id":"sensor.test","state":"42","last_updated":"updated","last_changed":"changed"}`), &ha); err != nil {
		t.Fatal(err)
	}
	g.setHAStates("online", []haState{ha})
	routes := g.routes()
	call := func(method, path, data string, auth bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: "preview"})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const path = "/api/bindings/preview"
	const draft = `{"version":1,"revision":7,"bindings":[{"id":1,"target":{"page":"home","widget":"a","property":"text"},"mode":"template","type":"string","entity":"sensor.test","source":"[[[return [entity.entity_id,entity.last_changed,entity.last_updated,entity.available,computed.power].join('/');]]]"}]}`
	call("POST", path, draft, false, 401)
	call("PUT", "/api/automation", `{"computed":[{"id":"bad.id","type":"int","mode":"static","value":1}]}`, true, 400)
	call("PUT", "/api/automation", `{"computed":[{"id":"power","type":"int","mode":"template","source":"[[[return Number(states['sensor.test'].state)*2]]]"}]}`, true, 200)
	if got := call("GET", "/api/automation", "", true, 200); !strings.Contains(got, "power") {
		t.Fatal(got)
	}
	if got := call("POST", path, draft, true, 200); !strings.Contains(got, "sensor.test/changed/updated/true/84") {
		t.Fatal(got)
	}
	const attrDraft = `{"version":1,"bindings":[{"id":1,"target":{"page":"home","widget":"a","property":"text"},"mode":"template","type":"string","source":"[[[const p='sensor.test.attributes.mem_used_percent_raw'; return helpers.isLegal(p,float) ? Number(helpers.state(p)).toFixed(1)+'%' : '--';]]]"}]}`
	ha.Attributes = object{"mem_used_percent_raw": "56.78"}
	g.updateHAState(ha.EntityID, &ha)
	if got := call("POST", path, attrDraft, true, 200); !strings.Contains(got, "56.8%") {
		t.Fatal(got)
	}
	ha.State = "43"
	ha.Updated = "next"
	g.updateHAState(ha.EntityID, &ha)
	if got := call("POST", path, draft, true, 200); !strings.Contains(got, "sensor.test/changed/next/true/86") {
		t.Fatal(got)
	}
	call("POST", path, strings.Replace(draft, "return [", "return )", 1), true, 400)
}
