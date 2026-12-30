package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net"
	"testing"
	"time"
)

func TestNativeManufacturer(t *testing.T) {
	for hostname, want := range map[string]string{
		"rock-3c":                "rock-3c",
		"0123456789abcdefghijkl": "0123456789abcdefghij",
		"0123456789abcdefgh设备":   "0123456789abcdefgh",
	} {
		if got := nativeManufacturer(hostname); got != want {
			t.Fatalf("manufacturer for %q = %q, want %q", hostname, got, want)
		}
	}
}

func TestNativeDeviceName(t *testing.T) {
	g := testGateway(t)
	n := g.native
	if err := n.saveEntityExposure([]string{frontendVersionEntity}); err != nil {
		t.Fatal(err)
	}
	key := randomBytes(32)
	cfg := settings{NativeEnabled: true, NativeKey: base64.StdEncoding.EncodeToString(key)}
	if err := n.configure(cfg); err != nil {
		t.Fatal(err)
	}
	addr, mac := n.listener.Addr().String(), n.mac
	exchange := func(client *nativePeer, request, response uint16) []byte {
		t.Helper()
		if err := client.send(request, nil); err != nil {
			t.Fatal(err)
		}
		got, err := client.read()
		if err != nil || got.kind != response {
			t.Fatalf("expected %d, received %d: %v", response, got.kind, err)
		}
		return got.payload
	}
	var entityInfo []byte
	connect := func(id, label string) *nativePeer {
		t.Helper()
		client, err := connectNamedNative(addr, key, id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.conn.Close() })
		hello := exchange(client, helloRequest, helloResponse)
		if !bytes.Contains(hello, proto(nil).str(3, "ROCK 3C LVGL HMI").str(4, id)) {
			t.Fatalf("wrong HelloResponse: %x", hello)
		}
		info := exchange(client, infoRequest, infoResponse)
		manufacturer := nativeManufacturer(systemHostname())
		for _, field := range []proto{
			proto(nil).str(2, id), proto(nil).str(3, mac), proto(nil).str(6, "Linux HMI"),
			proto(nil).str(12, manufacturer), proto(nil).str(13, label),
		} {
			if !bytes.Contains(info, field) {
				t.Fatalf("missing %q in DeviceInfoResponse %q", field, info)
			}
		}
		listed := exchange(client, listRequest, listTextSensor)
		if entityInfo == nil {
			entityInfo = listed
		} else if !bytes.Equal(entityInfo, listed) {
			t.Fatal("rename changed exposed entity metadata")
		}
		if done, err := client.read(); err != nil || done.kind != listDone {
			t.Fatalf("unexpected list terminator: %+v, %v", done, err)
		}
		return client
	}
	disconnected := func(client *nativePeer) {
		t.Helper()
		client.conn.SetReadDeadline(time.Now().Add(time.Second))
		var netErr net.Error
		if _, err := client.frame(65535); err == nil || (errors.As(err, &netErr) && netErr.Timeout()) {
			t.Fatalf("client did not disconnect on rename: %v", err)
		}
	}

	client := connect("rock3c-lvgl-hmi", "ROCK 3C LVGL HMI")
	// Explicitly saving effective defaults must not interrupt a session.
	cfg.DeviceID, cfg.DeviceName = "rock3c-lvgl-hmi", "ROCK 3C LVGL HMI"
	n.updateDeviceName(cfg)
	exchange(client, pingRequest, pingResponse)

	cfg.DeviceName = "2F 主卧控制面板"
	n.updateDeviceName(cfg)
	disconnected(client)
	client = connect("rock3c-lvgl-hmi", cfg.DeviceName)
	// A client that has only seen the Noise greeting must reconnect too.
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	pending := &nativePeer{conn: conn}
	if err := pending.writeFrame(nil); err != nil {
		t.Fatal(err)
	}
	if greeting, err := pending.frame(256); err != nil || string(greeting) != "\x01rock3c-lvgl-hmi\x00"+mac+"\x00" {
		t.Fatalf("wrong Noise greeting %q: %v", greeting, err)
	}
	cfg.DeviceID = "bedroom-2f"
	n.updateDeviceName(cfg)
	disconnected(client)
	disconnected(pending)
	client = connect("bedroom-2f", cfg.DeviceName)
	if err := n.configure(cfg); err != nil {
		t.Fatal(err)
	}
	exchange(client, pingRequest, pingResponse)

	// A separate gateway must not inherit this panel's names or sessions.
	other := testGateway(t).native
	otherCfg := cfg
	otherCfg.DeviceID, otherCfg.DeviceName = "office", "书房"
	if err := other.configure(otherCfg); err != nil {
		t.Fatal(err)
	}
	office, err := connectNamedNative(other.listener.Addr().String(), key, "office")
	if err != nil {
		t.Fatal(err)
	}
	defer office.conn.Close()
	exchange(office, helloRequest, helloResponse)
	stillHere := exchange(client, infoRequest, infoResponse)
	if !bytes.Contains(stillHere, proto(nil).str(13, cfg.DeviceName)) {
		t.Fatal("a second gateway changed the bedroom name")
	}
	cfg.DeviceID, cfg.DeviceName = "", ""
	if err := n.configure(cfg); err != nil {
		t.Fatal(err)
	}
	disconnected(client)
	connect("rock3c-lvgl-hmi", "ROCK 3C LVGL HMI")
	otherInfo := exchange(office, infoRequest, infoResponse)
	if !bytes.Contains(otherInfo, proto(nil).str(13, "书房")) || !bytes.Contains(otherInfo, proto(nil).str(3, other.mac)) {
		t.Fatal("resetting the bedroom changed the office identity")
	}
}
