package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	wifiConnectedEntity = "panel.wifi_connected"
	ethConnectedEntity  = "panel.eth_connected"
	wifiSSIDEntity      = "panel.wifi_ssid"
	wifiBSSIDEntity     = "panel.wifi_bssid"
	wifiSignalEntity    = "panel.wifi_signal_dbm"
	wifiSpeedEntity     = "panel.wifi_link_speed"
	wifiRxRateEntity    = "panel.wifi_rx_bitrate"
	wifiTxRateEntity    = "panel.wifi_tx_bitrate"
	ethSpeedEntity      = "panel.eth_link_speed"
)

type wifiLink struct {
	iface          string
	ssid           string
	bssid          string
	signalDBM      int
	hasSignal      bool
	rxMbps, txMbps float64
	speedMbps      float64
}

func decodeSSID(value string) string {
	var result strings.Builder
	for i := 0; i < len(value); i++ {
		// iw escapes nonprintable bytes, backslashes and spaces at either end.
		if i+4 <= len(value) && value[i:i+2] == "\\x" {
			if decoded, err := strconv.ParseUint(value[i+2:i+4], 16, 8); err == nil {
				result.WriteByte(byte(decoded))
				i += 3
				continue
			}
		}
		result.WriteByte(value[i])
	}
	return result.String()
}

type ethernetLink struct {
	connected bool
	speedMbps int
}

// iw appends radio-specific details after the rate.
func parseLinkMbps(raw string) float64 {
	f := strings.Fields(raw)
	if len(f) < 2 {
		return 0
	}
	value, err := strconv.ParseFloat(f[0], 64)
	switch f[1] {
	case "KBit/s", "kBit/s":
		value /= 1000
	case "MBit/s":
	case "GBit/s":
		value *= 1000
	default:
		return 0
	}
	if err != nil || !finite(value) || value <= 0 {
		return 0
	}
	return value
}

func parseWiFiLink(raw string) wifiLink {
	header, body, _ := strings.Cut(raw, "\n")
	bssid, ok := strings.CutPrefix(header, "Connected to ")
	if !ok {
		return wifiLink{}
	}
	address, _, _ := strings.Cut(bssid, " ")
	mac, err := net.ParseMAC(address)
	if err != nil || len(mac) != 6 {
		return wifiLink{}
	}
	link := wifiLink{bssid: mac.String()}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimLeft(line, " \t")
		if ssid, found := strings.CutPrefix(line, "SSID: "); found {
			link.ssid = decodeSSID(ssid)
		}
		if rate, found := strings.CutPrefix(line, "rx bitrate:"); found {
			link.rxMbps = parseLinkMbps(rate)
		}
		if rate, found := strings.CutPrefix(line, "tx bitrate:"); found {
			link.txMbps = parseLinkMbps(rate)
		}
		if strength, found := strings.CutPrefix(line, "signal:"); found {
			fields := strings.Fields(strength)
			if len(fields) >= 2 && fields[1] == "dBm" {
				link.signalDBM, err = strconv.Atoi(fields[0])
				link.hasSignal = err == nil
			}
		}
	}
	return link
}

func readWiFiLink(ctx context.Context, name string) wifiLink {
	cmd := exec.CommandContext(ctx, "iw", "dev", name, "link")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	raw, err := cmd.Output()
	if err != nil {
		return wifiLink{}
	}
	return parseWiFiLink(string(raw))
}

func readNetworkLinks(root, preferred string, wifi func(string) wifiLink) (wifiLink, ethernetLink) {
	interfaces, _ := os.ReadDir(root)
	var wireless wifiLink
	var ethernet ethernetLink
	for _, entry := range interfaces {
		name := entry.Name()
		path := filepath.Join(root, name)
		if _, err := os.Stat(filepath.Join(path, "phy80211")); err == nil {
			// If there are multiple associations, prefer the default route's interface.
			if wireless.bssid == "" || name == preferred {
				if link := wifi(name); link.bssid != "" {
					link.iface = name
					wireless = link
				}
			}
			continue
		}
		// Physical Ethernet interfaces have a backing device and ARPHRD_ETHER type.
		if ethernet.connected && name != preferred {
			continue
		}
		if _, err := os.Stat(filepath.Join(path, "device")); err != nil {
			continue
		}
		kind, err := readInt(filepath.Join(path, "type"))
		if err == nil && kind == 1 {
			carrier, err := readInt(filepath.Join(path, "carrier"))
			if err == nil && carrier == 1 {
				speed, _ := readInt(filepath.Join(path, "speed"))
				ethernet = ethernetLink{connected: true, speedMbps: speed}
			}
		}
	}
	return wireless, ethernet
}

func addNetworkLinkStates(states map[string]entity, wireless wifiLink, ethernet ethernetLink) {
	states[wifiConnectedEntity] = entity{wireless.bssid != "", object{}}
	states[ethConnectedEntity] = entity{ethernet.connected, object{}}
	rate := func(connected bool, mbps float64) entity {
		var state any = "unavailable"
		if connected && mbps > 0 {
			state = mbps
		}
		return entity{state, object{"unit_of_measurement": "Mbit/s", "device_class": "data_rate"}}
	}
	states[wifiSpeedEntity] = rate(wireless.bssid != "", wireless.speedMbps)
	states[wifiRxRateEntity] = rate(wireless.bssid != "", wireless.rxMbps)
	states[wifiTxRateEntity] = rate(wireless.bssid != "", wireless.txMbps)
	states[ethSpeedEntity] = rate(ethernet.connected, float64(ethernet.speedMbps))

	ssid, bssid, signal := any("unavailable"), any("unavailable"), any("unavailable")
	if wireless.bssid != "" {
		bssid = wireless.bssid
		if wireless.ssid != "" {
			ssid = wireless.ssid
		}
		if wireless.hasSignal {
			signal = wireless.signalDBM
		}
	}
	states[wifiSSIDEntity] = entity{ssid, object{}}
	states[wifiBSSIDEntity] = entity{bssid, object{}}
	states[wifiSignalEntity] = entity{signal, object{"unit_of_measurement": "dBm", "device_class": "signal_strength"}}
}
