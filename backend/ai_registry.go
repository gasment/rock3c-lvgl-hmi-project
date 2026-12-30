package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// These are fallback labels only. A live state's localized friendly_name
// and unit_of_measurement take precedence. Never retain the raw HA records.
type aiRegistryItem struct {
	Name, Area, Device, DeviceID, Unit string
}

// Session ownership prevents a metadata cache from following a server or
// credential change. Published maps are immutable. Fetches run on demand,
// outside both the gateway lock and the WebSocket reader.
type aiRegistryCache struct {
	mu      sync.Mutex
	items   map[string]aiRegistryItem
	warning string
	expires time.Time
	loading chan struct{}
	epoch   uint64
	notify  *time.Timer
	// Accessed by the single load owner only.
	subscribed [3]bool
}

func (h *homeAssistant) activeSession() *haSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active != nil {
		select {
		case <-h.active.done:
			return nil
		default:
		}
	}
	return h.active
}

func (h *homeAssistant) invalidateAIRegistry(s *haSession) {
	c := &s.registry
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expires = time.Time{}
	c.epoch++
	// Collapse bursts such as an entire integration being reloaded.
	if c.notify == nil && h.aiRegistryChanged != nil {
		c.notify = time.AfterFunc(250*time.Millisecond, func() {
			c.mu.Lock()
			if pending := c.loading; pending != nil {
				c.mu.Unlock()
				<-pending
				c.mu.Lock()
			}
			c.notify = nil
			c.mu.Unlock()
			if h.activeSession() == s {
				h.aiRegistryChanged()
			}
		})
	}
}

// aiRegistry returns a read-only snapshot. Callers must not hold gateway.mu.
func (h *homeAssistant) aiRegistry(ctx context.Context, refresh bool) (map[string]aiRegistryItem, string) {
	s := h.activeSession()
	if s == nil {
		return nil, "HA 未连接，无法获取注册表"
	}
	c := &s.registry
	if ctx.Err() != nil {
		return nil, "HA 注册表请求未完成"
	}
	c.mu.Lock()
	if c.loading == nil && (refresh || !time.Now().Before(c.expires)) {
		// A browser may cancel a request after HA has accepted a subscription.
		// Keep the shared fetch alive for other callers until timeout or disconnect.
		c.loading = make(chan struct{})
		go s.refreshAIRegistry(c.epoch)
	}
	if pending := c.loading; pending != nil {
		c.mu.Unlock()
		select {
		case <-pending:
		case <-ctx.Done():
			return nil, "HA 注册表请求未完成"
		case <-s.done:
			return nil, "HA 连接已断开"
		}
		c.mu.Lock()
	}
	items, warning := c.items, c.warning
	if c.expires.IsZero() {
		items, warning = nil, "HA 注册表更新中，正在等待重新匹配"
	}
	c.mu.Unlock()
	if h.activeSession() != s {
		return nil, "HA 连接已变更"
	}
	return items, warning
}

func (s *haSession) refreshAIRegistry(epoch uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	items, warning := s.loadAIRegistry(ctx)
	c := &s.registry
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.loading)
	c.loading = nil
	if c.epoch != epoch {
		// An intervening update already scheduled another pass.
		return
	}
	c.items, c.warning = items, warning
	ttl := 5 * time.Minute
	if warning != "" {
		ttl = 30 * time.Second
	}
	c.expires = time.Now().Add(ttl)
}

type aiRegistryEntity struct {
	ID       string `json:"entity_id"`
	Name     string `json:"name"`
	Original string `json:"original_name"`
	Device   string `json:"device_id"`
	Area     string `json:"area_id"`
	Unit     string `json:"unit_of_measurement"`
}

func (s *haSession) registryList(ctx context.Context, command string, target any) bool {
	r, err := s.request(ctx, object{"type": "config/" + command})
	return err == nil && r.Success && json.Unmarshal(r.Result, target) == nil
}

func (s *haSession) registryEntities(ctx context.Context) []aiRegistryEntity {
	// list_for_display omits disabled entities and heavyweight options. Older
	// HA versions may only expose the unabridged entity registry.
	var display struct {
		Entities []struct {
			ID     string `json:"ei"`
			Name   string `json:"en"`
			Device string `json:"di"`
			Area   string `json:"ai"`
		} `json:"entities"`
	}
	var entities []aiRegistryEntity
	if s.registryList(ctx, "entity_registry/list_for_display", &display) && display.Entities != nil {
		entities = make([]aiRegistryEntity, 0, len(display.Entities))
		for _, e := range display.Entities {
			entities = append(entities, aiRegistryEntity{ID: e.ID, Name: e.Name, Device: e.Device, Area: e.Area})
		}
	} else if !s.registryList(ctx, "entity_registry/list", &entities) {
		return nil
	}
	return entities
}

func (s *haSession) loadAIRegistry(ctx context.Context) (map[string]aiRegistryItem, string) {
	var warnings []string
	// Subscribe before taking the snapshot so changes cannot go unnoticed.
	for i, kind := range []string{"entity", "device", "area"} {
		if s.registry.subscribed[i] {
			continue
		}
		reply, err := s.request(ctx, object{"type": "subscribe_events", "event_type": kind + "_registry_updated"})
		if err != nil || !reply.Success {
			if len(warnings) == 0 {
				warnings = append(warnings, "HA 部分注册表无法订阅，请手动刷新")
			}
			continue
		}
		s.registry.subscribed[i] = true
	}
	entities := s.registryEntities(ctx)
	if entities == nil {
		return nil, "HA 实体注册表不可用，使用实体状态信息"
	}
	type device struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		UserName string `json:"name_by_user"`
		Area     string `json:"area_id"`
	}
	var devices []device
	deviceByID := map[string]device{}
	if s.registryList(ctx, "device_registry/list", &devices) && devices != nil {
		for _, d := range devices {
			deviceByID[d.ID] = d
		}
	} else {
		warnings = append(warnings, "HA 设备注册表不可用")
	}
	var areas []struct {
		ID   string `json:"area_id"`
		Name string `json:"name"`
	}
	areaByID := map[string]string{}
	if s.registryList(ctx, "area_registry/list", &areas) && areas != nil {
		for _, a := range areas {
			areaByID[a.ID] = a.Name
		}
	} else {
		warnings = append(warnings, "HA 区域注册表不可用")
	}
	out := make(map[string]aiRegistryItem, len(entities))
	for _, e := range entities {
		if e.ID == "" {
			continue
		}
		d := deviceByID[e.Device]
		if e.Area == "" {
			e.Area = d.Area
		}
		if d.UserName != "" {
			d.Name = d.UserName
		}
		if e.Name == "" {
			e.Name = e.Original
		}
		out[e.ID] = aiRegistryItem{Name: e.Name, Area: areaByID[e.Area], Device: d.Name, DeviceID: e.Device, Unit: e.Unit}
	}
	return out, strings.Join(warnings, "；")
}
