package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rock3c_lvgl_hmi/backend/ai/npu"
	da "rock3c_lvgl_hmi/backend/deviceassistant"
)

const (
	assistantFile    = "control-assistant.json"
	assistantInput   = "panel.assistant_input"
	assistantOutput  = "panel.assistant_output"
	assistantMaxText = 128
)

type assistantGrant struct {
	Default bool     `json:"default"`
	ID      string   `json:"id"`
	Control bool     `json:"control"`
	Aliases []string `json:"aliases"`
}
type assistantSettings struct {
	Location da.Location      `json:"location"`
	Enabled  bool             `json:"enabled"`
	NPU      bool             `json:"npu_enabled"`
	Devices  []assistantGrant `json:"devices"`
	Blocked  []string         `json:"blocked"`
}

var assistantPattern = regexp.MustCompile(`^[a-z0-9_*]+\.[a-z0-9_*]+$`)

func (s assistantSettings) denied(id string) bool {
	for _, pattern := range s.Blocked {
		if ok, _ := path.Match(pattern, id); ok {
			return true
		}
	}
	return false
}

func (s assistantSettings) grant(id string) (assistantGrant, bool) {
	if s.Enabled && !s.denied(id) {
		for _, d := range s.Devices {
			if d.ID == id {
				return d, true
			}
		}
	}
	return assistantGrant{}, false
}

type assistantDevice struct {
	Options      []string `json:"options,omitempty"`
	DeviceID     string   `json:"-"`
	FanSpeed     bool     `json:"-"`
	Category     string   `json:"category,omitempty"`
	FeedbackID   string   `json:"feedback_entity,omitempty"`
	DeviceClass  string   `json:"device_class,omitempty"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Area         string   `json:"area"`
	Device       string   `json:"device"`
	Domain       string   `json:"domain"`
	Available    bool     `json:"available"`
	Controllable bool     `json:"controllable"`
}

func assistantDomain(domain string) bool {
	switch domain {
	case "light", "fan", "switch", "climate", "binary_sensor", "sensor", "text_sensor", "number", "select", "input_boolean", "input_number", "input_select", "timer", "cover", "vacuum", "media_player":
		return true
	}
	return false
}

func assistantCanControl(id, domain string) bool {
	if strings.HasPrefix(id, "panel.") {
		if domain == "select" {
			return id == themeModeEntity || id == themeSourceEntity || id == brightnessModeEntity
		}
		return domain == "switch" && (strings.HasPrefix(id, "panel.output_gpio") || id == audioTouchEntity || id == powerEntity)
	}
	return domain == "switch" || domain == "light" || domain == "climate" || domain == "fan" || domain == "timer" || domain == "select" || domain == "input_select" || domain == "number"
}

func validAssistantText(s string, limit int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (s *assistantSettings) validate() error {
	s.Location.Floor = strings.TrimSpace(s.Location.Floor)
	s.Location.Room = strings.TrimSpace(s.Location.Room)
	for _, field := range []string{s.Location.Floor, s.Location.Room} {
		if field != "" && !validAssistantText(field, 30) {
			return errors.New("楼层和房间各最多 30 个可见字符")
		}
	}
	if len(s.Blocked) > 512 {
		return errors.New("黑名单最多设置 512 条规则")
	}
	blocked := make([]string, 0, len(s.Blocked))
	for _, item := range s.Blocked {
		v := strings.ToLower(strings.TrimSpace(item))
		if len(v) > 255 || v != "*" && !assistantPattern.MatchString(v) {
			return errors.New("黑名单需要完整实体 ID 或 * 通配规则")
		}
		if !slices.Contains(blocked, v) {
			blocked = append(blocked, v)
		}
	}
	s.Blocked = blocked
	if len(s.Devices) > 512 {
		return errors.New("控制助手最多授权 512 个实体")
	}
	if s.Devices == nil {
		s.Devices = []assistantGrant{}
	}
	seen := map[string]bool{}
	for i := range s.Devices {
		d := &s.Devices[i]
		domain, _, _ := strings.Cut(d.ID, ".")
		if !serviceID.MatchString(d.ID) || len(d.ID) > 255 || seen[d.ID] || d.ID == assistantInput || d.ID == assistantOutput || d.ID == "panel.ai_assistant" || domain != "panel" && !assistantDomain(domain) {
			return fmt.Errorf("重复或不支持的实体 %q", d.ID)
		}
		if domain == "panel" {
			domain = "switch"
			if d.ID == themeModeEntity || d.ID == themeSourceEntity || d.ID == brightnessModeEntity {
				domain = "select"
			}
		}
		if d.Control && !assistantCanControl(d.ID, domain) {
			return fmt.Errorf("%s 仅支持查询", d.ID)
		}
		if d.Default && !d.Control {
			return fmt.Errorf("%s 需先授权控制才能设为同类默认", d.ID)
		}
		seen[d.ID] = true
		if len(d.Aliases) > 8 {
			return fmt.Errorf("%s 最多设置 8 个别名", d.ID)
		}
		if d.Aliases == nil {
			d.Aliases = []string{}
		}
		for j, v := range d.Aliases {
			v = strings.TrimSpace(v)
			if !validAssistantText(v, 30) {
				return fmt.Errorf("%s 的别名应为 1～30 个可见字符", d.ID)
			}
			d.Aliases[j] = v
		}
	}
	return nil
}

func assistantAvailable(v entity) bool {
	return v.State != nil && v.State != "unknown" && v.State != "unavailable"
}

func (g *gateway) assistantCatalog(ctx context.Context, refresh bool, grants []assistantGrant) ([]assistantDevice, string) {
	// A nil filter is reserved for the authenticated administrator's picker.
	allowed := make(map[string]bool, len(grants))
	remote := grants == nil
	for _, d := range grants {
		allowed[d.ID] = true
		remote = remote || !strings.HasPrefix(d.ID, "panel.")
	}
	var reg map[string]aiRegistryItem
	var warning string
	if remote {
		reg, warning = g.ha.aiRegistry(ctx, refresh)
	}
	catalog := g.entityCatalog()
	rows := []assistantDevice{}
	include := func(id, domain, name string, v entity, m aiRegistryItem) {
		if !assistantDomain(domain) || id == assistantOutput || id == assistantInput || !serviceID.MatchString(id) {
			return
		}
		if name == "" {
			name, _ = v.Attributes["friendly_name"].(string)
		}
		if name == "" {
			name = m.Name
		}
		if name == "" {
			name = id
		}
		class, _ := v.Attributes["device_class"].(string)
		var feedback string
		if strings.HasPrefix(id, "panel.output_gpio") && v.Attributes["mode"] == "pulse" {
			if f, ok := v.Attributes["feedback_entity"].(string); ok && strings.HasPrefix(f, "panel.input_gpio") {
				feedback = f
			}
		}
		var options []string
		if domain == "select" || domain == "input_select" {
			options = assistantOptions(v.Attributes["options"])
		}
		speed := domain == "number" && m.DeviceID != "" && assistantSpeedNumber(id, name, v)
		canControl := assistantCanControl(id, domain) && (domain != "number" || speed) && v.Attributes["entity_id"] == nil
		rows = append(rows, assistantDevice{DeviceID: m.DeviceID, FanSpeed: speed, Options: options, ID: id, Name: name, Area: m.Area, Device: m.Device, Domain: domain, Available: assistantAvailable(v), Controllable: canControl, DeviceClass: class, FeedbackID: feedback})
	}
	g.mu.Lock()
	locals := g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
	for _, d := range catalog {
		if grants == nil || allowed[d.ID] {
			include(d.ID, d.Type, d.Name, locals[d.ID], aiRegistryItem{})
		}
	}
	if remote {
		for id, v := range g.remote {
			if grants != nil && !allowed[id] {
				continue
			}
			domain, _, _ := strings.Cut(id, ".")
			if domain != "panel" {
				include(id, domain, "", v, reg[id])
			}
		}
	}
	g.mu.Unlock()
	for i := range rows {
		d := &rows[i]
		d.Category = da.Category(d.Domain, d.DeviceClass, d.Name, nil)
	}
	slices.SortFunc(rows, func(a, b assistantDevice) int { return strings.Compare(a.ID, b.ID) })
	return rows, warning
}

func (g *gateway) assistantValue(id string) (entity, bool) {
	if strings.HasPrefix(id, "panel.") {
		e, ok := g.localEntitySnapshot(id)
		return e.entity, ok && e.Available
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.remote[id]
	return v, ok && g.haState == "online" && assistantAvailable(v)
}

func (g *gateway) assistantRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/assistant.js", adminAsset("assistant.js"))
	m.HandleFunc("GET /api/assistant/settings", g.assistantSettingsAPI)
	m.HandleFunc("PUT /api/assistant/settings", g.assistantSettingsAPI)
	m.HandleFunc("GET /api/assistant/devices", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1"
		rows, warning := g.assistantCatalog(r.Context(), refresh, nil)
		if refresh {
			g.assistant.refresh()
		}
		jsonResponse(w, 200, object{"devices": rows, "warning": warning})
	})
	m.HandleFunc("GET /api/assistant/status", g.assistantStatusAPI)
	m.HandleFunc("POST /api/assistant/run", g.assistantRunAPI)
	m.HandleFunc("POST /api/assistant/confirm", g.assistantRunAPI)
}

func (g *gateway) assistantSettingsAPI(w http.ResponseWriter, r *http.Request) {
	a := &g.assistant
	if r.Method == "GET" {
		a.mu.Lock()
		settings := a.cfg
		a.mu.Unlock()
		jsonResponse(w, 200, settings)
		return
	}
	var cfg assistantSettings
	if !decodeLimited(w, r, &cfg, 1<<20) {
		return
	}
	if err := cfg.validate(); err != nil {
		failure(w, 400, err)
		return
	}
	a.apply.Lock()
	defer a.apply.Unlock()
	a.mu.Lock()
	old := a.cfg
	a.mu.Unlock()
	if cfg.Enabled && cfg.NPU && (!old.Enabled || !old.NPU) {
		if n := npu.Detect(); !n.Available {
			failure(w, 400, n.Detail)
			return
		}
	}
	// An absent entity can stay selected, but cannot gain new permissions.
	prior := map[string]assistantGrant{}
	for _, d := range old.Devices {
		prior[d.ID] = d
	}
	present := map[string]assistantDevice{}
	if len(cfg.Devices) > 0 {
		rows, _ := g.assistantCatalog(r.Context(), false, cfg.Devices)
		for _, d := range rows {
			present[d.ID] = d
		}
	}
	for _, d := range cfg.Devices {
		row, ok := present[d.ID]
		if !ok && (prior[d.ID].ID == "" || d.Control && !prior[d.ID].Control || old.denied(d.ID) && !cfg.denied(d.ID)) || ok && d.Control && !row.Controllable {
			failure(w, 400, "无法授权该设备，请刷新清单 "+d.ID)
			return
		}
	}
	if err := writeJSON(filepath.Join(g.data, assistantFile), cfg); err != nil {
		failure(w, 500, "控制助手配置保存失败")
		return
	}
	g.replaceAssistant(cfg, "")
	jsonResponse(w, 200, cfg)
}

func (g *gateway) assistantStatusAPI(w http.ResponseWriter, r *http.Request) {
	a := &g.assistant
	n := npu.Detect()
	a.mu.Lock()
	last := a.last
	if a.owner != "web:"+cookie(r, adminCookie) || time.Now().After(a.expires) {
		last.Token = ""
	}
	status := object{"engine": a.engine, "indexed": a.indexed, "warning": a.warning, "busy": a.busy || len(a.jobs) > 0, "last": last, "npu_available": n.Available, "npu_detail": n.Detail}
	a.mu.Unlock()
	jsonResponse(w, 200, status)
}

func (g *gateway) assistantRunAPI(w http.ResponseWriter, r *http.Request) {
	job := assistantJob{owner: "web:" + cookie(r, adminCookie), ctx: r.Context(), reply: make(chan assistantResult, 1)}
	if r.URL.Path == "/api/assistant/confirm" {
		var in struct {
			Token  string
			Cancel bool
		}
		if !decodeLimited(w, r, &in, 4096) {
			return
		}
		if in.Token == "" || len(in.Token) > 128 {
			failure(w, 400, "确认凭据无效")
			return
		}
		job.confirm, job.cancel = in.Token, in.Cancel
	} else {
		var in struct {
			Text  string
			Debug *bool
		}
		if !decodeLimited(w, r, &in, 4096) {
			return
		}
		job.text, job.debug = strings.TrimSpace(in.Text), in.Debug == nil || *in.Debug
		if !validAssistantText(job.text, assistantMaxText) {
			failure(w, 400, "请输入 1～128 个字符的单行指令")
			return
		}
	}
	if err := g.enqueueAssistant(job); err != nil {
		failure(w, 409, err)
		return
	}
	select {
	case result := <-job.reply:
		jsonResponse(w, 200, result)
	case <-r.Context().Done():
	case <-g.assistant.ctx.Done():
		failure(w, 503, "控制助手正在停止")
	}
}

func (d assistantDevice) matchDevice(grant assistantGrant) da.Device {
	return da.Device{Parent: d.Device, Options: d.Options, ID: d.ID, Name: d.Name, Domain: d.Domain, Area: d.Area, Aliases: grant.Aliases, DeviceClass: d.DeviceClass, FeedbackID: d.FeedbackID, ReadOnly: !grant.Control || !d.Controllable, Default: grant.Default}
}

func assistantDevices(rows []assistantDevice, cfg assistantSettings) ([]da.Device, map[string]assistantGrant) {
	grants := make(map[string]assistantGrant, len(cfg.Devices))
	for _, g := range cfg.Devices {
		if !cfg.denied(g.ID) {
			grants[g.ID] = g
		}
	}
	list := make([]da.Device, 0, len(rows))
	for _, row := range rows {
		if d, ok := grants[row.ID]; ok {
			list = append(list, row.matchDevice(d))
		}
	}
	return list, grants
}
