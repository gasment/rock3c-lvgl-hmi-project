package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	da "rock3c_lvgl_hmi/backend/deviceassistant"
)

func assistantFixture(t *testing.T) *gateway {
	t.Helper()
	g := testGateway(t)
	g.mu.Lock()
	g.sessions["one"] = time.Now().Add(time.Hour)
	g.sessions["two"] = time.Now().Add(time.Hour)
	g.mu.Unlock()
	g.setHAStates("online", []haState{
		{EntityID: "sensor.study", entity: entity{"23.6", object{"friendly_name": "书房温度", "unit_of_measurement": "℃"}}},
		{EntityID: "light.study", entity: entity{"off", object{"friendly_name": "书房台灯"}}},
	})
	return g
}

func assistantHTTP(t *testing.T, h http.Handler, user, path string, body any, want int) assistantResult {
	t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
		if path == "settings" {
			method = "PUT"
		}
	}
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "/api/assistant/"+path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: adminCookie, Value: user})
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != want {
		t.Fatalf("%s %d %s", path, out.Code, out.Body)
	}
	if want != 200 {
		return assistantResult{}
	}
	var result assistantResult
	if path == "status" {
		var status struct{ Last assistantResult }
		if err := json.Unmarshal(out.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		return status.Last
	}
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func assistantConfig() assistantSettings {
	return assistantSettings{Enabled: true, Devices: []assistantGrant{
		{ID: "sensor.study"}, {ID: "light.study", Control: true}, {ID: audioTouchEntity, Control: true, Aliases: []string{"按键声音"}},
	}}
}

func assistantWait(t *testing.T, g *gateway, id uint64) assistantResult {
	t.Helper()
	var r assistantResult
	eventually(t, func() bool {
		g.assistant.mu.Lock()
		defer g.assistant.mu.Unlock()
		r = g.assistant.last
		return r.Request >= id
	})
	if r.Request != id {
		t.Fatalf("request %d got %d", id, r.Request)
	}
	input, output := g.nativeStates()[assistantInput], g.nativeStates()[assistantOutput]
	if input.State != "" || output.Attributes["request_id"] != id || output.Attributes["message"] != r.Message || output.State == "" {
		t.Fatal(input, output)
	}
	return r
}

func TestAssistantWeb(t *testing.T) {
	g := assistantFixture(t)
	h := g.routes()
	assistantHTTP(t, h, "", "devices", nil, 401)
	assistantHTTP(t, h, "one", "run", object{"text": "打开书房台灯"}, 409)
	assistantHTTP(t, h, "one", "settings", assistantSettings{Devices: []assistantGrant{{ID: "sensor.study", Control: true}}}, 400)
	assistantHTTP(t, h, "one", "settings", assistantConfig(), 200)
	cmd := object{"text": "打开书房台灯"}
	r := assistantHTTP(t, h, "one", "run", cmd, 200)
	if r.Status != "simulated" || r.Token != "" || r.Service != "light.turn_on" || g.nativeStates()[assistantOutput].State != "" {
		t.Fatal(r)
	}
	r = assistantHTTP(t, h, "one", "run", object{"text": "书房温度是多少", "debug": false}, 200)
	if r.Status != "ok" || !strings.Contains(r.Message, "23.6℃") {
		t.Fatal(r)
	}
	current, _ := g.assistantValue(audioTouchEntity)
	want, text := "on", "打开按键声音"
	if current.State == want {
		want, text = "off", "关闭按键声音"
	}
	control := object{"text": text, "debug": false}
	r = assistantHTTP(t, h, "one", "run", control, 200)
	if r.Status != "confirm" || r.Token == "" || r.ID != audioTouchEntity {
		t.Fatal(r)
	}
	if v, _ := g.assistantValue(r.ID); v.State == want {
		t.Fatal("executed before confirmation")
	}
	if assistantHTTP(t, h, "two", "status", nil, 200).Token != "" || assistantHTTP(t, h, "one", "status", nil, 200).Token != r.Token {
		t.Fatal("session isolation")
	}
	confirm := object{"token": r.Token}
	if q := assistantHTTP(t, h, "two", "confirm", confirm, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
	if q := assistantHTTP(t, h, "one", "confirm", confirm, 200); q.Status != "ok" || len(q.Steps) < 3 {
		t.Fatal(q)
	}
	if v, _ := g.assistantValue(r.ID); v.State != want {
		t.Fatal(v)
	}
	if q := assistantHTTP(t, h, "one", "confirm", confirm, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
	r = assistantHTTP(t, h, "one", "run", control, 200)
	cfg := assistantConfig()
	cfg.Devices[2].Control = false
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	if q := assistantHTTP(t, h, "one", "confirm", object{"token": r.Token}, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
	if q := assistantHTTP(t, h, "one", "run", control, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
}

func TestAssistantRepeatedInput(t *testing.T) {
	g := assistantFixture(t)
	assistantHTTP(t, g.routes(), "one", "settings", assistantConfig(), 200)
	write := func(s string) {
		t.Helper()
		if err := g.scheduleCommand(t.Context(), assistantInput, "text.set_value", object{"value": s}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 10; i++ {
		write("书房温度是多少")
	}
	write("")
	write("  ")
	if r := assistantWait(t, g, 10); r.Status != "ok" {
		t.Fatal(r)
	}
	for i := uint64(11); i <= 12; i++ {
		write("打开按键声音")
		if r := assistantWait(t, g, i); r.Status != "ok" || r.Source != "entity" || r.Token != "" {
			t.Fatal(r)
		}
	}
	for i, msg := range []string{"取消", "确认 1234"} {
		write(msg)
		if r := assistantWait(t, g, uint64(13+i)); r.Status != "rejected" {
			t.Fatal(r)
		}
	}
	if err := g.localCommand(assistantOutput, "text.set_value", object{"value": "x"}); err == nil {
		t.Fatal("writable sensor")
	}
}

func TestAssistantNativeRepeat(t *testing.T) {
	g := assistantFixture(t)
	assistantHTTP(t, g.routes(), "one", "settings", assistantConfig(), 200)
	if err := g.native.saveEntityExposure([]string{assistantInput, assistantOutput}); err != nil {
		t.Fatal(err)
	}
	key := randomBytes(32)
	if err := g.native.configure(settings{NativeEnabled: true, NativeKey: base64.StdEncoding.EncodeToString(key)}); err != nil {
		t.Fatal(err)
	}
	peer, err := connectNative(g.native.listener.Addr().String(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.conn.Close()
	peer.conn.SetDeadline(time.Now().Add(5 * time.Second))
	send := func(kind uint16, b proto) {
		if err := peer.send(kind, b); err != nil {
			t.Fatal(err)
		}
	}
	read := func(kind uint16) packet {
		t.Helper()
		p, err := peer.read()
		if err != nil || p.kind != kind {
			t.Fatalf("expected %d got %d %v", kind, p.kind, err)
		}
		return p
	}
	send(helloRequest, nil)
	read(helloResponse)
	send(listRequest, nil)
	if !bytes.Contains(read(listText).payload, proto(nil).num(9, assistantMaxText)) {
		t.Fatal("text limit")
	}
	read(listTextSensor)
	read(listDone)
	send(subscribeStates, nil)
	read(stateText)
	read(stateTextSensor)
	items := nativeCatalog(g.entityCatalog(), map[string]bool{assistantInput: true})
	payload := proto(nil).fixed(1, items[0].key).str(2, "书房温度是多少")
	for i := 1; i <= 2; i++ {
		send(textCommand, payload)
		received, blank := false, false
		for !received || !blank {
			msg, err := peer.read()
			if err != nil {
				t.Fatal(err)
			}
			if msg.kind == stateTextSensor && bytes.Contains(msg.payload, []byte("23.6℃")) {
				if bytes.Contains(msg.payload, []byte("书房温度")) {
					t.Fatal("ESPHome feedback included the full device name")
				}
				received = true
			}
			if msg.kind == stateText {
				blank = !bytes.Contains(msg.payload, []byte("书房"))
			}
		}
		if r := assistantWait(t, g, uint64(i)); r.Status != "ok" || r.Source != "native" {
			t.Fatal(r)
		}
	}
	for range 5 {
		send(textCommand, payload)
	}
	for received := 0; received < 5; {
		msg, err := peer.read()
		if err != nil {
			t.Fatal(err)
		}
		if msg.kind == stateTextSensor && bytes.Contains(msg.payload, []byte("23.6℃")) {
			if bytes.Contains(msg.payload, []byte("书房温度")) {
				t.Fatal("ESPHome feedback included the full device name")
			}
			received++
		}
	}
	assistantWait(t, g, 7)
	send(textCommand, proto(nil).fixed(1, items[0].key).str(2, "打开按键声音"))
	if r := assistantWait(t, g, 8); r.Source != "native" || r.Status != "ok" || r.Token != "" {
		t.Fatal(r)
	}
}

func TestAssistantBlocklist(t *testing.T) {
	g := assistantFixture(t)
	h := g.routes()
	cfg := assistantConfig()
	cfg.Devices[1].Aliases = []string{"阅览灯"}
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	run := func(text string) assistantResult {
		return assistantHTTP(t, h, "one", "run", object{"text": text, "debug": false}, 200)
	}
	p := run("打开阅览灯")
	if p.Status != "confirm" {
		t.Fatal(p)
	}
	cfg.Blocked = []string{" LIGHT.st* ", "light.st*", "*.study", "panel.output_gpio*"}
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	if q := assistantHTTP(t, h, "one", "confirm", object{"token": p.Token}, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
	for _, text := range []string{"打开阅览灯", "打开书房台灯", "书房温度是多少"} {
		r := run(text)
		if r.Status != "rejected" || len(r.Candidates) != 0 || r.ID != "" || !strings.Contains(r.Message, "黑名单") {
			t.Fatal(r)
		}
	}
	if r := run("打开按键声音"); r.Status != "confirm" {
		t.Fatal(r)
	}
	cfg.Blocked = []string{"*"}
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	if r := run("打开按键声音"); r.Status != "rejected" {
		t.Fatal(r)
	}
	for _, pattern := range []string{"switch.", "*.abc?", "light.[]", "bad", "*.*.*", ""} {
		cfg.Blocked = []string{pattern}
		assistantHTTP(t, h, "one", "settings", cfg, 400)
	}
}

func TestAssistantHAConfirmation(t *testing.T) {
	g := assistantFixture(t)
	var calls atomic.Int32
	var upgrade websocket.Upgrader
	ha := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		ws, err := upgrade.Upgrade(out, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.WriteJSON(object{"type": "auth_required"})
		var auth object
		if ws.ReadJSON(&auth) != nil {
			return
		}
		ws.WriteJSON(object{"type": "auth_ok"})
		for {
			var q object
			if ws.ReadJSON(&q) != nil {
				return
			}
			reply := object{"type": "result", "id": q["id"], "success": true}
			switch q["type"] {
			case "get_states":
				reply["result"] = []object{
					{"entity_id": "light.study", "state": "off", "attributes": object{"friendly_name": "书房台灯"}},
					{"entity_id": "climate.room", "state": "off", "attributes": object{"friendly_name": "二楼主卧空调", "hvac_modes": []string{"cool", "heat", "fan_only", "dry", "auto", "off"}, "fan_modes": []string{"auto", "low", "medium", "high", "silent", "full"}}},
					{"entity_id": "select.wind", "state": "off", "attributes": object{"friendly_name": "上下风向", "options": []string{"up", "up_mid", "middle", "down_mid", "down", "off"}}},
					{"entity_id": "number.ac_fan_speed", "state": "102", "attributes": object{"friendly_name": "二楼主卧空调 风速百分比", "min": 1, "max": 100, "step": 1}},
					{"entity_id": "timer.fan", "state": "idle", "attributes": object{"friendly_name": "2F主卧-落地扇-定时", "duration": "00:10:00"}},
				}
			case "config/entity_registry/list_for_display":
				var records []object
				for _, eid := range []string{"climate.room", "select.wind", "number.ac_fan_speed"} {
					records = append(records, object{"ei": eid, "di": "dev"})
				}
				reply["result"] = object{"entities": records}
			case "config/device_registry/list":
				reply["result"] = []object{{"id": "dev", "name": "二楼主卧空调"}}
			case "config/area_registry/list":
				reply["result"] = []object{}
			case "call_service":
				calls.Add(1)
				target, _ := q["target"].(map[string]any)
				data, _ := q["service_data"].(map[string]any)
				if q["domain"] == "climate" {
					reply["success"] = target["entity_id"] == "climate.room" && (q["service"] == "set_hvac_mode" && data["hvac_mode"] == "fan_only" || q["service"] == "set_fan_mode" && data["fan_mode"] == "auto")
				} else if q["domain"] == "number" {
					reply["success"] = target["entity_id"] == "number.ac_fan_speed" && q["service"] == "set_value" && data["value"] == float64(50)
				} else if q["domain"] == "select" {
					reply["success"] = target["entity_id"] == "select.wind" && q["service"] == "select_option" && data["option"] == "up_mid"
				} else if q["domain"] == "timer" {
					reply["success"] = target["entity_id"] == "timer.fan" && q["service"] == "start" && data["duration"] == "00:30:00"
				} else if target["entity_id"] != "light.study" || q["domain"] != "light" || q["service"] != "turn_on" || data["brightness_pct"] != float64(60) {
					reply["success"] = false
				}
			case "subscribe_events":
			default:
				reply["success"] = false
			}
			if ws.WriteJSON(reply) != nil {
				return
			}
			if q["type"] != "call_service" {
				continue
			}
			event := func(id, state string, attrs object) {
				ws.WriteJSON(object{"type": "event", "id": 1, "event": object{"data": object{"entity_id": id, "new_state": object{"state": state, "attributes": attrs}}}})
			}
			if q["domain"] == "climate" {
				event("climate.room", "fan_only", object{"friendly_name": "二楼主卧空调", "hvac_modes": []string{"cool", "heat", "fan_only", "dry", "auto", "off"}, "fan_modes": []string{"auto", "low", "medium", "high", "silent", "full"}, "fan_mode": "auto"})
			} else if q["domain"] == "select" {
				event("select.wind", "up_mid", object{"friendly_name": "上下风向", "options": []string{"up", "up_mid", "middle", "down_mid", "down", "off"}})
			} else if q["domain"] == "number" {
				event("number.ac_fan_speed", "50", object{"friendly_name": "二楼主卧空调 风速百分比", "min": 1, "max": 100, "step": 1})
			} else if q["domain"] == "timer" {
				event("timer.fan", "active", object{"friendly_name": "2F主卧-落地扇-定时", "duration": "00:30:00", "finishes_at": time.Now().Add(30 * time.Minute).Format(time.RFC3339)})
			} else {
				event("light.study", "on", object{"friendly_name": "书房台灯", "brightness": 153})
			}
		}
	}))
	defer ha.Close()
	addr, _ := normalHAURL(ha.URL)
	g.ha.configure(addr, "test")
	defer g.ha.configure("", "")
	eventually(t, func() bool { return g.ha.activeSession() != nil })
	h := g.routes()
	cfg := assistantSettings{Enabled: true, Devices: []assistantGrant{{ID: "light.study", Control: true}}}
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	submit := func(owner, text string, seq uint64) assistantResult {
		t.Helper()
		if err := g.assistantSubmit(owner, text); err != nil {
			t.Fatal(err)
		}
		return assistantWait(t, g, seq)
	}
	r := assistantHTTP(t, h, "one", "run", object{"text": "书房台灯亮度调到六成", "debug": false}, 200)
	if r.Status != "confirm" || r.Token == "" || calls.Load() != 0 {
		t.Fatal(r)
	}
	if q := assistantHTTP(t, h, "one", "confirm", object{"token": r.Token}, 200); q.Status != "ok" || calls.Load() != 1 {
		t.Fatal(q)
	}
	if q := submit("native:a", "书房台灯亮度调到六成", 3); q.Status != "ok" || calls.Load() != 2 || q.Token != "" {
		t.Fatal(q)
	}
	cfg.Blocked = []string{"light.*"}
	cfg.Devices = append(cfg.Devices, assistantGrant{ID: "timer.fan", Control: true}, assistantGrant{ID: "climate.room", Control: true}, assistantGrant{ID: "select.wind", Control: true})
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	if q := submit("native:a", "书房台灯亮度调到六成", 4); q.Status != "rejected" || calls.Load() != 2 {
		t.Fatal(q)
	}
	if q := submit("native:a", "主卧风扇定时30分钟", 5); q.Status != "ok" || q.Service != "timer.start" || calls.Load() != 3 {
		t.Fatal(q)
	}
	if q := submit("native:a", "主卧风扇定时还剩多久", 6); q.Status != "ok" || !strings.Contains(q.Message, "剩余") || calls.Load() != 3 {
		t.Fatal(q)
	}
	if q := submit("native:a", "空调风速百分之五十", 7); q.Status != "rejected" || calls.Load() != 3 {
		t.Fatal(q)
	}
	cfg.Devices = append(cfg.Devices, assistantGrant{ID: "number.ac_fan_speed", Control: true})
	assistantHTTP(t, h, "one", "settings", cfg, 200)
	for i, tc := range []struct{ text, service string }{
		{"空调调到送风模式", "climate.set_hvac_mode"}, {"空调自动风", "climate.set_fan_mode"}, {"空调风速百分之五十", "number.set_value"}, {"空调上下风向调到中上", "select.select_option"},
	} {
		n := int32(i + 3)
		sim := assistantHTTP(t, h, "one", "run", object{"text": tc.text, "debug": true}, 200)
		if sim.Status != "simulated" || sim.Service != tc.service || calls.Load() != n {
			t.Fatal(tc, sim)
		}
		if q := submit("entity", tc.text, sim.Request+1); q.Status != "ok" || q.Service != tc.service || q.Token != "" || calls.Load() != n+1 {
			t.Fatal(tc, q)
		}
	}

	pending := assistantHTTP(t, h, "one", "run", object{"text": "空调上下风向调到中上", "debug": false}, 200)
	if pending.Status != "confirm" || pending.Token == "" || calls.Load() != 7 {
		t.Fatal(pending)
	}
	g.updateHAState("select.wind", &haState{EntityID: "select.wind", entity: entity{"off", object{"friendly_name": "上下风向", "options": []any{"middle", "off"}}}})
	if q := assistantHTTP(t, h, "one", "confirm", object{"token": pending.Token}, 200); q.Status != "rejected" || calls.Load() != 7 {
		t.Fatal(q)
	}
	if q := assistantHTTP(t, h, "one", "run", object{"text": "上下风向调到中上"}, 200); q.Status != "rejected" {
		t.Fatal(q)
	}
	pending = assistantHTTP(t, h, "one", "run", object{"text": "空调自动风", "debug": false}, 200)
	if pending.Status != "confirm" || pending.Token == "" || calls.Load() != 7 {
		t.Fatal(pending)
	}
	if q := submit("native:a", "空调调到送风模式", pending.Request+1); q.Status != "ok" || calls.Load() != 8 {
		t.Fatal(q)
	}
	if q := assistantHTTP(t, h, "one", "confirm", object{"token": pending.Token}, 200); q.Status != "rejected" || calls.Load() != 8 {
		t.Fatal(q)
	}
}

func TestAssistantConstraints(t *testing.T) {
	for _, id := range []string{assistantInput, assistantOutput, "panel.ai_assistant", "panel.system_reboot", "lock.front", "sensor.a"} {
		cfg := assistantSettings{Devices: []assistantGrant{{ID: id, Control: true}}}
		if cfg.validate() == nil {
			t.Fatal(id)
		}
	}
	for _, tc := range []struct {
		domain, intent string
		value          float64
		valid          bool
		attrs          object
	}{
		{"climate", "set_temperature", 24.5, true, object{"min_temp": 17, "max_temp": 30, "target_temp_step": .5, "temperature": 24.5}},
		{"climate", "set_temperature", 31, false, object{"min_temp": 17, "max_temp": 30}},
		{"climate", "set_temperature", 23.1, false, object{"min_temp": 17, "max_temp": 30, "target_temp_step": .5}},
		{"light", "set_brightness", 70, true, object{"brightness": 179}},
		{"light", "set_brightness", 70, false, object{"supported_color_modes": []any{"onoff"}}},
		{"light", "on", 0, false, object{"entity_id": []any{"light.secret"}}},
		{"fan", "set_percentage", 50, true, object{"percentage": 50}},
		{"fan", "set_percentage", 120, false, nil},
		{"switch", "set_temperature", 30, false, nil},
	} {
		d := assistantDevice{ID: tc.domain + ".test", Domain: tc.domain, Controllable: true}
		v := entity{"on", tc.attrs}
		plan, err := assistantPlanFor(d, assistantGrant{ID: d.ID, Control: true}, v, tc.intent, tc.value, "")
		if (err == nil) != tc.valid || tc.valid && !plan.matches(v) {
			t.Fatal(tc, plan, err)
		}
	}
}

// The board fixture creates no listeners or hardware providers and never
// calls openGateway. It exercises the native model and in-memory fixtures only.
func TestAssistantBoard(t *testing.T) {
	dir := os.Getenv("DEVICE_ASSISTANT_MODEL_DIR")
	if dir == "" {
		t.Skip("RK3566 isolated fixture")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g := &gateway{data: t.TempDir(), haState: "online", remote: map[string]entity{"light.desk": {"off", object{"friendly_name": "书房台灯"}}, "sensor.study": {"23.6", object{"friendly_name": "书房温度", "unit_of_measurement": "℃"}}}}
	a := &g.assistant
	a.ctx, a.jobs, a.wake = ctx, make(chan assistantJob, 16), make(chan struct{}, 1)
	g.replaceAssistant(assistantSettings{Enabled: true, NPU: true, Devices: []assistantGrant{{ID: "light.desk", Control: true}, {ID: "sensor.study"}}}, "")
	w := &assistantWorker{g: g, index: da.NewIndex(), modelDir: dir}
	defer w.closeModel()
	w.update()
	if a.engine != "npu" {
		t.Fatalf("%s %s", a.engine, a.warning)
	}
	for i, text := range []string{"书房温度是多少", "书房温度是多少", "打开书房台灯", "不要打开书房台灯"} {
		if err := g.assistantSubmit("web:test", text); err != nil {
			t.Fatal(err)
		}
		r := w.handle(<-a.jobs)
		if r.Status != []string{"ok", "ok", "confirm", "rejected"}[i] || r.Request != uint64(i+1) || a.input.State != "" {
			t.Fatal(r)
		}
		t.Logf("request=%d state=%s id=%s", r.Request, r.Status, r.ID)
	}
	r := w.handle(assistantJob{owner: "web:test", ctx: ctx, seq: 5, revision: a.revision, debug: true, text: "请帮我打开书房台灯"})
	if r.Status != "simulated" || a.last.Request != 4 {
		t.Fatal(fmt.Sprint(r))
	}
	cfg := a.cfg
	cfg.Blocked = []string{"light.*"}
	g.replaceAssistant(cfg, "")
	w.update()
	if err := g.assistantSubmit("native:test", "打开书房台灯"); err != nil {
		t.Fatal(err)
	}
	r = w.handle(<-a.jobs)
	if r.Status != "rejected" || len(r.Candidates) != 0 || a.indexed != 1 {
		t.Fatal(r)
	}
	t.Log("blocked light.* excluded; exact name rejected before semantic retrieval")
}
