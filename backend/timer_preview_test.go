package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

// The canvas requests empty edits at the gateway's minute boundary. A live
// preview instead receives pushed deltas, including changes to finishes_at
// that leave the timer's state unchanged. Both use the same YAML.
func TestTimerRemainingPreview(t *testing.T) {
	g := testGateway(t)
	const id = "timer.fan"
	doc := editor.Document{Version: 4, Children: []editor.Element{
		{UID: "fan", ID: "fan", Type: "label", YAML: "entity: timer.fan\ntext: '[[[ return helpers.timerRemaining(entity); ]]]'"},
		{UID: "by_id", ID: "by_id", Type: "label", YAML: `text: '[[[ return helpers.timerRemaining("timer.fan", "N/A"); ]]]'`},
	}}
	body, err := json.Marshal(object{"layout": doc})
	if err != nil {
		t.Fatal(err)
	}
	deadline := func(minutes int) object {
		end := time.Now().Add(time.Duration(minutes)*time.Minute - 30*time.Second)
		return object{"finishes_at": end.Format(time.RFC3339Nano)}
	}
	g.setHAStates("online", []haState{{EntityID: id, entity: entity{"active", deadline(65)}}})
	server := httptest.NewServer(http.HandlerFunc(g.previewStyles))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL+"/api/styles/preview?live=1", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	live := json.NewDecoder(res.Body)
	var previousActive string
	for i, step := range []struct {
		state      string
		attrs      object
		want, byID string
	}{
		{"active", nil, "01:05", "01:05"},
		{"active", deadline(74), "01:14", "01:14"},
		{"paused", object{"remaining": "0:21:01"}, "00:22", "00:22"},
		{"idle", nil, "00:00", "00:00"},
		{"unavailable", nil, "--:--", "N/A"},
		{"active", deadline(5), "00:05", "00:05"},
	} {
		if i > 0 {
			g.updateHAState(id, &haState{EntityID: id, entity: entity{step.state, step.attrs}})
		}
		r := httptest.NewRequest("POST", "/api/styles/preview", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Editor-Draft", "1")
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: "timer-editor"})
		w := httptest.NewRecorder()
		g.previewStyles(w, r)
		var draft, streamed struct{ Resolved map[string]binding.Result }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &draft) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		// A real minute boundary can repeat the previous active reading
		// just before the injected HA update reaches the preview.
		for {
			streamed.Resolved = nil
			if err := live.Decode(&streamed); err != nil {
				t.Fatal(err)
			}
			if previousActive == "" || streamed.Resolved["fan/text"].Value != previousActive ||
				streamed.Resolved["by_id/text"].Value != previousActive {
				break
			}
		}
		active := step.state == "active"
		previousActive = ""
		if active {
			previousActive = step.want
		}
		ms := w.Header().Get("X-Edit-Refresh-Ms")
		if delay, _ := strconv.Atoi(ms); active && (delay < 1 || delay > 60001) || !active && ms != "" {
			t.Fatalf("%s: unexpected canvas refresh %q", step.state, ms)
		}
		for key, want := range map[string]string{"fan/text": step.want, "by_id/text": step.byID} {
			got, push := draft.Resolved[key], streamed.Resolved[key]
			deps := got.Dependencies
			if got.Value != want || push.Value != want || got.Error != "" || push.Error != "" ||
				!slices.Contains(deps, id) || slices.Contains(deps, "@minute") != active || slices.Contains(deps, panelDateTimeEntity) {
				t.Fatalf("%s %s want %q, canvas %+v, live %+v", step.state, key, want, got, push)
			}
		}
		body, err = json.Marshal(object{"session": w.Header().Get("X-Edit-Session"), "base": i + 1, "edits": []object{}})
		if err != nil {
			t.Fatal(err)
		}
	}
}
