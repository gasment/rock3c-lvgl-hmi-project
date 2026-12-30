package main

import (
	"strings"
	"testing"
	"time"

	da "rock3c_lvgl_hmi/backend/deviceassistant"
)

func TestAssistantAreaSettings(t *testing.T) {
	g := assistantFixture(t)
	h := g.routes()
	g.mu.Lock()
	g.gpioEntities = map[string]entity{
		"panel.input_gpio3":  {true, object{"friendly_name": "2F主卧-吸顶灯-反馈"}},
		"panel.output_gpio4": {"on", object{"friendly_name": "2F主卧-吸顶灯-控制", "mode": "pulse", "feedback_entity": "panel.input_gpio3"}},
	}
	g.mu.Unlock()
	g.setHAStates("online", []haState{
		{EntityID: "light.night", entity: entity{"off", object{"friendly_name": "二楼主卧夜灯"}}},
		{EntityID: "light.office", entity: entity{"off", object{"friendly_name": "一楼书房台灯"}}},
	})
	cfg := assistantSettings{Enabled: true, Location: da.Location{Floor: "2F", Room: "主卧"}, Devices: []assistantGrant{
		{ID: "panel.input_gpio3"}, {ID: "panel.output_gpio4", Control: true, Default: true}, {ID: "light.night", Control: true}, {ID: "light.office", Control: true},
	}}
	save := func(want int) { t.Helper(); assistantHTTP(t, h, "one", "settings", cfg, want) }
	run := func(text string) assistantResult {
		t.Helper()
		return assistantHTTP(t, h, "one", "run", object{"text": text, "debug": true}, 200)
	}
	save(200)
	for _, text := range []string{"主卧灯现在是否开着", "2楼主卧灯现在是否开着", "灯开着吗"} {
		r := run(text)
		if len(r.Targets) != 2 || r.Status != "ok" || !strings.Contains(r.Message, "开启") || !strings.Contains(r.Message, "关闭") || strings.Contains(r.Message, "反馈") || r.Token != "" || r.ID != "" {
			t.Fatal(r)
		}
	}
	if r := run("二层主卧吸顶灯现在是否开着"); r.ID != "panel.input_gpio3" || r.Status != "ok" {
		t.Fatal(r)
	}
	if r := run("开灯"); r.ID != "panel.output_gpio4" || r.Status != "simulated" || r.Token != "" || r.Service != "switch.turn_on" {
		t.Fatal(r)
	}
	if r := run("关闭所有灯"); r.Status != "rejected" || r.Token != "" {
		t.Fatal(r)
	}
	if g.nativeStates()[assistantOutput].State != "" {
		t.Fatal("simulation published")
	}
	r := assistantHTTP(t, h, "one", "run", object{"text": "所有灯现在开着吗", "debug": false}, 200)
	if len(r.Targets) != 3 || r.Status != "ok" || len(g.nativeStates()[assistantOutput].Attributes["targets"].([]any)) != 3 {
		t.Fatal(r)
	}
	cfg.Blocked = []string{"panel.input_gpio*"}
	save(200)
	if r := run("主卧吸顶灯开着吗"); r.ID != "panel.output_gpio4" || strings.Contains(r.Candidates[0].Detail, "panel.input_gpio3") {
		t.Fatal(r)
	}
	cfg.Blocked = []string{"panel.output_gpio*"}
	save(200)
	if r := run("打开主卧大灯"); r.Status != "rejected" || r.Token != "" {
		t.Fatal(r)
	}
	if r := run("主卧吸顶灯开着吗"); r.ID != "panel.input_gpio3" {
		t.Fatal(r)
	}
	cfg.Devices[0].Default = true
	save(400)
	cfg.Devices[0].Default = false
	cfg.Location.Room = strings.Repeat("长", 31)
	save(400)
}

func TestAssistantTimerPlans(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	active := entity{"active", object{"duration": "0:10:00", "finishes_at": now.Add(5 * time.Minute).Format(time.RFC3339)}}
	paused := entity{"paused", object{"duration": "0:10:00", "remaining": "0:04:05"}}
	idle := entity{"idle", object{"duration": "0:10:00"}}
	for _, tc := range []struct {
		intent        string
		seconds       float64
		before, after entity
		service       string
	}{
		{"timer_start", 0, idle, active, "timer.start"},
		{"timer_start", 600, idle, active, "timer.start"},
		{"timer_pause", 0, active, paused, "timer.pause"},
		{"timer_resume", 0, paused, active, "timer.start"},
		{"timer_cancel", 0, paused, idle, "timer.cancel"},
		{"timer_pause", 0, idle, idle, ""},
		{"timer_resume", 0, active, active, ""},
		{"timer_cancel", 0, idle, idle, ""},
		{"timer_start", 86401, idle, active, ""},
		{"timer_start", 0, entity{"idle", nil}, active, ""},
		{"timer_start", 30, entity{"unavailable", nil}, active, ""},
	} {
		p, err := assistantTimerPlan("定时器", tc.before, tc.intent, tc.seconds)
		if (err != nil) != (tc.service == "") || p.service != tc.service || err == nil && (!p.matches(tc.after) || tc.seconds == 0 && len(p.data) > 0) {
			t.Fatal(tc, p, err)
		}
	}
	if assistantTimerState(active, now) != "倒计时中，剩余 00:05:00" || assistantTimerState(paused, now) != "已暂停，剩余 00:04:05" {
		t.Fatal("timer query")
	}
	p, err := assistantTimerPlan("计时", active, "timer_start", 600)
	if err != nil || p.matches(active) {
		t.Fatal("unchanged finish time matched a restart")
	}
}
