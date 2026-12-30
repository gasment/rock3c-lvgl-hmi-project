package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLocalEntityDetail(t *testing.T) {
	g := testGateway(t)
	const input = "panel.input_gpio104"
	g.mu.Lock()
	g.sessions["test"] = time.Now().Add(time.Hour)
	g.gpioEntities = map[string]entity{input: {false, object{"friendly_name": "反馈", "level": 0}}}
	g.system = map[string]entity{memoryUsedEntity: {State: 0}}
	g.local[powerEntity] = entity{State: "off"}
	g.remote[ipv4Entity] = entity{State: "remote"}
	g.remote["sensor.ha_only"] = entity{State: "private"}
	g.mu.Unlock()
	routes := g.routes()
	get := func(id string, want int) localEntitySnapshot {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/local-entities/"+id, nil)
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: "test"})
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body.String())
		}
		var got localEntitySnapshot
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.ID != id || got.Attributes == nil {
				t.Fatalf("%s invalid detail %v: %s", id, err, w.Body.String())
			}
		}
		return got
	}
	for _, id := range []string{"sensor.ha_only", "panel.unknown"} {
		get(id, 404)
	}
	if v := get(ipv4Entity, 200); v.Available || v.State != "unavailable" || v.Changed != "" || v.Updated != "" {
		t.Fatalf("missing local: %+v", v)
	}
	if v := get(input, 200); v.State != false || !v.Available || v.Name != "反馈" || v.Type != "binary_sensor" || v.Attributes["level"] != float64(0) || v.Changed == "" || v.Updated == "" {
		t.Fatalf("gpio: %+v", v)
	}
	g.mu.Lock()
	delete(g.gpioEntities, input)
	g.mu.Unlock()
	get(input, 404)
	if v := get(memoryUsedEntity, 200); !v.Available || v.State != float64(0) {
		t.Fatalf("zero: %+v", v)
	}
	if v := get(powerEntity, 200); !v.Available || v.State != "off" {
		t.Fatalf("switch: %+v", v)
	}
	if v := get(panelDateTimeEntity, 200); !v.Available || v.Attributes["year"] == nil || v.State == nil {
		t.Fatalf("clock: %+v", v)
	}
	if v := get(panelRestartEntity, 200); v.State != nil || v.Type != "button" || v.Attributes["type"] != "button" {
		t.Fatalf("button: %+v", v)
	}
	r := httptest.NewRequest("GET", "/api/local-entities/"+input, nil)
	r.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("display session: %d", w.Code)
	}
}

func TestLocalEntityConnectionStream(t *testing.T) {
	g := testGateway(t)
	g.setHAStates("offline", nil)
	g.mu.Lock()
	g.sessions["test"] = time.Now().Add(time.Hour)
	g.mu.Unlock()
	server := httptest.NewServer(g.routes())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/live?mode=connection", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: adminCookie, Value: "test"})
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	check := func(want string) {
		t.Helper()
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		data, ok := strings.CutPrefix(line, "data: ")
		var event object
		if !ok || json.Unmarshal([]byte(data), &event) != nil || len(event) != 1 || event["home_assistant"] != want {
			t.Fatalf("unexpected connection event: %s", line)
		}
		if end, err := reader.ReadString('\n'); err != nil || end != "\n" {
			t.Fatalf("invalid event terminator %q: %v", end, err)
		}
	}
	check("offline")
	g.setHAStates("online", nil)
	check("online")
}
