package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"rock3c_lvgl_hmi/backend/binding"
)

func TestBindingStream(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	g.project = statusFixture()
	var raw object
	json.Unmarshal(g.project.Layout, &raw)
	raw["bindings"] = []binding.Definition{
		{ID: 7, Target: binding.Anchor{Page: "home", Widget: "room", Property: "value"}, Source: binding.Source{Mode: "template", Type: "int", Source: "[[[return helpers.number(states['sensor.room']?.state,-1);]]]"}},
		{ID: 9, Target: binding.Anchor{Page: "status", Widget: "summary", Property: "text"}, Source: binding.Source{Mode: "static", Type: "string", Value: "online"}},
	}
	g.project.Layout, _ = json.Marshal(raw)
	g.mu.Unlock()
	g.setHAStates("online", []haState{{EntityID: "sensor.room", entity: entity{State: "17"}}})
	server := httptest.NewServer(g.routes())
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/panel/bindings"
	if w, r, err := websocket.DefaultDialer.Dial(url, nil); err == nil {
		w.Close()
		t.Fatal("missing key")
	} else if r == nil || r.StatusCode != 401 {
		t.Fatal(err)
	}
	connect := func() *websocket.Conn {
		w, _, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Hmi-Display-Key": {g.displayKey}})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := connect()
	defer w.Close()
	read := func(op string, seq, gen uint64) wireFrame {
		t.Helper()
		var f wireFrame
		w.SetReadDeadline(time.Now().Add(3 * time.Second))
		if err := w.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		if f.Op != op || f.Seq != seq || f.Generation != gen || len(f.Values) != 1 {
			t.Fatal(f)
		}
		return f
	}
	subscribe := func(gen uint64, page string) {
		if err := w.WriteJSON(subscription{Op: "subscribe", Revision: 1, Generation: gen, Pages: []string{page}}); err != nil {
			t.Fatal(err)
		}
	}
	subscribe(1, "home")
	if f := read("snapshot", 1, 1); f.Values[7] != float64(17) || len(f.Routes) != 1 {
		t.Fatal(f)
	}
	for i := range 50 {
		g.updateHAState("sensor.room", &haState{entity: entity{State: i}})
	}
	if f := read("patch", 2, 1); f.Values[7] != float64(49) {
		t.Fatal(f)
	}
	g.updateHAState("sensor.room", nil)
	if f := read("patch", 3, 1); f.Values[7] != float64(-1) {
		t.Fatal(f)
	}
	subscribe(2, "status")
	if f := read("snapshot", 1, 2); f.Values[9] != "online" {
		t.Fatal(f)
	}
	w.Close()
	w = connect()
	defer w.Close()
	subscribe(3, "home")
	if f := read("snapshot", 1, 3); f.Values[7] != float64(-1) {
		t.Fatal(f)
	}
	g.mu.Lock()
	g.project.Revision++
	g.notify()
	g.mu.Unlock()
	w.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := w.ReadMessage(); !websocket.IsCloseError(err, 1008) {
		t.Fatal(err)
	}
}
