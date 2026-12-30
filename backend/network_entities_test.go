package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNetworkLinkEntities(t *testing.T) {
	root := t.TempDir()
	add := func(name string, wifi, physical bool, carrier string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for marker, present := range map[string]bool{"phy80211": wifi, "device": physical} {
			if present {
				if err := os.Mkdir(filepath.Join(dir, marker), 0700); err != nil {
					t.Fatal(err)
				}
			}
		}
		for file, value := range map[string]string{"type": "1\n", "carrier": carrier + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("eth0", false, true, "1")
	add("veth0", false, false, "1")
	add("wlan0", true, true, "1")
	add("wlan1", true, true, "1")
	speed := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name, "speed"), []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	speed("eth0", "1000")

	links := map[string]string{
		"wlan0": "Connected to 00:11:22:33:44:55 (on wlan0)\n\tSSID: Guest\n\tsignal: -45 dBm\n",
		"wlan1": "Connected to 02:00:00:00:00:AB (on wlan1)\n\tSSID: \\xe5\\xae\\xa2\\xe5\\x8e\\x85 Wi-Fi\n\tsignal: -57 dBm\n",
	}
	links["wlan1"] += "\trx bitrate: 143.3 MBit/s HE-MCS 11 HE-NSS 1\n\ttx bitrate: 114.7 MBit/s HE-MCS 9\n"
	read := func(preferred string) map[string]entity {
		wireless, ethernet := readNetworkLinks(root, preferred, func(name string) wifiLink {
			return parseWiFiLink(links[name])
		})
		states := make(map[string]entity)
		addNetworkLinkStates(states, wireless, ethernet)
		return states
	}
	states := read("eth0")
	if states[ethSpeedEntity].State != float64(1000) || states[wifiRxRateEntity].State != "unavailable" {
		t.Fatalf("mixed interfaces: %v", states)
	}
	if states[wifiConnectedEntity].State != true || states[ethConnectedEntity].State != true ||
		states[wifiSSIDEntity].State != "Guest" {
		t.Fatalf("Wi-Fi and Ethernet should both be connected with Ethernet as the default route: %+v", states)
	}
	states = read("wlan1")
	if states[wifiRxRateEntity].State != 143.3 || states[wifiTxRateEntity].State != 114.7 {
		t.Fatalf("incorrect RX/TX rates: %v", states)
	}
	speed("eth0", "-1")
	if read("eth0")[ethSpeedEntity].State != "unavailable" {
		t.Fatal("unknown speed exposed as a number")
	}
	speed("eth0", "1000")
	if states[wifiSSIDEntity].State != "客厅 Wi-Fi" ||
		states[wifiBSSIDEntity].State != "02:00:00:00:00:ab" ||
		states[wifiSignalEntity].State != -57 || states[wifiSignalEntity].Attributes["unit_of_measurement"] != "dBm" {
		t.Fatalf("incorrect readings from the preferred wireless interface: %+v", states)
	}

	if err := os.WriteFile(filepath.Join(root, "eth0", "carrier"), []byte("0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	states = read("wlan1")
	if states[ethConnectedEntity].State != false || states[wifiConnectedEntity].State != true {
		t.Fatalf("active wireless and virtual interfaces should not be counted as Ethernet: %+v", states)
	}

	links["wlan0"], links["wlan1"] = "Not connected.\n", "Not connected.\n"
	states = read("")
	for _, key := range []string{wifiSpeedEntity, wifiRxRateEntity, wifiTxRateEntity, ethSpeedEntity} {
		if states[key].State != "unavailable" || states[key].Attributes["unit_of_measurement"] != "Mbit/s" {
			t.Fatalf("stale or missing metadata for %s", key)
		}
	}
	if states[wifiConnectedEntity].State != false || states[ethConnectedEntity].State != false ||
		states[wifiSSIDEntity].State != "unavailable" || states[wifiBSSIDEntity].State != "unavailable" ||
		states[wifiSignalEntity].State != "unavailable" {
		t.Fatalf("disconnected links should have no stale Wi-Fi readings: %+v", states)
	}

	links["wlan0"] = "Connected to 00:11:22:33:44:55 (on wlan0)\n\tSSID: Guest\n"
	states = read("")
	if states[wifiConnectedEntity].State != true || states[wifiSignalEntity].State != "unavailable" {
		t.Fatalf("a missing signal reading should preserve the association: %+v", states)
	}
}

func TestNetworkBitrateUnits(t *testing.T) {
	for raw, want := range map[string]float64{"1.2 GBit/s": 1200, "500 KBit/s": 0.5, "1 MBit/s": 1, "0 MBit/s": 0, "NaN MBit/s": 0, "unknown": 0, "10 MB/s": 0} {
		if got := parseLinkMbps(raw); got != want {
			t.Errorf("%q = %f, want %f", raw, got, want)
		}
	}
}
