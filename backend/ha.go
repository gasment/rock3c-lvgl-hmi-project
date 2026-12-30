package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var serviceID = regexp.MustCompile("^[a-z0-9_]+\\.[a-z0-9_]+$")

func normalHAURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	addr, err := url.Parse(raw)
	if err != nil || addr.Hostname() == "" || addr.User != nil || addr.RawQuery != "" || addr.Fragment != "" {
		return "", errors.New("请输入有效的 HA HTTP 或 WebSocket URL")
	}
	switch addr.Scheme {
	case "http":
		addr.Scheme = "ws"
	case "https":
		addr.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", errors.New("请输入有效的 HA HTTP 或 WebSocket URL")
	}
	addr.Path = strings.TrimRight(addr.Path, "/")
	if !strings.HasSuffix(addr.Path, "/api/websocket") {
		addr.Path += "/api/websocket"
	}
	return addr.String(), nil
}

type haState struct {
	EntityID string `json:"entity_id"`
	entityTimes
	entity
}
type haResult struct {
	ID      int
	Type    string
	Success bool
	Result  json.RawMessage
	Error   struct{ Message string }
	Event   struct {
		Type string `json:"event_type"`
		Data struct {
			EntityID string   `json:"entity_id"`
			NewState *haState `json:"new_state"`
		}
	}
}

type haSession struct {
	ws       *websocket.Conn
	write    sync.Mutex
	mu       sync.Mutex
	next     int
	pending  map[int]chan haResult
	done     chan struct{}
	registry aiRegistryCache
}

type homeAssistant struct {
	mu                sync.Mutex
	ctx               context.Context
	cancel            context.CancelFunc
	active            *haSession
	change            func(string, []haState)
	update            func(string, *haState)
	aiRegistryChanged func()
}

func (h *homeAssistant) configure(addr, token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancel != nil {
		h.cancel()
	}
	h.active = nil
	ctx, cancel := context.WithCancel(h.ctx)
	h.cancel = cancel
	if addr == "" {
		h.change("disabled", nil)
		return
	}
	h.change("connecting", nil)
	go h.run(ctx, addr, token)
}

func (h *homeAssistant) publish(ctx context.Context, status string, data []haState, active *haSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	h.active = active
	h.change(status, data)
}

func (h *homeAssistant) publishEntity(ctx context.Context, id string, value *haState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() == nil {
		h.update(id, value)
	}
}

func (h *homeAssistant) run(ctx context.Context, addr, token string) {
	for ctx.Err() == nil {
		h.publish(ctx, "connecting", nil, nil)
		err := h.connect(ctx, addr, token)
		status := "offline"
		if errors.Is(err, errHAAuth) {
			status = "auth_failed"
		}
		h.publish(ctx, status, nil, nil)
		select {
		case <-ctx.Done():
			return
		case <-time.After(4 * time.Second):
		}
	}
}

var errHAAuth = errors.New("Home Assistant 认证失败")

func (h *homeAssistant) connect(ctx context.Context, addr, token string) error {
	ws, res, err := websocket.DefaultDialer.DialContext(ctx, addr, nil)
	if err != nil {
		if res != nil {
			res.Body.Close()
		}
		return err
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(16 << 20)
	ws.SetReadDeadline(time.Now().Add(12 * time.Second))
	var msg haResult
	if err := ws.ReadJSON(&msg); err != nil || msg.Type != "auth_required" {
		return errors.New("无效的 HA WebSocket")
	}
	if err := ws.WriteJSON(object{"type": "auth", "access_token": token}); err != nil {
		return err
	}
	msg = haResult{}
	if err := ws.ReadJSON(&msg); err != nil {
		return err
	}
	if msg.Type != "auth_ok" {
		return errHAAuth
	}
	if err := ws.WriteJSON(object{"id": 1, "type": "subscribe_events", "event_type": "state_changed"}); err != nil {
		return err
	}
	msg = haResult{}
	if err := ws.ReadJSON(&msg); err != nil || msg.ID != 1 || !msg.Success {
		return errors.New("订阅 HA 状态失败")
	}
	if err := ws.WriteJSON(object{"id": 2, "type": "get_states"}); err != nil {
		return err
	}
	for {
		msg = haResult{}
		if err := ws.ReadJSON(&msg); err != nil {
			return err
		}
		if msg.ID == 2 && msg.Type == "result" {
			break
		}
	}
	var states []haState
	if !msg.Success || json.Unmarshal(msg.Result, &states) != nil {
		return errors.New("读取 HA 状态失败")
	}
	session := &haSession{ws: ws, next: 2, pending: map[int]chan haResult{}, done: make(chan struct{})}
	defer close(session.done)
	ws.SetReadDeadline(time.Now().Add(70 * time.Second))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(70 * time.Second)) })
	go session.ping()
	h.publish(ctx, "online", states, session)
	for {
		msg = haResult{}
		if err := ws.ReadJSON(&msg); err != nil {
			return err
		}
		if msg.Type == "event" && msg.ID == 1 {
			event := msg.Event.Data
			h.publishEntity(ctx, event.EntityID, event.NewState)
		} else if msg.Type == "event" {
			switch msg.Event.Type {
			case "entity_registry_updated", "device_registry_updated", "area_registry_updated":
				h.invalidateAIRegistry(session)
			}
		} else if msg.Type == "result" {
			session.mu.Lock()
			if pending := session.pending[msg.ID]; pending != nil {
				pending <- msg
			}
			delete(session.pending, msg.ID)
			session.mu.Unlock()
		}
	}
}

func (s *haSession) ping() {
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			if err := s.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				s.ws.Close()
				return
			}
		}
	}
}

func (h *homeAssistant) call(ctx context.Context, binding any, action string, data, target object) error {
	h.mu.Lock()
	session := h.active
	h.mu.Unlock()
	if expected, ok := ctx.Value(assistantSessionKey{}).(*haSession); ok && expected != session {
		return errors.New("控制确认后的 HA 连接已变化")
	}
	if session == nil {
		return errors.New("Home Assistant 未连接")
	}
	if action == "toggle" {
		action = "homeassistant.toggle"
	}
	if !serviceID.MatchString(action) {
		return errors.New("需要 domain.service 格式的 HA 动作")
	}
	domain, service, _ := strings.Cut(action, ".")
	if len(target) == 0 && binding != nil && data["entity_id"] == nil {
		target = object{"entity_id": binding}
	}
	if data == nil {
		data = object{}
	}
	if target == nil {
		target = object{}
	}
	response, err := session.request(ctx, object{"type": "call_service", "domain": domain, "service": service, "target": target, "service_data": data})
	if err != nil {
		return err
	}
	if !response.Success {
		return fmt.Errorf("HA 调用失败：%s", response.Error.Message)
	}
	return nil
}

// Assign IDs under the writer lock: HA requires increasing IDs on the wire,
// including when a registry read and a service call start concurrently.
func (session *haSession) request(ctx context.Context, message object) (haResult, error) {
	session.write.Lock()
	if err := ctx.Err(); err != nil {
		session.write.Unlock()
		return haResult{}, err
	}
	select {
	case <-session.done:
		session.write.Unlock()
		return haResult{}, errors.New("HA 连接已断开")
	default:
	}
	session.mu.Lock()
	session.next++
	id := session.next
	reply := make(chan haResult, 1)
	session.pending[id] = reply
	session.mu.Unlock()
	defer func() { session.mu.Lock(); delete(session.pending, id); session.mu.Unlock() }()
	message["id"] = id
	deadline := time.Now().Add(5 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	session.ws.SetWriteDeadline(deadline)
	err := session.ws.WriteJSON(message)
	session.write.Unlock()
	if err != nil {
		return haResult{}, fmt.Errorf("HA 调用未完成：%w", err)
	}
	select {
	case response := <-reply:
		return response, nil
	case <-session.done:
		return haResult{}, errors.New("HA 连接已断开")
	case <-ctx.Done():
		return haResult{}, ctx.Err()
	case <-time.After(10 * time.Second):
		return haResult{}, errors.New("HA 调用超时")
	}
}

// HA changes are applied immediately. The display sees the latest value of each
// changed entity once per batch, independent of the number of WebSocket events.
const haUpdateInterval = 100 * time.Millisecond

type haDelta struct {
	reset bool
	ids   map[string]struct{}
}

func (g *gateway) setHAStates(status string, states []haState) {
	current := make(map[string]entity, len(states))
	times := make(map[string]entityTimes, len(states))
	for _, item := range states {
		current[item.EntityID] = item.entity
		times[item.EntityID] = item.entityTimes
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if status == g.haState && status != "online" {
		return
	}
	g.haState = status
	g.remote, g.haTimes = current, times
	g.assistant.refresh()
	g.actionCache.resetRemote()
	g.wakeHASensors("")
	for _, changes := range g.deltaListeners {
		changes.reset = true
	}
	g.publishLocalLocked(nil, haConnectedEntity)
}

func (g *gateway) updateHAState(id string, state *haState) {
	if id == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	old, exists := g.remote[id]
	if state == nil {
		if !exists {
			return
		}
		delete(g.remote, id)
		delete(g.haTimes, id)
		delete(g.actionCache.observed, id)
	} else {
		if g.haTimes == nil {
			g.haTimes = make(map[string]entityTimes)
		}
		prev := g.haTimes[id]
		g.haTimes[id] = state.entityTimes
		if exists && prev == state.entityTimes && reflect.DeepEqual(old, state.entity) {
			return
		}
		g.remote[id] = state.entity
	}
	g.actionCache.invalidate(id)
	if !exists || state == nil || !reflect.DeepEqual(old.Attributes["friendly_name"], g.remote[id].Attributes["friendly_name"]) ||
		!reflect.DeepEqual(old.Attributes["device_class"], g.remote[id].Attributes["device_class"]) ||
		!reflect.DeepEqual(old.Attributes["options"], g.remote[id].Attributes["options"]) || (old.Attributes["entity_id"] == nil) != (g.remote[id].Attributes["entity_id"] == nil) {
		g.assistant.refresh()
	}
	g.wakeHASensors(id)
	if g.pendingHA == nil {
		g.pendingHA = make(map[string]struct{})
		time.AfterFunc(haUpdateInterval, g.flushHAUpdates)
	}
	g.pendingHA[id] = struct{}{}
}

func (g *gateway) flushHAUpdates() {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids := g.pendingHA
	g.pendingHA = nil
	for client := range g.listeners {
		signalUpdate(client)
	}
	for client, changes := range g.deltaListeners {
		if !changes.reset {
			if changes.ids == nil {
				changes.ids = make(map[string]struct{}, len(ids))
			}
			for id := range ids {
				changes.ids[id] = struct{}{}
			}
		}
		signalUpdate(client)
	}

}
