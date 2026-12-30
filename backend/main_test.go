package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/flynn/noise"
	"github.com/gorilla/websocket"
)

func testGateway(t *testing.T) *gateway {
	t.Helper()
	data := t.TempDir()
	salt := "23969ab136d5a2bfa4d1a22560fd34a4"
	hash, err := passwordHash("integration-password", salt)
	if err != nil {
		t.Fatal(err)
	}
	if err = writeJSON(filepath.Join(data, "account.json"), account{"admin", salt, hash}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	g, err := openGateway(ctx, data, t.TempDir(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.native.close)
	return g
}

func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("等待状态更新超时")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestGatewayWithoutPanel(t *testing.T) {
	g := testGateway(t)
	server := httptest.NewServer(g.routes())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	call := func(method, path string, value any, want int) []byte {
		t.Helper()
		payload, _ := json.Marshal(value)
		req, _ := http.NewRequest(method, server.URL+path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, response.StatusCode, want, body)
		}
		return body
	}
	call("GET", "/api/panel", nil, 401)
	call("POST", "/api/panel", object{"action": "restart"}, 401)
	req, _ := http.NewRequest("GET", server.URL+"/api/panel", nil)
	req.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 401 {
		t.Fatal("display credential reached panel management")
	}
	call("POST", "/api/login", object{"username": "admin", "password": "integration-password"}, 200)
	call("GET", "/panel?edit=1", nil, http.StatusNotFound)
	call("GET", "/api/qt/status", nil, http.StatusNotFound)
	body := call("GET", "/api/panel", nil, http.StatusOK)
	var panel map[string]string
	if err := json.Unmarshal(body, &panel); err != nil || panel["state"] != "pending" || panel["platform"] != "lvgl" {
		t.Fatalf("panel status: %s, %v", body, err)
	}
	layout := emptyProject()
	call("PUT", "/api/layout", layout, 200)
	call("PUT", "/api/layout", layout, 409)
	var disk project
	if err := readJSON(filepath.Join(g.data, "layout.json"), &disk); err != nil || disk.Revision != 1 {
		t.Fatalf("layout disk revision %d: %v", disk.Revision, err)
	}

	cfg := call("PUT", "/api/settings", object{"ha_url": "", "ha_token": "", "native_enabled": true}, 200)
	if !bytes.Contains(cfg, []byte("listening")) || bytes.Contains(cfg, []byte("\"ha_token\"")) {
		t.Fatalf("API settings: %s", cfg)
	}
	call("PUT", "/api/settings", object{"native_enabled": false}, 200)

}

func TestHomeAssistant(t *testing.T) {
	g := testGateway(t)
	var upgrader websocket.Upgrader
	ha := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteJSON(object{"type": "auth_required"})
		var req object
		if ws.ReadJSON(&req) != nil || req["access_token"] != "test-token" {
			return
		}
		_ = ws.WriteJSON(object{"type": "auth_ok"})
		for {
			req = object{}
			if ws.ReadJSON(&req) != nil {
				return
			}
			reply := object{"type": "result", "id": req["id"], "success": true}
			if req["type"] == "get_states" {
				reply["result"] = []object{{"entity_id": "light.test", "state": "off", "attributes": object{}}}
			}
			if req["type"] == "call_service" {
				target, ok := req["target"].(map[string]any)
				if !ok || req["domain"] != "light" || req["service"] != "turn_on" || target["entity_id"] != "light.test" {
					reply["success"] = false
				}
			}
			if ws.WriteJSON(reply) != nil {
				return
			}
			if req["type"] == "call_service" && reply["success"] == true {
				_ = ws.WriteJSON(object{"type": "event", "id": 1, "event": object{"data": object{"entity_id": "light.test", "new_state": object{"state": "on", "attributes": object{}}}}})
			}
		}
	}))
	defer ha.Close()
	addr, _ := normalHAURL(ha.URL)
	g.ha.configure(addr, "test-token")
	defer g.ha.configure("", "")
	state := func() any { g.mu.Lock(); defer g.mu.Unlock(); return g.remote["light.test"].State }
	eventually(t, func() bool { return state() == "off" })
	if got := g.snapshot()["entities"].(map[string]entity)[haConnectedEntity].State; got != true {
		t.Fatalf("HA bool: %v", got)
	}
	t.Run("preview gesture", func(t *testing.T) {
		p := dynamicProject(t, "label", "entity: light.test\ntext: Lamp\ntap_action: {action: perform-action, perform_action: light.turn_on}")
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		d := g.openActionDraft(httptest.NewRequest("POST", "/", nil), p, &streamData{draft: &p}, make(chan struct{}, 1))
		defer g.closeActionDraft(d)
		post := func(handler http.HandlerFunc, body object) string {
			body["draft"] = d.id
			raw, _ := json.Marshal(body)
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest("POST", "/", bytes.NewReader(raw)))
			if w.Code != 200 {
				t.Fatal(w.Body)
			}
			return w.Body.String()
		}
		if !strings.Contains(post(g.previewAction, object{"widget": "target", "event": "tap"}), "模拟") {
			t.Fatal("expected simulated call")
		}
		post(g.previewDevices, object{"allow": true})
		post(g.previewAction, object{"widget": "target", "event": "tap", "deviceKey": d.deviceKey})
		eventually(t, func() bool { return state() == "on" })
	})
	if err := g.ha.call(context.Background(), "light.test", "light.turn_on", nil, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return state() == "on" })
	prog := automationProgram{automationRule: automationRule{Entity: "light.test", Scope: "device"}}
	if err := compileActionList(&prog, []object{
		{"action": "perform-action", "perform_action": "light.turn_on"},
		{"action": "call-service", "service": "light.turn_off"},
		{"action": "set-css-variable", "variable": "--unreachable", "value": true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := actionTestRun(t, g, prog); err == nil || !strings.Contains(err.Error(), "第 2 步") {
		t.Fatal(err)
	}
	if _, ok := g.automationValues["--unreachable"]; ok {
		t.Fatal("continued after HA failure")
	}
}

func connectNative(address string, key []byte) (*nativePeer, error) {
	return connectNamedNative(address, key, "rock3c-lvgl-hmi")
}

func connectNamedNative(address string, key []byte, expectedName string) (*nativePeer, error) {
	conn, err := net.DialTimeout("tcp", address, 3*time.Second)
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			conn.Close()
		}
	}()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	p := &nativePeer{conn: conn}
	if err = p.writeFrame(nil); err != nil {
		return nil, err
	}
	hello, err := p.frame(256)
	if err != nil || !bytes.HasPrefix(hello, []byte("\x01"+expectedName+"\x00")) {
		return nil, errors.New("server hello")
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256), Initiator: true,
		Pattern: noise.HandshakeNN, PresharedKey: key, PresharedKeyPlacement: 0, Prologue: []byte("NoiseAPIInit\x00\x00"),
	})
	if err != nil {
		return nil, err
	}
	challenge, _, _, err := hs.WriteMessage([]byte{0}, nil)
	if err != nil {
		return nil, err
	}
	if err = p.writeFrame(challenge); err != nil {
		return nil, err
	}
	reply, err := p.frame(256)
	if err != nil {
		return nil, err
	}
	if len(reply) == 0 || reply[0] != 0 {
		return nil, errors.New("Noise rejected")
	}
	_, tx, rx, err := hs.ReadMessage(nil, reply[1:])
	if err != nil {
		return nil, err
	}
	p.rx, p.tx = rx, tx
	ready = true
	return p, nil
}

func TestNativeAPI(t *testing.T) {
	g := testGateway(t)
	g.system = map[string]entity{gpuTemperatureEntity: temperatureReading(map[string]float64{"gpu-thermal": 41.9}, "gpu-thermal")}
	board := t.TempDir()
	for name, value := range map[string]string{"max_brightness": "50", "brightness": "25", "bl_power": "0"} {
		if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g.hw.setPath(board)
	g.refreshHardware()
	var exposed []string
	for _, item := range legacyPanelEntities {
		exposed = append(exposed, item.binding)
	}
	if err := g.native.saveEntityExposure(exposed); err != nil {
		t.Fatal(err)
	}
	key := randomBytes(32)
	if err := g.native.configure(settings{NativeEnabled: true, NativeKey: base64.StdEncoding.EncodeToString(key)}); err != nil {
		t.Fatal(err)
	}
	address := g.native.listener.Addr().String()
	if bad, err := connectNative(address, make([]byte, 32)); err == nil {
		bad.conn.Close()
		t.Fatal("wrong PSK accepted")
	}
	client, err := connectNative(address, key)
	if err != nil {
		t.Fatal(err)
	}
	defer client.conn.Close()
	send := func(kind uint16, data proto) {
		t.Helper()
		if err := client.send(kind, data); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want uint16) packet {
		t.Helper()
		reply, err := client.read()
		if err != nil || reply.kind != want {
			t.Fatalf("want %d got %d, %v", want, reply.kind, err)
		}
		return reply
	}
	send(helloRequest, proto(nil).str(1, "integration test").num(2, 1).num(3, 10))
	read(helloResponse)
	connected := func() bool { return g.snapshot()["entities"].(map[string]entity)[nativeConnectedEntity].State == true }
	eventually(t, connected)
	send(infoRequest, nil)
	if reply := read(infoResponse); !bytes.Contains(reply.payload, []byte("rock3c-lvgl-hmi")) {
		t.Fatal("no device identity")
	}
	send(listRequest, nil)
	for index, kind := range []uint16{listSensor, listSensor, listSensor, listSensor, listSensor, listSensor, listBinarySensor, listBinarySensor, listBinarySensor, listSwitch, listLight, listSelect, listNumber, listSwitch, listSelect, listSelect, listText, listText, listNumber, listDone} {
		reply := read(kind)
		if kind == listText && !bytes.HasSuffix(reply.payload, proto(nil).num(11, 0)) {
			t.Fatalf("time entity did not advertise plain text mode: %x", reply.payload)
		}
		if kind == listBinarySensor {
			expect := []struct{ id, class string }{
				{"occupancy", "occupancy"}, {"moving_target", "motion"}, {"still_target", "occupancy"},
			}[index-6]
			if !bytes.Contains(reply.payload, proto(nil).str(1, expect.id)) ||
				!bytes.Contains(reply.payload, proto(nil).str(5, expect.class)) {
				t.Fatalf("radar binary sensor metadata = %x", reply.payload)
			}
		}
		if kind == listSensor {
			want := []struct{ id, unit, class string }{
				{"cpu_usage", "%", ""}, {"illuminance", "lx", "illuminance"},
				{"temperature", "°C", "temperature"}, {"humidity", "%", "humidity"},
				{"cpu_temperature", "°C", "temperature"}, {"gpu_temperature", "°C", "temperature"},
			}[index]
			if !bytes.Contains(reply.payload, proto(nil).str(1, want.id)) ||
				!bytes.Contains(reply.payload, proto(nil).str(6, want.unit)) ||
				!bytes.Contains(reply.payload, proto(nil).str(9, want.class)) {
				t.Fatalf("Sensor %s metadata is incorrect: %x", want.id, reply.payload)
			}
		}
	}
	send(subscribeStates, nil)
	for index, kind := range []uint16{stateSensor, stateSensor, stateSensor, stateSensor, stateSensor, stateSensor, stateBinarySensor, stateBinarySensor, stateBinarySensor, stateSwitch, stateLight, stateSelect, stateNumber, stateSwitch, stateSelect, stateSelect, stateText, stateText, stateNumber} {
		reply := read(kind)
		if index == 4 && !bytes.Equal(reply.payload, proto(nil).fixed(1, 17).float(2, 0).boolean(3, true)) {
			t.Fatalf("CPU temperature unavailable state = %x", reply.payload)
		}
		if index == 5 && !bytes.Equal(reply.payload, proto(nil).fixed(1, 18).float(2, 41.9)) {
			t.Fatalf("GPU temperature state = %x", reply.payload)
		}
		if kind == stateBinarySensor && !bytes.Equal(reply.payload, proto(nil).fixed(1, uint32(19+index-6)).boolean(3, true)) {
			t.Fatalf("disabled radar binary sensor state = %x", reply.payload)
		}
	}
	sensor := &g.radarSensor
	sensor.mu.Lock()
	config := sensor.config
	config.Source, config.TestMoving = "test", true
	err = g.saveRadarLocked(config)
	sensor.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for key := uint32(19); key <= 21; key++ {
		if reply := read(stateBinarySensor); !bytes.Equal(reply.payload, proto(nil).fixed(1, key).boolean(2, key != 21)) {
			t.Fatalf("radar binary sensor %d state = %x", key, reply.payload)
		}
	}
	read(stateSwitch)
	send(switchCommand, proto(nil).fixed(1, 22).boolean(2, true))
	if reply := read(stateSwitch); !bytes.Equal(reply.payload, proto(nil).fixed(1, 22).boolean(2, true)) {
		t.Fatalf("radar Bluetooth command did not enable test switch: %x", reply.payload)
	}
	send(lightCommand, proto(nil).fixed(1, backlightLightKey).boolean(2, true).boolean(3, true).boolean(4, true).float(5, 0.8))
	read(stateLight)
	send(lightCommand, proto(nil).fixed(1, backlightLightKey).boolean(2, true))
	read(stateLight)
	brightness, _ := os.ReadFile(filepath.Join(board, "brightness"))
	power, _ := os.ReadFile(filepath.Join(board, "bl_power"))
	if strings.TrimSpace(string(brightness)) != "40" || strings.TrimSpace(string(power)) != "4" {
		t.Fatalf("backlight values %s / %s", brightness, power)
	}
	send(selectCommand, proto(nil).fixed(1, 10).str(2, "auto"))
	read(stateSelect)
	send(numberCommand, proto(nil).fixed(1, 11).float(2, 30))
	read(stateNumber)
	send(switchCommand, proto(nil).fixed(1, 12).boolean(2, true))
	read(stateSwitch)
	if got := g.nativeStates(); got[brightnessModeEntity].State != "auto" || got[idleTimeoutEntity].State != 30 || got[wakeRadarEntity].State != "on" {
		t.Fatalf("ESPHome backlight settings: %+v", got)
	}
	send(selectCommand, proto(nil).fixed(1, themeModeKey).str(2, "dark"))
	read(stateSelect)
	send(textCommand, proto(nil).fixed(1, darkStartKey).str(2, "0800"))
	read(stateText)
	send(numberCommand, proto(nil).fixed(1, darkThresholdKey).float(2, 99999))
	read(stateNumber)
	if got := g.nativeStates(); got[themeModeEntity].State != "dark" || got[darkStartEntity].State != "0800" || got[darkThresholdEntity].State != float64(99999) {
		t.Fatalf("ESPHome display states: %+v", got)
	}
	client.conn.Close()
	eventually(t, func() bool { return !connected() })
}

func TestKernelVersionEntity(t *testing.T) {
	g := testGateway(t)
	raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		t.Fatal(err)
	}
	value := g.snapshot()["entities"].(map[string]entity)[kernelVersionEntity]
	if want := strings.TrimSpace(string(raw)); value.State != want || want == "" {
		t.Fatalf("kernel version entity = %q, want %q", value.State, want)
	}
}

func TestCSSVariablePersistence(t *testing.T) {
	g := testGateway(t)
	server := httptest.NewServer(g.routes())
	defer server.Close()

	save := func(payload string, authenticated bool, want int) cssVariableState {
		t.Helper()
		req, err := http.NewRequest("POST", server.URL+"/api/css-variables", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("CSS save: status %d, want %d", response.StatusCode, want)
		}
		var saved cssVariableState
		if want == http.StatusOK {
			if err := json.NewDecoder(response.Body).Decode(&saved); err != nil {
				t.Fatal(err)
			}
		}
		return saved
	}

	save(`{"name":"--setting-item-selected", "value":"network"}`, false, http.StatusUnauthorized)
	save(`{"name":"invalid", "value":"network"}`, true, http.StatusBadRequest)
	save(`{"name":"--setting-item-selected"}`, true, http.StatusBadRequest)
	written := save(`{"name":"--setting-item-selected", "value":"network"}`, true, http.StatusOK)
	if written.Values["--setting-item-selected"] != "network" || written.Revision != 1 {
		t.Fatalf("saved: %+v", written)
	}
	reopened, err := openGateway(context.Background(), g.data, g.dist, "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.snapshot()["css_variables"].(cssVariableState); got.Values["--setting-item-selected"] != "network" {
		t.Fatalf("restored: %+v", got)
	}
	removed := save(`{"name":"--setting-item-selected", "value":null}`, true, http.StatusOK)
	if len(removed.Values) != 0 || removed.Revision != 2 {
		t.Fatalf("removal: %+v", removed)
	}
}

func TestSystemEntities(t *testing.T) {
	if used, ok := usedMemoryMB("MemTotal: 2097152 kB\nMemAvailable: 1048576 kB\n"); !ok || used != 1074 {
		t.Fatalf("used memory = %v MB, valid = %v", used, ok)
	}
	routes := "eth0 00000000 01000000 0003 0 0 100 00000000\n" +
		"eth1 00000000 02000000 0003 0 0 10 00000000\n" +
		"reject 00000000 02000000 0201 0 0 0 00000000\n"
	if iface := defaultInterfaceName(routes); iface != "eth1" {
		t.Fatalf("default interface = %q", iface)
	}

	g := testGateway(t)
	g.refreshSystem()
	entities := g.snapshot()["entities"].(map[string]entity)
	if got := entities[memoryUsedEntity]; got.Attributes["unit_of_measurement"] != "MB" {
		t.Fatalf("memory entity = %+v", got)
	}
	if got := entities[diskUsedEntity]; got.Attributes["unit_of_measurement"] != "GB" || got.State == "unavailable" {
		t.Fatalf("disk entity = %+v", got)
	}
	for _, id := range []string{cpuTemperatureEntity, gpuTemperatureEntity} {
		got := entities[id]
		if got.Attributes["unit_of_measurement"] != "°C" || got.Attributes["device_class"] != "temperature" {
			t.Fatalf("%s = %+v", id, got)
		}
	}
	for _, binding := range []string{haConnectedEntity, nativeConnectedEntity} {
		if got := entities[binding].State; got != false {
			t.Fatalf("initial %s = %v (%T), want bool false", binding, got, got)
		}
	}
}

func TestCurrentThemeStream(t *testing.T) {
	g := &gateway{displayPrefs: defaultDisplaySettings(), resolvedTheme: "light"}
	g.panel.themeChanged = make(chan struct{}, 1)
	g.displayPrefs.Theme = "dark"
	d := streamData{delta: haDelta{reset: true}}
	d.collect(g)
	g.refreshTheme(time.Now())
	s, ids := d.collect(g)
	if s.Theme["name"] != "dark" || s.States[themeCurrentEntity].State != "dark" ||
		!slices.Contains(ids, "@theme") || !slices.Contains(ids, themeCurrentEntity) || len(g.panel.themeChanged) != 1 {
		t.Fatalf("theme change missing: %v %v", s.Theme, ids)
	}
	<-g.panel.themeChanged
	g.refreshTheme(time.Now())
	_, ids = d.collect(g)
	if slices.Contains(ids, "@theme") || slices.Contains(ids, themeCurrentEntity) || len(g.panel.themeChanged) != 0 {
		t.Fatalf("unexpected refresh: %v", ids)
	}
	if err := g.localCommand(themeCurrentEntity, "select.select_option", object{"option": "light"}); err == nil {
		t.Fatal("current theme must be read only")
	}
}

func TestThemeApplyDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prefs := defaultDisplaySettings()
		if prefs.ThemeDelayMS != 300 {
			t.Fatalf("default delay = %d ms", prefs.ThemeDelayMS)
		}
		prefs.Theme, prefs.Source, prefs.ThemeDelayMS = "light", "sensor", 450
		g := &gateway{data: t.TempDir(), displayPrefs: prefs, resolvedTheme: "light"}
		selectTheme := func(mode string) {
			t.Helper()
			if err := g.displayCommand(themeModeEntity, "select.select_option", object{"option": mode}); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(mode, effective string) {
			t.Helper()
			g.mu.Lock()
			defer g.mu.Unlock()
			entities := g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
			if got := entities[themeCurrentEntity].State; got != effective {
				t.Fatalf("current theme = %v, want %s", got, effective)
			}
			if selected := entities[themeModeEntity].State; selected != mode || g.resolvedTheme != effective {
				t.Fatalf("selected = %v, effective = %s, want %s/%s", selected, g.resolvedTheme, mode, effective)
			}
		}

		selectTheme("dark")
		expect("dark", "light")
		time.Sleep(449 * time.Millisecond)
		g.refreshTheme(time.Now())
		expect("dark", "light")
		selectTheme("light")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		expect("light", "light")

		selectTheme("dark")
		time.Sleep(449 * time.Millisecond)
		expect("dark", "light")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		expect("dark", "dark")

		selectTheme("auto")
		highLight := 100.0
		g.publishLight(lightReadout{Status: "ok", Filtered: &highLight}, time.Now())
		expect("auto", "dark")
		time.Sleep(450 * time.Millisecond)
		synctest.Wait()
		expect("auto", "light")
		lowLight := 1.0
		g.publishLight(lightReadout{Status: "ok", Filtered: &lowLight}, time.Now())
		expect("auto", "dark")

		selectTheme("light")
		expect("light", "dark")
		update := func(body string) int {
			result := httptest.NewRecorder()
			g.displaySettings(result, httptest.NewRequest(http.MethodPut, "/api/display", strings.NewReader(body)))
			return result.Code
		}
		const fields = `"theme":"light","auto_theme_source":"sensor","dark_start":"2000","dark_end":"0700","dark_threshold":20`
		if status := update(`{` + fields + `}`); status != http.StatusOK {
			t.Fatalf("legacy display update: HTTP %d", status)
		}
		expect("light", "dark")
		if status := update(`{` + fields + `,"theme_delay_ms":-1}`); status != http.StatusBadRequest {
			t.Fatalf("negative delay: HTTP %d", status)
		}
		if status := update(`{` + fields + `,"theme_delay_ms":0}`); status != http.StatusOK {
			t.Fatalf("disable delay: HTTP %d", status)
		}
		expect("light", "light")
		selectTheme("dark")
		expect("dark", "dark")
	})
}

func TestThemeSourceChangeUsesDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prefs := defaultDisplaySettings()
		prefs.Theme, prefs.Source, prefs.ThemeDelayMS = "auto", "time", 450
		prefs.DarkStart, prefs.DarkEnd = "2000", "0700"
		g := &gateway{data: t.TempDir(), displayPrefs: prefs}
		g.resolvedTheme = g.displayPrefs.effectiveTheme(time.Now(), nil)
		want := "light"
		level := 100.0
		if g.resolvedTheme == "light" {
			want, level = "dark", 1.0
		}
		g.light.Filtered = &level

		if err := g.displayCommand(themeSourceEntity, "select.select_option", object{"option": "sensor"}); err != nil {
			t.Fatal(err)
		}
		g.mu.Lock()
		if g.displayPrefs.Source != "sensor" || g.resolvedTheme == want {
			t.Fatalf("source change applied immediately: source=%s effective=%s", g.displayPrefs.Source, g.resolvedTheme)
		}
		g.mu.Unlock()

		time.Sleep(449 * time.Millisecond)
		g.refreshTheme(time.Now())
		g.mu.Lock()
		if g.resolvedTheme == want {
			t.Fatalf("theme switched before delay: %s", g.resolvedTheme)
		}
		g.mu.Unlock()

		time.Sleep(time.Millisecond)
		synctest.Wait()
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.resolvedTheme != want {
			t.Fatalf("theme after delay = %s, want %s", g.resolvedTheme, want)
		}
	})
}

func TestDisplaySettings(t *testing.T) {
	g := testGateway(t)
	now := func(hour, minute int) time.Time {
		return time.Date(2026, 11, 30, hour, minute, 0, 0, time.Local)
	}
	g.refreshTheme(now(23, 0))
	if got := g.snapshot()["theme"]; got != "dark" {
		t.Fatalf("overnight theme: %v", got)
	}
	g.refreshTheme(now(7, 0))
	if got := g.snapshot()["theme"]; got != "light" {
		t.Fatalf("end boundary: %v", got)
	}
	if err := g.displayCommand(darkStartEntity, "text.set_value", object{"value": "2460"}); err == nil {
		t.Fatal("invalid HHMM accepted")
	}
	if err := g.displayCommand(darkThresholdEntity, "number.set_value", object{"value": float64(100000)}); err == nil {
		t.Fatal("out-of-range threshold accepted")
	}

	server := httptest.NewServer(g.routes())
	defer server.Close()
	req, err := http.NewRequest("POST", server.URL+"/api/command",
		strings.NewReader(`{"binding":"panel.theme","action":"select.select_option","data":{"option":"dark"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: displayCookie, Value: g.displayKey})
	req.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if selected := g.nativeStates()[themeModeEntity].State; response.StatusCode != http.StatusOK || selected != "dark" {
		t.Fatalf("panel select status = %d, selected mode = %v", response.StatusCode, selected)
	}
	reopened, err := openGateway(context.Background(), g.data, g.dist, "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.snapshot(); got["theme"] != "dark" || got["entities"].(map[string]entity)[themeModeEntity].State != "dark" {
		t.Fatalf("theme after reopen = %v", got["theme"])
	}
	prefs := defaultDisplaySettings()
	prefs.Source = "sensor"
	if got := prefs.effectiveTheme(now(21, 0), nil); got != "dark" {
		t.Fatalf("fallback without a sensor = %s", got)
	}
}
