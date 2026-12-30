package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	wifiScanEntity   = "panel.wifi_scan"
	wifiSwitchEntity = "panel.wifi_connection"
)

type wifiNetwork struct {
	SSID   string "json:\"ssid\""
	Signal int    "json:\"signal\""
}

type wifiRuntime struct {
	scanStatus, scanError                             string
	switchStatus, switchError                         string
	profile, iface, reconnectProfile, profilePassword string
	networks                                          []wifiNetwork
	busy                                              bool
}

func nmcli(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "nmcli", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		// Keep NetworkManager output out of state and logs as it can include secrets.
		if ctx.Err() != nil {
			return "", errors.New("NetworkManager 操作超时")
		}
		var failure *exec.ExitError
		if errors.As(err, &failure) {
			message := strings.ToLower(string(failure.Stderr))
			switch {
			case strings.Contains(message, "not authorized"), strings.Contains(message, "permission denied"), strings.Contains(message, "insufficient privileges"):
				return "", errors.New("HMI 服务账号未获 NetworkManager 授权")
			case strings.Contains(message, "secrets"), strings.Contains(message, "password"):
				return "", errors.New("Wi-Fi 认证失败，请检查密码")
			default:
				return "", errors.New("NetworkManager 无法完成 Wi-Fi 操作")
			}
		}
		return "", errors.New("无法运行 nmcli")
	}
	return string(out), nil
}

func nmcliFields(line string) []string {
	var fields []string
	var field strings.Builder
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\\' && i+1 < len(line) {
			i++
			field.WriteByte(line[i])
		} else if ch == ':' {
			fields = append(fields, field.String())
			field.Reset()
		} else {
			field.WriteByte(ch)
		}
	}
	return append(fields, field.String())
}

func wifiNetworks(raw string) []wifiNetwork {
	best := make(map[string]int)
	for _, line := range strings.Split(raw, "\n") {
		fields := nmcliFields(line)
		if len(fields) != 2 || !validWiFiSSID(fields[0]) {
			continue
		}
		strength, err := strconv.Atoi(fields[1])
		if err != nil || strength < 0 || strength > 100 {
			continue
		}
		if existing, found := best[fields[0]]; !found || strength > existing {
			best[fields[0]] = strength
		}
	}
	result := make([]wifiNetwork, 0, len(best))
	for name, signal := range best {
		result = append(result, wifiNetwork{name, signal})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Signal != result[j].Signal {
			return result[i].Signal > result[j].Signal
		}
		return result[i].SSID < result[j].SSID
	})
	return result
}

func validWiFiSSID(ssid string) bool {
	return ssid != "" && len(ssid) <= 32 && utf8.ValidString(ssid) && strings.IndexFunc(ssid, unicode.IsControl) == -1
}

func wifiInterface(raw string) string {
	var fallback string
	for _, line := range strings.Split(raw, "\n") {
		fields := nmcliFields(line)
		if len(fields) != 3 || fields[0] == "" || fields[1] != "wifi" ||
			fields[2] == "unmanaged" || fields[2] == "unavailable" {
			continue
		}
		if fields[2] == "connected" {
			return fields[0]
		}
		if fallback == "" {
			fallback = fields[0]
		}
	}
	return fallback
}

func wifiOption(data object, key string) (string, error) {
	if data[key] == nil {
		return "", nil
	}
	value, ok := data[key].(string)
	if !ok {
		return "", fmt.Errorf("%s 需要文本值", key)
	}
	return value, nil
}

func (g *gateway) wifiCommand(id, action string, data object) error {
	scan := id == wifiScanEntity && action == "wifi-scan"
	if !scan && (id != wifiSwitchEntity || !slices.Contains([]string{"toggle", "turn_on", "turn_off", "switch.toggle", "switch.turn_on", "switch.turn_off"}, action)) {
		return errors.New("未知 Wi-Fi 动作")
	}
	ssid, err := wifiOption(data, "ssid")
	if err != nil {
		return err
	}
	password, err := wifiOption(data, "password")
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	connected := g.system[wifiConnectedEntity].State == true
	turnOn := action == "turn_on" || action == "switch.turn_on" ||
		((action == "toggle" || action == "switch.toggle") && !connected)
	_, selected := data["ssid"]
	if turnOn && ((selected && !validWiFiSSID(ssid)) ||
		(password != "" && (ssid == "" || len(password) > 256 || strings.IndexFunc(password, unicode.IsControl) != -1))) {
		return errors.New("SSID 或 Wi-Fi 密码格式无效")
	}
	if g.wifi.busy {
		if scan && g.wifi.scanStatus == "scanning" {
			return nil
		}
		return errors.New("正在执行 Wi-Fi 操作")
	}
	g.wifi.busy = true
	if scan {
		g.wifi.scanStatus, g.wifi.scanError = "scanning", ""
	} else if turnOn {
		g.wifi.switchStatus, g.wifi.switchError = "connecting", ""
	} else {
		g.wifi.switchStatus, g.wifi.switchError = "disconnecting", ""
	}
	profile, lastIface := g.wifi.profile, g.wifi.iface
	reconnect, savedPassword := g.wifi.reconnectProfile, g.wifi.profilePassword
	g.publishLocalLocked(nil, wifiSwitchEntity)
	go g.runWiFi(scan, turnOn, ssid, password, profile, lastIface, reconnect, savedPassword)
	return nil
}

func (g *gateway) runWiFi(scan, turnOn bool, ssid, password, profile, lastIface, reconnect, savedPassword string) {
	ctx, cancel := context.WithTimeout(g.ha.ctx, 48*time.Second)
	defer cancel()
	status := "ready"
	var networks []wifiNetwork
	newProfile := ""
	disconnectedProfile := ""
	devices, err := nmcli(ctx, "-t", "--escape", "yes", "-f", "DEVICE,TYPE,STATE", "device", "status")
	iface := wifiInterface(devices)
	switch {
	case err != nil:
	case iface == "":
		err = errors.New("未找到可用的 NetworkManager Wi-Fi 网卡")
	case scan:
		var output string
		output, err = nmcli(ctx, "-w", "15", "-t", "--escape", "yes", "-f", "SSID,SIGNAL", "device", "wifi", "list", "ifname", iface, "--rescan", "yes")
		if err == nil {
			networks = wifiNetworks(output)
		}
	case !turnOn:
		active, queryErr := nmcli(ctx, "-t", "--escape", "yes", "-f", "UUID,TYPE,DEVICE", "connection", "show", "--active")
		if queryErr != nil {
			err = queryErr
		} else {
			for _, line := range strings.Split(active, "\n") {
				fields := nmcliFields(line)
				if len(fields) == 3 && fields[2] == iface && (fields[1] == "wifi" || fields[1] == "802-11-wireless") {
					disconnectedProfile = fields[0]
					break
				}
			}
			if disconnectedProfile != "" {
				_, err = nmcli(ctx, "-w", "12", "device", "disconnect", iface)
			}
		}
		status = "disconnected"
	case ssid == "" && reconnect != "" && lastIface == iface:
		secret := ""
		if reconnect == profile {
			secret = savedPassword
		}
		err = activateWiFi(ctx, iface, reconnect, secret)
		status = "connected"
	case ssid == "":
		_, err = nmcli(ctx, "-w", "25", "device", "connect", iface)
		status = "connected"
	case password == "":
		_, err = nmcli(ctx, "-w", "25", "device", "wifi", "connect", ssid, "ifname", iface, "private", "yes")
		status = "connected"
	default:
		newProfile, err = connectWiFiWithPassword(ctx, iface, ssid, password)
		status = "connected"
	}
	if err == nil && turnOn && ssid != "" && profile != "" && profile != newProfile {
		_, _ = nmcli(ctx, "-w", "4", "connection", "delete", "uuid", profile)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wifi.busy = false
	if scan {
		g.wifi.scanStatus = status
		if err == nil {
			g.wifi.networks = networks
		} else {
			g.wifi.scanStatus, g.wifi.scanError = "error", err.Error()
		}
	} else {
		g.wifi.switchStatus = status
		if err != nil {
			g.wifi.switchStatus, g.wifi.switchError = "error", err.Error()
		} else if newProfile != "" {
			g.wifi.profile, g.wifi.iface = newProfile, iface
			g.wifi.reconnectProfile, g.wifi.profilePassword = newProfile, password
		} else if disconnectedProfile != "" {
			g.wifi.reconnectProfile, g.wifi.iface = disconnectedProfile, iface
		} else if turnOn && ssid != "" {
			g.wifi.profile, g.wifi.profilePassword, g.wifi.reconnectProfile = "", "", ""
		}
	}
	g.publishLocalLocked(nil, wifiSwitchEntity)
}

func connectWiFiWithPassword(ctx context.Context, iface, ssid, password string) (string, error) {
	bytes := randomBytes(16)
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	uuid := fmt.Sprintf("%x-%x-%x-%x-%x", bytes[:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
	keyMgmt := "wpa-psk"
	securityOutput, _ := nmcli(ctx, "-w", "5", "-t", "--escape", "yes", "-f", "SSID,SECURITY", "device", "wifi", "list", "ifname", iface, "--rescan", "no")
	for _, line := range strings.Split(securityOutput, "\n") {
		fields := nmcliFields(line)
		if len(fields) != 2 || fields[0] != ssid {
			continue
		}
		if strings.Contains(fields[1], "WPA2") || strings.Contains(fields[1], "WPA1") {
			keyMgmt = "wpa-psk"
			break
		}
		if strings.Contains(fields[1], "WPA3") {
			keyMgmt = "sae"
		}
	}
	_, err := nmcli(ctx, "-w", "6", "connection", "add", "save", "no", "type", "wifi", "ifname", iface,
		"con-name", "ROCK 3C LVGL HMI Wi-Fi "+uuid[:8], "ssid", ssid, "connection.uuid", uuid,
		"connection.permissions", "user:"+gatewayServiceAccount, "connection.autoconnect", "no", "wifi-sec.key-mgmt", keyMgmt)
	if err != nil {
		return "", err
	}
	err = activateWiFi(ctx, iface, uuid, password)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = nmcli(cleanup, "-w", "4", "connection", "delete", "uuid", uuid)
		return "", err
	}
	return uuid, nil
}

func activateWiFi(ctx context.Context, iface, uuid, password string) error {
	args := []string{"-w", "25", "connection", "up", "uuid", uuid, "ifname", iface}
	if password == "" {
		_, err := nmcli(ctx, args...)
		return err
	}
	file, err := os.CreateTemp("", "lvgl-hmi-wifi-*")
	if err != nil {
		return errors.New("创建 Wi-Fi 临时凭据失败")
	}
	defer os.Remove(file.Name())
	_, err = fmt.Fprintln(file, "802-11-wireless-security.psk:"+password)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.New("写入 Wi-Fi 临时凭据失败")
	}

	_, err = nmcli(ctx, append(args, "passwd-file", file.Name())...)
	return err
}

func (g *gateway) addWifiEntities(entities map[string]entity) {
	scan := g.wifi.scanStatus
	if scan == "" {
		scan = "idle"
	}
	networks := g.wifi.networks
	if networks == nil {
		networks = []wifiNetwork{}
	}
	entities[wifiScanEntity] = entity{scan, object{"networks": networks, "error": g.wifi.scanError}}
	status := g.wifi.switchStatus
	if status == "" {
		status = "idle"
	}
	connected := "off"
	if g.system[wifiConnectedEntity].State == true {
		connected = "on"
	}
	entities[wifiSwitchEntity] = entity{connected, object{"status": status, "error": g.wifi.switchError}}
}
