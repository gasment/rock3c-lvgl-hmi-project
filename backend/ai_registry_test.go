package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type registryFixture struct {
	ha                                                       homeAssistant
	lists, subscriptions, notices                            atomic.Int32
	legacy, denyAreas, interrupt, denyAll, denySubscriptions atomic.Bool
	hold                                                     atomic.Bool
	release                                                  chan struct{}
}

func (f *registryFixture) handle(w http.ResponseWriter, r *http.Request) {
	var upgrader websocket.Upgrader
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	if ws.WriteJSON(object{"type": "auth_required"}) != nil {
		return
	}
	var auth object
	if ws.ReadJSON(&auth) != nil || auth["access_token"] != "fake" || ws.WriteJSON(object{"type": "auth_ok"}) != nil {
		return
	}
	subscriptions := map[string]int{}
	notify := func() {
		for kind, id := range subscriptions {
			ws.WriteJSON(object{"type": "event", "id": id, "event": object{"event_type": kind, "data": object{"action": "update"}}})
		}
	}
	for seq := 1; ; seq++ {
		var req struct {
			ID            int
			Type, Service string
			Event         string `json:"event_type"`
		}
		if ws.ReadJSON(&req) != nil || req.ID != seq {
			return
		}
		reply := object{"type": "result", "id": req.ID, "success": true}
		switch req.Type {
		case "subscribe_events":
			if req.Event != "state_changed" {
				f.subscriptions.Add(1)
				if f.denySubscriptions.Load() {
					reply["success"] = false
				} else {
					subscriptions[req.Event] = req.ID
				}
			}
		case "get_states":
			reply["result"] = []object{}
		case "config/entity_registry/list_for_display":
			f.lists.Add(1)
			if f.hold.Load() {
				select {
				case <-f.release:
				case <-f.ha.ctx.Done():
					return
				}
			}
			if f.interrupt.Swap(false) {
				notify()
			}
			if f.legacy.Load() || f.denyAll.Load() {
				reply["success"] = false
				break
			}
			reply["result"] = object{"entities": []object{
				{"ei": "sensor.room", "di": "device", "en": "室温"},
				{"ei": "sensor.outside", "di": "device", "en": "外温", "ai": "a2"},
			}}
		case "config/entity_registry/list":
			if f.denyAll.Load() {
				reply["success"] = false
				reply["error"] = object{"message": "private HA error"}
			} else {
				reply["result"] = []object{{"entity_id": "sensor.room", "device_id": "device", "original_name": "温度", "unit_of_measurement": "°C"}}
			}
		case "config/device_registry/list":
			reply["result"] = []object{{"id": "device", "name": "传感器", "name_by_user": "自定义名称", "area_id": "a1"}}
		case "config/area_registry/list":
			if f.denyAreas.Load() {
				reply["success"] = false
				break
			}
			reply["result"] = []object{{"area_id": "a1", "name": "主卧"}, {"area_id": "a2", "name": "阳台"}}
		case "call_service":
			if req.Service == "notify" {
				notify()
			}
		default:
			reply["success"] = false
		}
		if ws.WriteJSON(reply) != nil {
			return
		}
	}
}

func newRegistryFixture(t *testing.T) (*registryFixture, string) {
	t.Helper()
	f := &registryFixture{release: make(chan struct{})}
	f.ha.ctx = t.Context()
	f.ha.change = func(string, []haState) {}
	f.ha.update = func(string, *haState) {}
	f.ha.aiRegistryChanged = func() { f.notices.Add(1) }
	server := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(server.Close)
	t.Cleanup(func() { f.ha.configure("", "") })
	url, err := normalHAURL(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.ha.configure(url, "fake")
	eventually(t, func() bool { return f.ha.activeSession() != nil })
	return f, url
}

func TestAIRegistryCoalescing(t *testing.T) {
	f, _ := newRegistryFixture(t)
	ctx := t.Context()
	if f.lists.Load() != 0 || f.subscriptions.Load() != 0 {
		t.Fatal("unrequested metadata")
	}
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			m, w := f.ha.aiRegistry(ctx, false)
			if w != "" || m["sensor.room"] != (aiRegistryItem{Name: "室温", Device: "自定义名称", DeviceID: "device", Area: "主卧"}) || m["sensor.outside"].Area != "阳台" {
				t.Error(m, w)
			}
		})
		workers.Go(func() {
			if err := f.ha.call(ctx, nil, "fake.noop", nil, nil); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if f.lists.Load() != 1 || f.subscriptions.Load() != 3 {
		t.Fatal("duplicate subscriptions or reads")
	}
	if err := f.ha.call(ctx, nil, "fake.notify", nil, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return f.notices.Load() > 0 })
	if _, w := f.ha.aiRegistry(ctx, false); w != "" || f.lists.Load() != 2 || f.subscriptions.Load() != 3 || f.notices.Load() != 1 {
		t.Fatal("event invalidation", w)
	}
	if _, w := f.ha.aiRegistry(ctx, true); w != "" || f.lists.Load() != 3 {
		t.Fatal("manual refresh", w)
	}
	s := f.ha.activeSession()
	s.registry.mu.Lock()
	s.registry.expires = time.Now().Add(-time.Second)
	s.registry.mu.Unlock()
	if _, w := f.ha.aiRegistry(ctx, false); w != "" || f.lists.Load() != 4 {
		t.Fatal("expired cache", w)
	}
}

func TestAIRegistryFallback(t *testing.T) {
	f, url := newRegistryFixture(t)
	ctx := t.Context()
	f.legacy.Store(true)
	f.denyAreas.Store(true)
	f.denySubscriptions.Store(true)
	m, w := f.ha.aiRegistry(ctx, false)
	if !strings.Contains(w, "区域") || !strings.Contains(w, "订阅") || m["sensor.room"] != (aiRegistryItem{Name: "温度", DeviceID: "device", Unit: "°C", Device: "自定义名称"}) {
		t.Fatal(m, w)
	}
	f.ha.configure("", "")
	if m, w := f.ha.aiRegistry(ctx, false); m != nil || w == "" {
		t.Fatal("retained offline registry")
	}
	f.denyAll.Store(true)
	f.ha.configure(url, "fake")
	eventually(t, func() bool { return f.ha.activeSession() != nil })
	if m, w := f.ha.aiRegistry(ctx, false); m != nil || w == "" || strings.Contains(w, "private") || f.lists.Load() != 2 {
		t.Fatal(m, w)
	}
	if err := f.ha.call(ctx, nil, "fake.noop", nil, nil); err != nil {
		t.Fatal("service call after registry error", err)
	}
}

func TestAIRegistryInvalidatedWhileLoading(t *testing.T) {
	f, _ := newRegistryFixture(t)
	ctx := t.Context()
	f.interrupt.Store(true)
	if m, w := f.ha.aiRegistry(ctx, false); m != nil || w == "" {
		t.Fatal("torn registry snapshot", m, w)
	}
	if m, w := f.ha.aiRegistry(ctx, false); len(m) != 2 || w != "" {
		t.Fatal(m, w)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if m, w := f.ha.aiRegistry(canceled, true); m != nil || w == "" || f.lists.Load() != 2 {
		t.Fatal(m, w)
	}
}

func TestAIRegistryCanceledWaiter(t *testing.T) {
	f, _ := newRegistryFixture(t)
	f.hold.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan string, 1)
	go func() { _, warning := f.ha.aiRegistry(ctx, false); finished <- warning }()
	eventually(t, func() bool { return f.lists.Load() == 1 })
	cancel()
	select {
	case w := <-finished:
		if w == "" {
			t.Fatal("canceled request returned success")
		}
	case <-time.After(time.Second):
		t.Fatal("waiter held until fetch completed")
	}
	close(f.release)
	if m, w := f.ha.aiRegistry(t.Context(), false); w != "" || m["sensor.room"].Area != "主卧" || f.lists.Load() != 1 || f.subscriptions.Load() != 3 {
		t.Fatal("canceled caller poisoned shared fetch", m, w)
	}
}

func TestAIRegistryDisconnectDuringRead(t *testing.T) {
	f, url := newRegistryFixture(t)
	f.hold.Store(true)
	done := make(chan map[string]aiRegistryItem, 1)
	go func() { m, _ := f.ha.aiRegistry(t.Context(), false); done <- m }()
	eventually(t, func() bool { return f.lists.Load() == 1 })
	f.ha.configure(url, "fake")
	select {
	case m := <-done:
		if m != nil {
			t.Fatal("old session result leaked", m)
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect did not unblock pending reader")
	}
	close(f.release)
	eventually(t, func() bool { return f.ha.activeSession() != nil })
	if m, w := f.ha.aiRegistry(t.Context(), false); w != "" || m["sensor.room"].Area != "主卧" || f.lists.Load() != 2 || f.subscriptions.Load() != 6 {
		t.Fatal("new session reused old metadata", m, w)
	}
}
