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

func TestLiveDelta(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	g.remote = map[string]entity{
		"sensor.changed": {State: "old"},
		"sensor.removed": {State: "old"},
	}
	g.mu.Unlock()

	server := httptest.NewServer(g.routes())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/live?mode=delta", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	read := bufio.NewReader(response.Body)
	next := func() (bool, map[string]entity, []string) {
		t.Helper()
		for {
			line, err := read.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			payload, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				continue
			}
			var message struct {
				Full     bool
				Entities map[string]entity
				Removed  []string `json:"removed_entities"`
			}
			if err := json.Unmarshal([]byte(payload), &message); err != nil {
				t.Fatal(err)
			}
			return message.Full, message.Entities, message.Removed
		}
	}

	full, entities, _ := next()
	if !full || entities["sensor.changed"].State != "old" || entities["sensor.removed"].State != "old" {
		t.Fatalf("initial snapshot: %v %v", full, entities)
	}
	g.updateHAState("sensor.changed", &haState{entity: entity{State: "intermediate"}})
	g.updateHAState("sensor.changed", &haState{entity: entity{State: "new"}})
	g.updateHAState("sensor.removed", nil)

	full, entities, removed := next()
	// The independent panel clock can tick before or with the HA batch.
	for !full && len(removed) == 0 && len(entities) == 1 && entities[panelDateTimeEntity].State != nil {
		full, entities, removed = next()
	}
	delete(entities, panelDateTimeEntity)
	if full || len(entities) != 1 || entities["sensor.changed"].State != "new" ||
		len(removed) != 1 || removed[0] != "sensor.removed" {
		t.Fatalf("delta: %v, %v, removed=%v", full, entities, removed)
	}
}
