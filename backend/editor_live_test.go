package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPreviewDeltas(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	if g.system == nil {
		g.system = map[string]entity{}
	}
	g.system["panel.vis_test"] = entity{true, object{}}
	g.mu.Unlock()
	server := httptest.NewServer(http.HandlerFunc(g.previewStyles))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := `{"layout":{"version":4,"css":":root{--preview: #123456;}","children":[{"uid":"a","id":"lamp","type":"blank","yaml":"show_container: {entity: panel.vis_test, equals: true}"},{"uid":"b","id":"other","type":"blank","yaml":"show_container: true"}]}}`
	req, _ := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/styles/preview?live=1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	dec := json.NewDecoder(res.Body)
	read := func() object {
		var frame object
		if err := dec.Decode(&frame); err != nil {
			t.Fatal(err)
		}
		if frame["error"] != nil {
			t.Fatal(frame)
		}
		return frame
	}
	first := read()
	if first["nodes"] == nil || first["variables"].(map[string]any)["--preview"] != "#123456" {
		t.Fatal(first)
	}
	if !first["visible"].(map[string]any)["lamp"].(map[string]any)["value"].(bool) {
		t.Fatal(first)
	}
	for _, on := range []bool{false, true, false} {
		g.mu.Lock()
		g.system["panel.vis_test"] = entity{on, object{}}
		g.notify()
		g.mu.Unlock()
		frame := read()
		vals := frame["visible"].(map[string]any)
		if len(frame) != 1 || len(vals) != 1 || vals["lamp"].(map[string]any)["value"] != on {
			t.Fatal(frame)
		}
	}
	cancel()
	eventually(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.deltaListeners) == 0 })
}
