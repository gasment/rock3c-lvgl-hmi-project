package main

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const deviceNameEntity = "panel.device_name"

var deviceIDPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,29}[a-z0-9])?$`)

func systemHostname() string {
	name, _ := os.Hostname()
	if name = strings.TrimSpace(name); name == "" {
		return "rock-3c"
	}
	return strings.ToValidUTF8(name, "�")
}

func validateDeviceNames(name, id string) error {
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 30 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("设备名称最多 30 个字符，不能包含控制字符")
	}
	if id != "" && !deviceIDPattern.MatchString(id) {
		return errors.New("设备标识限 31 位小写字母、数字或连字符，首尾不可用连字符")
	}
	return nil
}

func (s settings) nativeNodeName() string {
	if s.DeviceID != "" {
		return s.DeviceID
	}
	return nativeName
}

func (s settings) nativeDisplayName() string {
	if s.DeviceName != "" {
		return s.DeviceName
	}
	return nativeFriendlyName
}

// Keep API-visible metadata separate from settings, which also holds credentials.
// Cached under g.mu so per-frame snapshots need no I/O or new attributes map.
type deviceInfo struct {
	DeviceName         string `json:"device_name"`
	DeviceID           string `json:"device_id"`
	Hostname           string `json:"hostname"`
	MAC                string `json:"mac"`
	DisplayName        string `json:"display_name"`
	NativeName         string `json:"native_name"`
	NativeFriendlyName string `json:"native_friendly_name"`
	sensor             entity
}

func newDeviceInfo(s settings, mac string) deviceInfo {
	d := deviceInfo{DeviceName: s.DeviceName, DeviceID: s.DeviceID, Hostname: systemHostname(), MAC: mac,
		DisplayName: s.DeviceName, NativeName: s.nativeNodeName(), NativeFriendlyName: s.nativeDisplayName()}
	if d.DisplayName == "" {
		d.DisplayName = d.Hostname
	}
	d.sensor = entity{State: d.DisplayName, Attributes: object{
		"friendly_name": "设备名称", "device_id": d.NativeName, "hostname": d.Hostname, "model": "ROCK 3C",
	}}
	return d
}

func (g *gateway) deviceInfoAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var req struct {
			Name *string `json:"device_name"`
			ID   *string `json:"device_id"`
		}
		if !decode(w, r, &req) {
			return
		}
		if req.Name == nil || req.ID == nil {
			failure(w, 400, "请同时提交设备名称和设备标识，留空可恢复默认值")
			return
		}
		name, id := strings.TrimSpace(*req.Name), strings.TrimSpace(*req.ID)
		if err := validateDeviceNames(name, id); err != nil {
			failure(w, 400, err)
			return
		}
		if err := g.saveDeviceNames(name, id); err != nil {
			failure(w, 500, "无法保存设备信息")
			return
		}
	}
	g.mu.Lock()
	d := g.deviceInfo
	g.mu.Unlock()
	jsonResponse(w, 200, d)
}

func (g *gateway) saveDeviceNames(name, id string) error {
	g.configMu.Lock()
	defer g.configMu.Unlock()
	updated := g.config
	if updated.DeviceName == name && updated.DeviceID == id {
		return nil
	}
	updated.DeviceName, updated.DeviceID = name, id
	if err := g.commitSettings(updated); err != nil {
		return err
	}
	// Only disconnect existing clients after a successful atomic settings write.
	g.native.updateDeviceName(updated)
	return nil
}

var devicePages = template.Must(template.ParseFS(adminFiles, "web/login.html", "web/admin.html", "web/editor.html"))

func (g *gateway) devicePage(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		d := g.deviceInfo
		g.mu.Unlock()
		// Never pass private settings, hostname, MAC or the node ID to the public login page.
		data := struct{ Brand, EditorName, DeviceName, DeviceID string }{Brand: d.NativeFriendlyName}
		if page == "editor.html" {
			data.DeviceName, data.DeviceID = d.DeviceName, d.DeviceID
			data.EditorName = d.DeviceName
			if data.EditorName == "" {
				data.EditorName = "ROCK 3C"
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := devicePages.ExecuteTemplate(w, page, data); err != nil {
			log.Printf("渲染页面 %s 失败：%v", page, err)
		}
	}
}
