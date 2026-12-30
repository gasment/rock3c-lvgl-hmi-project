package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewDevicePermission(t *testing.T) {
	g := testGateway(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "nmcli"), []byte(`#!/bin/sh
case " $* " in
 *" device status "*) echo "wlan0:wifi:connected";;
 *" -f SSID,SIGNAL "*) echo "TestNetwork:77";;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := dynamicProject(t, "label", `text: Scan
tap_action: {action: wifi-scan}
hold_action:
  - delay: 5000ms
  - action: wifi-scan`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	request := func(owner, body string) *http.Request {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: owner})
		return r
	}
	d := g.openActionDraft(request("first", ""), p, &streamData{draft: &p}, make(chan struct{}, 1))
	defer g.closeActionDraft(d)
	toggle := func(owner string, allow bool, status int) string {
		rec := httptest.NewRecorder()
		g.previewDevices(rec, request(owner, fmt.Sprintf(`{"draft":%q,"allow":%t}`, d.id, allow)))
		if rec.Code != status {
			t.Fatal(rec.Body)
		}
		var result struct{ DeviceKey string }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.DeviceKey
	}
	fire := func(event, key string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		g.previewAction(rec, request("first", fmt.Sprintf(`{"draft":%q,"widget":"target","event":%q,"deviceKey":%q}`, d.id, event, key)))
		return rec
	}
	toggle("second", true, 409)
	if r := fire("tap", ""); r.Code != 200 || !strings.Contains(r.Body.String(), "模拟") {
		t.Fatal(r.Body)
	}
	key := toggle("first", true, 200)
	if key == "" || d.rt.real {
		t.Fatal("device access must be scoped to gestures")
	}
	if r := fire("tap", ""); r.Code != 200 {
		t.Fatal(r.Body)
	}
	g.mu.Lock()
	called := g.wifi.busy || len(g.wifi.networks) != 0
	g.mu.Unlock()
	if called {
		t.Fatal("unarmed gesture invoked Wi-Fi")
	}
	if r := fire("tap", key); r.Code != 200 {
		t.Fatal(r.Body)
	}
	eventually(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return !g.wifi.busy && len(g.wifi.networks) == 1 && g.wifi.networks[0].SSID == "TestNetwork"
	})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- fire("hold", key) }()
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		for _, j := range g.actions.active {
			if j.owner == d.rt {
				return true
			}
		}
		return false
	})
	toggle("first", false, 200)
	if r := <-done; r.Code == 200 {
		t.Fatal("pending chain was not cancelled")
	}
	if r := fire("tap", key); r.Code != 409 {
		t.Fatal(r.Body)
	}
	if r := fire("tap", ""); r.Code != 200 {
		t.Fatal(r.Body)
	}
}
