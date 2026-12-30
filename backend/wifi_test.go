package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWiFiNetworks(t *testing.T) {
	raw := "访客:42\nHome:33\nHome:82\nCafe\\:5G:82\n:100\nOther:101\nBad:no\n"
	want := []wifiNetwork{{"Cafe:5G", 82}, {"Home", 82}, {"访客", 42}}
	if got := wifiNetworks(raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("networks = %#v; want %#v", got, want)
	}
}

func TestWiFiCommands(t *testing.T) {
	g := testGateway(t)
	root := t.TempDir()
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	trace := filepath.Join(root, "nmcli.log")
	t.Setenv("HMI_WIFI_TEST_TRACE", trace)
	stub := `#!/bin/sh
printf '%s\n' "$*" >> "$HMI_WIFI_TEST_TRACE"
case " $* " in
  *" device status "*) printf 'wlan0:wifi:connected\n' ;;
  *" -f SSID,SIGNAL "*) printf 'Example:22\nExample:79\n' ;;
  *" connection show --active "*) printf 'known-profile:wifi:wlan0\n' ;;
  *" passwd-file "*)
    for argument do password_file=$argument; done
    test "$(cat "$password_file")" = "802-11-wireless-security.psk:fixture-key"
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "nmcli"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(id, operation string, data object) {
		t.Helper()
		if err := g.localCommand(id, operation, data); err != nil {
			t.Fatal(err)
		}
		eventually(t, func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			return !g.wifi.busy
		})
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.wifi.scanError != "" || g.wifi.switchError != "" {
			t.Fatalf("scan=%q switch=%q", g.wifi.scanError, g.wifi.switchError)
		}
	}
	run(wifiScanEntity, "wifi-scan", nil)
	run(wifiSwitchEntity, "switch.turn_off", nil)
	run(wifiSwitchEntity, "switch.turn_on", nil)
	run(wifiSwitchEntity, "switch.turn_on", object{"ssid": "Example", "password": "fixture-key"})
	log, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"SSID,SIGNAL device wifi list ifname wlan0", "device disconnect wlan0", "connection up uuid known-profile", "ssid Example", "passwd-file"} {
		if !strings.Contains(string(log), wanted) {
			t.Fatalf("missing nmcli operation %q", wanted)
		}
	}
	if strings.Contains(string(log), "fixture-key") {
		t.Fatal("password appeared in nmcli arguments")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !reflect.DeepEqual(g.wifi.networks, []wifiNetwork{{"Example", 79}}) {
		t.Fatalf("scan = %#v", g.wifi.networks)
	}
}
