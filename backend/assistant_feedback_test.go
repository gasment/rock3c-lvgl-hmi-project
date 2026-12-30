package main

import (
	"strings"
	"testing"

	da "rock3c_lvgl_hmi/backend/deviceassistant"
)

func TestAssistantShortFeedback(t *testing.T) {
	d := assistantDevice{ID: "switch.fan", Name: "2F主卧-落地扇通断器 Switch", Area: "2楼主卧", Domain: "switch"}
	d.Category = da.Category(d.Domain, "", d.Name, nil)
	w := assistantWorker{devices: map[string]assistantDevice{d.ID: d}}
	r := assistantResult{Request: 88, ID: d.ID, Intent: "off", Status: "ok", Source: "native", Service: "switch.turn_off", readback: "off", Message: "已确认目标状态。关闭" + assistantName(d), Token: "private"}
	e := w.feedback(r)
	if e.State != "落地扇已关闭" || e.Attributes["message"] != r.Message || e.Attributes["device_name"] != d.Name || e.Attributes["area"] != d.Area || e.Attributes["state"] != "off" || e.Attributes["request_id"] != uint64(88) || e.Attributes["token"] != nil {
		t.Fatal(e)
	}
	for status, want := range map[string]string{"sent": "指令已发送，状态待确认", "error": "操作未确认，请检查设备", "confirm": "请在网页确认", "cancelled": "已取消", "expired": "确认已过期"} {
		r.Status = status
		if got := w.feedback(r); got.State != want {
			t.Fatal(status, got)
		}
	}
	for _, tc := range []struct {
		intent, mode string
		data         object
		want         string
	}{
		{"set_temperature", "", object{"temperature": 26.5}, "温度已调至26.5度"},
		{"set_percentage", "", object{"percentage": 60}, "风速已调至60%"},
		{"set_fan_percentage", "", object{"value": 50}, "风速已调至50%"},
		{"set_brightness", "", object{"brightness_pct": 80}, "亮度已调至80%"},
		{"set_hvac_mode", "fan_only", nil, "已切换到送风模式"},
		{"set_fan_mode", "auto", nil, "已切换到自动风"},
		{"select_option", "up_mid", nil, "已设为中上"},
		{"timer_start", "", object{"duration": "01:30:00"}, "已定时1小时30分钟"},
	} {
		got := w.feedback(assistantResult{Status: "ok", Intent: tc.intent, mode: tc.mode, Data: tc.data})
		if got.State != tc.want || len(tc.data) > 0 && got.Attributes["data"] == nil {
			t.Fatal(tc, got)
		}
	}
}

func TestAssistantSpokenQuery(t *testing.T) {
	w := assistantWorker{devices: map[string]assistantDevice{"a": {Category: "吸顶灯"}, "b": {Category: "夜灯"}, "timer": {Domain: "timer"}}}
	tests := []struct {
		targets []assistantTarget
		want    string
	}{
		{[]assistantTarget{{"a", "主卧吸顶灯", "关闭"}}, "已关闭"},
		{[]assistantTarget{{"a", "主卧吸顶灯", "开启"}, {"b", "主卧夜灯", "关闭"}}, "吸顶灯已开启，夜灯已关闭"},
		{[]assistantTarget{{"a", "主卧吸顶灯", "开启"}, {"b", "主卧夜灯", "不可用"}}, "吸顶灯已开启，夜灯不可用"},
		{[]assistantTarget{{"a", "主卧吸顶灯", "开启"}, {"a", "次卧吸顶灯", "关闭"}}, "1个已开启，1个已关闭"},
		{[]assistantTarget{{"timer", "主卧风扇定时", "倒计时中，剩余 00:05:10"}}, "剩余5分钟10秒"},
		{[]assistantTarget{{"s", "书房温度", "23.6℃"}}, "23.6℃"},
	}
	for _, tc := range tests {
		e := w.feedback(assistantResult{Intent: "query", Status: "ok", Targets: tc.targets})
		if e.State != tc.want || len(e.Attributes["targets"].([]any)) != len(tc.targets) {
			t.Fatal(e)
		}
	}
}

func TestAssistantFeedbackWebSeparation(t *testing.T) {
	g := assistantFixture(t)
	h := g.routes()
	assistantHTTP(t, h, "one", "settings", assistantConfig(), 200)
	q := assistantHTTP(t, h, "one", "run", object{"text": "书房温度是多少", "debug": false}, 200)
	e := g.nativeStates()[assistantOutput]
	if !strings.Contains(q.Message, "书房温度") || e.State != "23.6℃" || e.Attributes["message"] != q.Message || e.Attributes["state"] != "23.6" {
		t.Fatal(q, e)
	}
	assistantHTTP(t, h, "one", "run", object{"text": "打开书房台灯", "debug": true}, 200)
	if g.nativeStates()[assistantOutput].Attributes["request_id"] != q.Request {
		t.Fatal("simulation changed sensor")
	}
}
