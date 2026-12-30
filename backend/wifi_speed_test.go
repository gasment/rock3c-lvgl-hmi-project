package main

import (
	"context"
	"encoding/hex"
	"testing"
	"time"
)

func TestWiFiSpeedCapabilities(t *testing.T) {
	// Associated AP's HE extension from the board, two streams MCS 0–11.
	ie, err := hex.DecodeString("ff19230100081a44100020ce926f09af08110c00fafffaff091c07")
	if err != nil {
		t.Fatal(err)
	}
	var ap wifiCaps
	ap.parseIEs(ie)
	clear(ie) // receive buffer can be reused before the dump completes
	one := wifiCaps{heMCS: []byte{0xfe, 0xff, 0xfe, 0xff}}
	limited := wifiCaps{heMCS: []byte{0xfd, 0xff, 0xfd, 0xff}}
	asymmetric := wifiCaps{heMCS: []byte{0xfe, 0xff, 0xfc, 0xff}}
	wide := wifiCaps{heWidths: 0x18, heMCS: []byte{0xfa, 0xff, 0xfa, 0xff, 0xfe, 0xff, 0xfe, 0xff, 0xfd, 0xff, 0xfd, 0xff}}
	var older wifiCaps
	olderIEs, err := hex.DecodeString("2d1aad0913ffff000000000000000000000000000000001804870900bf0c9279c133f5ff9c00f5ff9c20")
	if err != nil {
		t.Fatal(err)
	}
	older.parseIEs(olderIEs)
	ht := wifiCaps{htFlags: 1 << 5, htMCS: []byte{0xff}}
	vht := wifiCaps{vhtFlags: 1 << 5, vhtMCS: []byte{0xfe, 0xff, 0, 0, 0xfe, 0xff, 0, 0}}
	for _, tc := range []struct {
		name        string
		width       int
		split       bool
		local, peer wifiCaps
		want        float64
	}{
		{"board", 20, false, one, ap, 143},
		{"two streams", 20, false, ap, ap, 287},
		{"MCS limit", 20, false, one, limited, 115},
		{"cross pair", 20, false, asymmetric, asymmetric, 86},
		{"best direction", 20, false, asymmetric, one, 143},
		{"HE40", 40, false, one, ap, 287},
		{"HE80", 80, false, one, ap, 600},
		{"HE160", 160, false, wide, wide, 1201},
		{"80+80", 160, true, wide, wide, 961},
		{"VHT80", 80, false, vht, vht, 433},
		{"VHT20", 20, false, older, older, 173},
		{"HT20", 20, false, ht, older, 72},
		{"HT40", 40, false, ht, older, 135},
		{"no peer", 20, false, one, wifiCaps{}, 0},
		{"unknown width", 0, false, one, ap, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (wifiChannel{width: tc.width, split: tc.split}).estimate(tc.local, tc.peer); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWiFiSpeedCache(t *testing.T) {
	var cache wifiSpeedCache
	link := wifiLink{iface: "wlan0", bssid: "00:11:22:33:44:55", rxMbps: 143.3, txMbps: 129}
	now := time.Now()
	calls := 0
	check := func(seconds, wantCalls int, result float64, want any) {
		t.Helper()
		read := func(_ context.Context, iface, bssid string) float64 {
			calls++
			if iface != link.iface || bssid != link.bssid {
				t.Fatal("wrong association")
			}
			return result
		}
		link.speedMbps = cache.sample(t.Context(), link, now.Add(time.Duration(seconds)*time.Second), read)
		states := map[string]entity{}
		addNetworkLinkStates(states, link, ethernetLink{})
		got := states[wifiSpeedEntity]
		if got.State != want || calls != wantCalls || got.Attributes["unit_of_measurement"] != "Mbit/s" || got.Attributes["device_class"] != "data_rate" {
			t.Fatalf("at %ds got %+v calls %d, want %v calls %d", seconds, got, calls, want, wantCalls)
		}
	}
	check(0, 1, 143, 143.0)
	link.rxMbps, link.txMbps = 6, 72
	check(2, 1, 0, 143.0)
	check(30, 2, 287, 287.0)
	link.bssid = "11:22:33:44:55:66"
	check(32, 3, 0, "unavailable")
	check(36, 4, 600, 600.0)
	link.iface = "wlan1"
	check(38, 5, 433, 433.0)
	link.bssid = ""
	check(40, 5, 0, "unavailable")
	link.bssid = "11:22:33:44:55:66"
	check(42, 6, 143, 143.0)
}

func TestWiFiSpeedMalformedData(t *testing.T) {
	for _, raw := range [][]byte{{}, {1, 0, 0, 0}, {54, 0, 2, 1, 0}, {255, 22, 35}, {45, 1, 1}, {191, 2, 0, 0}} {
		var peer wifiCaps
		peer.parseIEs(raw)
		peer.readBand(wifiAttributes(raw))
		if (wifiChannel{width: 20}).estimate(peer, peer) != 0 {
			t.Fatalf("unexpected capability %x", raw)
		}
	}
}
