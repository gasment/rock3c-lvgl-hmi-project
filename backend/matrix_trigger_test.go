package main

import (
	"encoding/binary"
	"encoding/json"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestMatrixEventSnapshot(t *testing.T) {
	g := testGateway(t)
	const yaml = `entity: panel.wifi_scan
items_path: entity.attributes.scan.networks
common_row:
  text: '[[[ return item.ssid; ]]]'
  tap_action:
    - delay: 5
    - set_css_variable:
        variable: --captured
        value: '[[[ const {from,to}=trigger.button; return [trigger.widget.id,from.item.ssid,to.item.ssid,to.image,to.text2,to.checked].join("-"); ]]]'
`
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "net", UID: "net", Type: "dynamic_buttonmatrix", YAML: yaml}}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	capture := func(raw string) uint32 {
		snap := binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {Attributes: object{"scan": object{"networks": wifiNetworks(raw)}}}}}
		return p.lists.capture(snap, []string{wifiScanEntity}, false)
	}
	rev := capture("A:80\nB:40")
	if rev != 1 || capture("A:80\nB:40") != 0 {
		t.Fatal(rev)
	}
	packet := "\x00BM1\x01\x00\x00\x00\x01\x00\x00\x00\x03" + strings.Join([]string{"B", "40%", "wifi_on", "A", "80%", "wifi_a"}, "\x00")
	event, err := parseMatrixGesture(packet)
	if err != nil {
		t.Fatal(err)
	}
	capture("C:85\nD:10")
	b, err := p.matrixEvent("net", 2, event)
	if err != nil || b.From.ID != "0" || b.To.Row != 1 || b.ID != "1" || b.To.Image != "wifi_on" || b.From.Text2 != "80%" || !b.Checked || b.From.Item.(wifiNetwork).SSID != "A" {
		t.Fatal(err, b)
	}
	done := make(chan error, 1)
	g.automation.mu.Lock()
	err = g.triggerGestureLocked(g.automation.device, p, "net", "tap", 2, 1, "", event, nil, func(err error) { done <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		capture(string(rune('D'+i)) + ":80\nZ:30")
	}
	if err = <-done; err != nil || g.automationValues["--captured"] != "net-A-B-wifi_on-40%-true" {
		t.Fatal(err, g.automationValues)
	}
	if _, err = p.matrixEvent("net", 2, event); err == nil {
		t.Fatal("expired revision resolved against new rows")
	}
	for _, bad := range []string{packet[:15], packet + "\x00bad", strings.Repeat("X", 40)} {
		if _, err = parseMatrixGesture(bad); err == nil {
			t.Fatal("invalid frame")
		}
	}
	event.Previous = 0
	event.Revision = p.lists.next
	b, err = p.matrixEvent("net", 2, event)
	if err != nil || b.From != nil || b.To == nil || b.To.Index != 1 {
		t.Fatal(err, b)
	}
	event.Previous = 65
	if _, err = p.matrixEvent("net", 2, event); err == nil {
		t.Fatal("invalid previous")
	}
}

func TestMatrixSnapshotSocket(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "nav", UID: "nav", Type: "buttonmatrix", YAML: `one_checked: true
rows:
  - [{id: home, text: Home, checkable: true}, {id: settings, text: Settings, checkable: true}]
tap_action:
  - set_css_variable:
      scope: session
      variable: --nav
      value: '[[[ const b=trigger.button; return [trigger.widget.id,b.from?.id ?? "empty",b.to.id,b.text,b.checked].join("-"); ]]]'`}}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); g.serveActions(b) }()
	defer func() { child.Close(); <-stopped }()
	for i, want := range []string{"nav-empty-settings-Settings-true", "nav-home-settings-Settings-true", "nav-settings-settings-Settings-true"} {
		body := make([]byte, 29)
		for n, v := range []uint32{actionTap, uint32(p.Scene.Handles["nav"]), uint32(i + 1), 2} {
			binary.LittleEndian.PutUint32(body[n*4:], v)
		}
		copy(body[16:], "\x00BM1")
		body[24] = byte(i)
		body[28] = 1
		if i > 0 {
			body[28] = 3
		}
		body = append(body, strings.Join([]string{"Settings", "", "", []string{"", "Home", "Settings"}[i], "", ""}, "\x00")...)
		if _, err = child.Write(body); err != nil {
			t.Fatal(err)
		}
		awaitAutomation(t, func() bool {
			g.automation.mu.Lock()
			defer g.automation.mu.Unlock()
			return b.runtime.values["--nav"] == want
		})
	}
}
