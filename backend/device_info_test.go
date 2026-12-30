package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeviceInfoLifecycle(t *testing.T) {
	g := testGateway(t)
	g.startEntityHistory()
	defer g.stopEntityHistory()
	g.mu.Lock()
	g.sessions["test"] = time.Now().Add(time.Hour)
	g.performance.run = &perfRun{startUS: 42, state: "completed", start: time.Unix(0, 0)}
	g.mu.Unlock()
	routes := g.routes()
	call := func(method, path, body string, auth bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r.AddCookie(&http.Cookie{Name: adminCookie, Value: "test"})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	const path = "/api/device-info"
	read := func() deviceInfo {
		t.Helper()
		var d deviceInfo
		b := call("GET", path, "", true, 200).Body.Bytes()
		if err := json.Unmarshal(b, &d); err != nil || strings.Contains(string(b), "native_key") || strings.Contains(string(b), "ha_token") {
			t.Fatalf("bad response %s", b)
		}
		return d
	}
	call("GET", path, "", false, 401)
	call("PUT", path, "{}", false, 401)
	old := read()
	if old.DeviceName != "" || old.DisplayName != systemHostname() || old.NativeName != nativeName || old.NativeFriendlyName != nativeFriendlyName || old.MAC == "" {
		t.Fatal(old)
	}
	for _, bad := range []string{
		`{}`,
		`{"device_name":null,"device_id":""}`,
		`{"device_name":"foo","device_id":"bad_id"}`,
		`{"device_name":"foo","device_id":"-id"}`,
		`{"device_name":"foo","device_id":"node-"}`,
		`{"device_name":"foo","device_id":"Node"}`,
		`{"device_name":"foo\u0000bar","device_id":""}`,
		`{"device_name":"` + strings.Repeat("灯", 31) + `","device_id":""}`,
		`{"device_name":"","device_id":"` + strings.Repeat("x", 32) + `"}`,
	} {
		call("PUT", path, bad, true, 400)
	}
	const config = `{"device_name":" 主卧 <A> & B ","device_id":"room-2f"}`
	call("PUT", path, config, true, 200)
	d := read()
	if d.DeviceName != "主卧 <A> & B" || d.DisplayName != d.DeviceName || d.NativeFriendlyName != d.DeviceName || d.NativeName != "room-2f" || d.MAC != old.MAC {
		t.Fatal(d)
	}
	for _, page := range []string{"/login", "/", "/editor"} {
		html := call("GET", page, "", page != "/login", 200).Body.String()
		if !strings.Contains(html, "主卧 &lt;A&gt; &amp; B") || strings.Contains(html, d.MAC) || page == "/login" && strings.Contains(html, d.DeviceID) {
			t.Fatalf("bad dynamic HTML %s", page)
		}
	}
	const export = "/api/system/performance/export?session=42"
	if !strings.Contains(call("GET", export, "", true, 200).Header().Get("Content-Disposition"), "filename=room-2f-performance-") {
		t.Fatal("missing CSV prefix")
	}
	const draft = `{"version":1,"revision":7,"bindings":[{"id":1,"target":{"page":"home","widget":"a","property":"text"},"mode":"template","type":"string","entity":"panel.device_name","source":"[[[return entity.attributes.device_id + '/' + entity.attributes.model;]]]"}]}`
	if got := call("POST", "/api/bindings/preview", draft, true, 200).Body.String(); !strings.Contains(got, "room-2f/ROCK 3C") {
		t.Fatal(got)
	}
	before := g.bindingSnapshot().States[deviceNameEntity]
	if !before.Available || before.State != d.DeviceName || before.Attributes["device_id"] != d.DeviceID || before.Attributes["hostname"] != systemHostname() || before.Changed == "" {
		t.Fatal(before)
	}
	call("PUT", path, `{"device_name":"主卧 <A> & B","device_id":"bedroom"}`, true, 200)
	after := g.bindingSnapshot().States[deviceNameEntity]
	if before.Changed != after.Changed || before.Updated == after.Updated || after.Attributes["device_id"] != "bedroom" {
		t.Fatal(before, after)
	}
	call("PUT", "/api/settings", `{"native_enabled":false,"ha_url":""}`, true, 200)
	call("PUT", "/api/system", `{"power_policy":"factory"}`, true, 200)
	if strings.Contains(call("GET", "/api/layout", "", true, 200).Body.String(), "bedroom") {
		t.Fatal("device saved into layout")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g2, err := openGateway(ctx, g.data, t.TempDir(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer g2.native.close()
	if g2.deviceInfo.DeviceName != d.DeviceName || g2.deviceInfo.DeviceID != "bedroom" || g2.deviceInfo.MAC != old.MAC {
		t.Fatal(g2.deviceInfo)
	}
	if err := g.native.saveEntityExposure([]string{deviceNameEntity}); err != nil {
		t.Fatal(err)
	}
	call("PUT", path, `{"device_name":"","device_id":""}`, true, 200)
	if reset := read(); reset.DisplayName != old.DisplayName || reset.NativeName != old.NativeName || reset.MAC != old.MAC {
		t.Fatal(reset)
	}
	if !strings.Contains(call("GET", export, "", true, 200).Header().Get("Content-Disposition"), "filename=performance-") {
		t.Fatal("legacy CSV name")
	}
	// Simulate a failing atomic rename. No partial publication is permitted.
	settingsPath := filepath.Join(g.data, "settings.json")
	if err := os.Rename(settingsPath, settingsPath+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settingsPath, 0700); err != nil {
		t.Fatal(err)
	}
	call("PUT", path, config, true, 500)
	if read().DeviceID != "" || g.native.names.node != nativeName || g.bindingSnapshot().States[deviceNameEntity].State != old.DisplayName {
		t.Fatal("failed write published")
	}
}

func TestDeviceInfoConcurrentReads(t *testing.T) {
	g := testGateway(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, id := range []string{"east", "south", "north", "west", ""} {
			if err := g.saveDeviceNames(id, id); err != nil {
				t.Error(err)
				return
			}
		}
	})
	wg.Go(func() {
		for i := 0; i < 30; i++ {
			g.mu.Lock()
			var o actionObservation
			g.actionEntitiesLocked(&o, actionReads{ids: []string{deviceNameEntity}}, "")
			g.mu.Unlock()
			v := o.snapshot.States[deviceNameEntity]
			if v.State != systemHostname() && v.State != v.Attributes["device_id"] {
				t.Errorf("mixed device snapshot %+v", v)
			}
		}
	})
	wg.Wait()
}
