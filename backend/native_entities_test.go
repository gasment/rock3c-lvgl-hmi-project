package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeEntityExposureReconnect(t *testing.T) {
	g := testGateway(t)
	t.Cleanup(g.closeGPIO)
	g.gpio.open = func(_ int, output, high bool, bias gpioBias) (gpioPort, error) {
		return &mockGPIO{output: output, high: high}, nil
	}
	g.sessions["entity-admin"] = time.Now().Add(time.Minute)
	routes := g.routes()
	put := func(path, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: "entity-admin"})
		out := httptest.NewRecorder()
		routes.ServeHTTP(out, r)
		if out.Code != want {
			t.Fatalf("%s returned %d: %s", path, out.Code, out.Body)
		}
	}

	key := randomBytes(32)
	if err := g.native.configure(settings{NativeEnabled: true, NativeKey: base64.StdEncoding.EncodeToString(key)}); err != nil {
		t.Fatal(err)
	}
	connect := func() *nativePeer {
		t.Helper()
		client, err := connectNative(g.native.listener.Addr().String(), key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.conn.Close() })
		client.conn.SetDeadline(time.Now().Add(3 * time.Second))
		if err := client.send(helloRequest, nil); err != nil {
			t.Fatal(err)
		}
		msg, err := client.read()
		if err != nil || msg.kind != helloResponse {
			t.Fatalf("failed hello: %v %v", msg, err)
		}
		return client
	}
	read := func(client *nativePeer, expected uint16) packet {
		t.Helper()
		msg, err := client.read()
		if err != nil || msg.kind != expected {
			t.Fatalf("expected %d, got %d: %v", expected, msg.kind, err)
		}
		return msg
	}
	send := func(client *nativePeer, kind uint16, payload proto) {
		t.Helper()
		if err := client.send(kind, payload); err != nil {
			t.Fatal(err)
		}
	}
	disconnected := func(client *nativePeer) {
		t.Helper()
		if msg, err := client.read(); err == nil {
			t.Fatalf("stale client connection received: %+v", msg)
		}
	}

	put("/api/gpio", "{\"inputs\":[],\"outputs\":[{\"gpio\":21,\"name\":\"测试输出\"}]}", 200)
	client := connect()
	send(client, listRequest, nil)
	read(client, listDone)
	send(client, subscribeStates, nil)
	send(client, pingRequest, nil)
	read(client, pingResponse)
	send(client, selectCommand, proto(nil).fixed(1, themeModeKey).str(2, "dark"))
	send(client, pingRequest, nil)
	read(client, pingResponse)
	if g.nativeStates()[themeModeEntity].State == "dark" {
		t.Fatal("unchecked legacy entity accepted a command")
	}

	put("/api/local-entities", "{\"ids\":[\"panel.frontend_version\",\"panel.audio_touch_volume\",\"panel.output_gpio21\"]}", 200)
	disconnected(client)
	client = connect()
	send(client, listRequest, nil)
	read(client, listTextSensor)
	read(client, listNumber)
	read(client, listSwitch)
	read(client, listDone)
	send(client, subscribeStates, nil)
	if msg := read(client, stateTextSensor); !bytes.Contains(msg.payload, proto(nil).str(2, g.versions.Frontend)) {
		t.Fatal("wrong text sensor value")
	}
	read(client, stateNumber)
	read(client, stateSwitch)
	items := nativeCatalog(g.entityCatalog(), map[string]bool{audioTouchVolumeEntity: true, "panel.output_gpio21": true})
	send(client, numberCommand, proto(nil).fixed(1, items[0].key).float(2, 65))
	read(client, stateNumber)
	send(client, switchCommand, proto(nil).fixed(1, items[1].key).boolean(2, true))
	read(client, stateSwitch)
	put("/api/local-entities", "{\"ids\":[\"sensor.remote\"]}", 409)
	var persisted map[string]bool
	data := filepath.Join(g.data, nativeEntityFile)
	if err := readJSON(data, &persisted); err != nil || len(persisted) != 3 || !persisted["panel.output_gpio21"] {
		t.Fatalf("wrong persisted exposure: %v, %v", persisted, err)
	}
	reloaded := newNativeAPI("", 0, g.native.mac, g)
	if err := reloaded.loadEntityExposure(); err != nil || len(reloaded.items) != 3 {
		t.Fatalf("wrong reloaded exposure: %v, %v", reloaded.items, err)
	}

	put("/api/gpio", "{\"inputs\":[],\"outputs\":[]}", 200)
	disconnected(client)
	client = connect()
	send(client, listRequest, nil)
	read(client, listTextSensor)
	read(client, listNumber)
	read(client, listDone)
	put("/api/local-entities", "{\"ids\":[]}", 200)
	disconnected(client)
	client = connect()
	send(client, listRequest, nil)
	read(client, listDone)

	// The local catalog still reports all entities, with the new field cleared.
	r := httptest.NewRequest(http.MethodGet, "/api/local-entities", nil)
	r.AddCookie(&http.Cookie{Name: adminCookie, Value: "entity-admin"})
	out := httptest.NewRecorder()
	routes.ServeHTTP(out, r)
	var rows []struct {
		ID      string
		ESPHome bool
	}
	if err := json.Unmarshal(out.Body.Bytes(), &rows); err != nil || len(rows) != len(localEntityCatalog) {
		t.Fatalf("wrong local catalog: %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.ESPHome {
			t.Fatalf("forgot to clear %s", row.ID)
		}
	}
}
