package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"rock3c_lvgl_hmi"
	"rock3c_lvgl_hmi/backend/ai/npu"
)

//go:embed web/* editor/model_3d/*.js
var adminFiles embed.FS

const maxBody = 4 << 20
const sessionTTL = 12 * time.Hour
const adminCookie = "hmi_session"
const displayCookie = "hmi_display"
const kernelVersionEntity = "panel.kernel_version"

type gateway struct {
	editors                editSessions
	pins                   pinStore
	panelCSS               map[string]string
	actions                actionScheduler
	panel                  panelRuntime
	data, dist, displayKey string
	assetRoot              *os.Root
	resourceIndex          map[string]resourceRecord
	resourceSweep          time.Time
	versions               release.Versions
	account                account
	systemManagement       systemManagement
	performance            performanceCapture
	mu                     sync.Mutex
	configMu               sync.Mutex
	layoutWork             sync.Mutex
	loginWork              sync.Mutex
	hardwareRead           sync.Mutex
	config                 settings
	deviceInfo             deviceInfo
	project                project
	cssVariables           cssVariableState
	automation             automationEngine
	automationValues       map[string]string
	automationStyleEpoch   uint64
	automationPanel        bool
	displayPrefs           displaySettings
	backlightWork          sync.Mutex
	i2cScan                sync.RWMutex
	i2cResults             map[int][]string
	backlightPrefs         backlightSettings
	backlightInput         chan struct{}
	inputMonitors          map[string]string
	backlightRuntime       backlightRuntime
	resolvedTheme          string
	themeTimer             *time.Timer
	lightSensor            lightSensor
	light                  lightReadout
	calendar               calendarSensor
	climateSensor          climateSensor
	climate                climateReadout
	radarSensor            radarSensor
	radar                  radarReading
	audio                  audioRuntime
	audioPrefs             audioSettings
	gpio                   gpioRuntime
	gpioEntities           map[string]entity
	sessions               map[string]time.Time
	failures               []time.Time
	listeners              map[chan struct{}]struct{}
	panelListeners         map[chan struct{}]struct{}
	deltaListeners         map[chan struct{}]*haDelta
	pendingHA              map[string]struct{}
	bindingPreview         previewState
	actionCache            actionCache
	history                entityHistory
	assistant              deviceAssistant
	haTimes                map[string]entityTimes
	local, remote          map[string]entity
	system                 map[string]entity
	cpuSample              cpuTimes
	wifiSpeed              wifiSpeedCache
	wifi                   wifiRuntime
	nativeConnected        bool
	kernelVersion          string
	haState                string
	hw                     hardware
	ha                     homeAssistant
	native                 *nativeAPI
	started                time.Time
}

func openGateway(ctx context.Context, data, dist, nativeBind string, nativePort int) (*gateway, error) {
	versions, err := release.ProjectVersions()
	if err != nil {
		return nil, err
	}
	g := &gateway{backlightInput: make(chan struct{}, 1), data: data, dist: dist, versions: versions, project: emptyProject(), sessions: map[string]time.Time{},
		listeners: map[chan struct{}]struct{}{}, panelListeners: map[chan struct{}]struct{}{},
		deltaListeners: map[chan struct{}]*haDelta{}, haState: "disabled", started: time.Now()}
	g.gpio.store = newGPIOFDStore()
	kernel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	g.kernelVersion = strings.TrimSpace(string(kernel))
	if err := readJSON(filepath.Join(data, "account.json"), &g.account); err != nil {
		return nil, fmt.Errorf("读取管理员账号失败，请先运行 init：%w", err)
	}
	if err := g.loadSystemManagement(); err != nil {
		return nil, fmt.Errorf("系统管理设置：%w", err)
	}
	if err := g.loadPerformance(); err != nil {
		return nil, fmt.Errorf("性能诊断设置：%w", err)
	}
	if err := optionalJSON(filepath.Join(data, "settings.json"), &g.config); err != nil {
		return nil, err
	}
	if err := validateDeviceNames(g.config.DeviceName, g.config.DeviceID); err != nil {
		return nil, err
	}
	if err := optionalJSON(filepath.Join(data, "layout.json"), &g.project); err != nil {
		return nil, err
	}
	if err := optionalJSON(filepath.Join(data, cssVariablesFile), &g.cssVariables); err != nil {
		return nil, err
	}
	if g.cssVariables.Values == nil {
		g.cssVariables.Values = map[string]string{}
	}
	g.displayPrefs = defaultDisplaySettings()
	if err := optionalJSON(filepath.Join(data, displaySettingsFile), &g.displayPrefs); err != nil {
		return nil, err
	}
	if err := g.displayPrefs.validate(); err != nil {
		return nil, fmt.Errorf("显示设置: %w", err)
	}
	if err := g.loadCalendar(time.Now()); err != nil {
		return nil, fmt.Errorf("日历传感器设置: %w", err)
	}
	if err := g.loadSensors(); err != nil {
		return nil, fmt.Errorf("传感器设置: %w", err)
	}
	if err := g.loadRadar(); err != nil {
		return nil, err
	}
	if err := g.loadClimateSensor(); err != nil {
		return nil, fmt.Errorf("温湿度传感器设置: %w", err)
	}
	g.resolvedTheme = g.displayPrefs.effectiveTheme(time.Now(), nil)
	if err := validateLayout(g.project.Layout); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(data, "layout.json")); os.IsNotExist(err) {
		g.project = blankWorkspace()
	}
	// Compiled action programs are process-local, even with a cached scene.
	if isEditor(g.project.Layout) {
		if err := g.compileStyles(&g.project); err != nil {
			return nil, err
		}
	}
	file := filepath.Join(data, "display-key")
	key, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		key = []byte(token() + "\n")
		err = writePrivate(file, key)
	}
	if err != nil {
		return nil, err
	}
	g.displayKey = strings.TrimSpace(string(key))
	if !displayKeyPattern.MatchString(g.displayKey) {
		return nil, errors.New("板载显示密钥格式无效")
	}
	identity := struct{ MAC string }{}
	identityFile := filepath.Join(data, "identity.json")
	if err := optionalJSON(identityFile, &identity); err != nil {
		return nil, err
	}
	if identity.MAC == "" {
		var parts []string
		for _, b := range append([]byte{2}, randomBytes(5)...) {
			parts = append(parts, fmt.Sprintf("%02x", b))
		}
		identity.MAC = strings.Join(parts, ":")
		if err := writeJSON(identityFile, object{"mac": identity.MAC}); err != nil {
			return nil, err
		}
	}
	if err := g.loadBacklight(); err != nil {
		return nil, fmt.Errorf("背光设置: %w", err)
	}
	if slices.Contains(inventory()["backlight"], g.backlightPrefs.Device) {
		g.hw.setPath(g.backlightPrefs.Device)
	}
	g.local = g.hw.read()
	g.remote = map[string]entity{}
	g.ha = homeAssistant{ctx: ctx, change: g.setHAStates, update: g.updateHAState, aiRegistryChanged: g.assistant.refresh}
	g.native = newNativeAPI(nativeBind, nativePort, identity.MAC, g)
	g.deviceInfo = newDeviceInfo(g.config, identity.MAC)
	if err := g.loadAudio(ctx); err != nil {
		return nil, fmt.Errorf("音频设置：%w", err)
	}
	if err := g.loadGPIO(); err != nil {
		return nil, fmt.Errorf("GPIO 设置：%w", err)
	}
	if err := g.native.loadEntityExposure(); err != nil {
		return nil, fmt.Errorf("ESPHome 实体清单：%w", err)
	}
	if err := g.initAutomation(ctx); err != nil {
		return nil, fmt.Errorf("自动化脚本：%w", err)
	}
	g.initAssistant(ctx)
	context.AfterFunc(ctx, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.cancelThemeTimerLocked()
	})
	return g, nil
}

func signalUpdate(client chan struct{}) {
	select {
	case client <- struct{}{}:
	default:
	}
}

// notify requires g.mu. Wake-up notifications collapse rapid changes between snapshots.
func (g *gateway) notify() {
	signalUpdate(g.automation.wake)
	for client := range g.listeners {
		signalUpdate(client)
	}
	for client := range g.panelListeners {
		signalUpdate(client)
	}
	for client := range g.deltaListeners {
		signalUpdate(client)
	}
}

func (g *gateway) refreshHardware() {
	g.hardwareRead.Lock()
	defer g.hardwareRead.Unlock()
	current := g.hw.read()
	g.mu.Lock()
	defer g.mu.Unlock()
	signalUpdate(g.systemManagement.wake)
	if !reflect.DeepEqual(g.local, current) {
		if g.local[powerEntity].State == "off" && current[powerEntity].State == "on" {
			g.backlightRuntime.wakeGeneration++
		}
		g.local = current
		g.syncInputGateLocked()
		g.publishLocalLocked(current, nativeLightEntity)
	}
}

func (g *gateway) pollHardware(ctx context.Context) {
	g.refreshSystem()
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			g.refreshHardware()
			g.refreshSystem()
			g.refreshTheme(time.Now())
		}
	}
}

func (g *gateway) localStates() map[string]entity {
	g.mu.Lock()
	defer g.mu.Unlock()
	return maps.Clone(g.local)
}

func (g *gateway) snapshot() object {
	return g.snapshotFor(nil)
}

func (g *gateway) snapshotFor(selected []string) object {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.snapshotForLocked(selected)
}

func (g *gateway) snapshotForLocked(selected []string) object {
	return g.snapshotWithHALocked(selected, true)
}

func (g *gateway) snapshotWithHALocked(selected []string, includeHA bool) object {
	entities := make(map[string]entity)
	if selected == nil {
		size := len(g.local) + len(g.system) + 11
		if includeHA {
			size += len(g.remote)
		}
		entities = make(map[string]entity, size)
		if includeHA {
			maps.Copy(entities, g.remote)
		}
		maps.Copy(entities, g.local)
		maps.Copy(entities, g.system)
		maps.Copy(entities, g.gpioEntities)
	} else {
		for _, id := range selected {
			if state, ok := g.publishedLocalLocked(id); ok {
				entities[id] = state
				continue
			}
			if state, ok := g.remote[id]; ok {
				entities[id] = state
			}
		}
	}
	g.addPanelEntitiesLocked(entities, "")
	return object{"system_management": g.systemManagement.status, "entities": entities, "revision": g.project.Revision, "home_assistant": g.haState, "css_variables": g.cssVariables, "automation_variables": g.automationValues, "theme": g.resolvedTheme, "light_sensor": g.light, "climate_sensor": g.climate, "radar_sensor": g.radar, "backlight_mapping_error": g.backlightRuntime.mappingError, "screen_wake_generation": g.backlightRuntime.wakeGeneration, "screen_asleep": g.screenAsleepLocked()}
}

// An empty ID materializes the complete panel. Action plans request only
// the provider owning a selected entity, using the same values as /live.
func (g *gateway) addPanelEntitiesLocked(entities map[string]entity, id string) {
	if id == "" || id == wifiScanEntity || id == wifiSwitchEntity {
		g.addWifiEntities(entities)
	}
	if id == "" || id == themeModeEntity || id == themeSourceEntity || id == darkStartEntity || id == darkEndEntity || id == darkThresholdEntity {
		g.displayPrefs.addEntities(entities)
	}
	if id == "" || id == themeCurrentEntity {
		entities[themeCurrentEntity] = g.currentThemeLocked()
	}
	if id == "" || id == brightnessModeEntity || id == brightnessMaxLuxEntity || id == idleTimeoutEntity || id == wakeTouchEntity || id == wakeRadarEntity || id == wakeTestEntity {
		g.backlightPrefs.addEntities(entities)
	}
	if id == "" || id == nativeLightEntity {
		power, ok := g.local[powerEntity]
		light := entity{State: "unavailable"}
		if ok {
			brightness, _ := brightnessValue(g.local[levelEntity].State)
			light = entity{power.State, object{"brightness": brightness}}
		}
		entities[nativeLightEntity] = light
	}
	if id == "" || id == audioSDEnabledEntity || id == audioTouchEntity || id == audioTouchVolumeEntity || id == audioVolumeEntity {
		g.audioPrefs.addEntities(entities)
	}
	if id == "" || id == illuminanceEntity {
		entities[illuminanceEntity] = g.light.entity("lx", "illuminance")
	}
	if id == "" || id == temperatureEntity || id == humidityEntity {
		g.climate.addEntities(entities)
	}
	if id == "" || id == radarOccupancyEntity || id == radarMovingEntity || id == radarStillEntity || id == radarBluetoothEntity {
		g.radar.addEntities(entities)
	}
	if id == "" || id == haConnectedEntity {
		entities[haConnectedEntity] = entity{g.haState == "online", object{}}
	}
	if id == "" || id == nativeConnectedEntity {
		entities[nativeConnectedEntity] = entity{g.nativeConnected, object{}}
	}
	if id == "" || id == deviceNameEntity {
		entities[deviceNameEntity] = g.deviceInfo.sensor
	}
	if id == "" || id == kernelVersionEntity {
		kernel := g.kernelVersion
		if kernel == "" {
			kernel = "unavailable"
		}
		entities[kernelVersionEntity] = entity{State: kernel, Attributes: object{"friendly_name": "Linux 内核版本"}}
	}
	if id == "" || id == frontendVersionEntity {
		entities[frontendVersionEntity] = entity{State: g.versions.Frontend, Attributes: object{"friendly_name": "前端版本"}}
	}
	if id == "" || id == backendVersionEntity {
		entities[backendVersionEntity] = entity{State: g.versions.Backend, Attributes: object{"friendly_name": "后端版本"}}
	}
	if id == "" || id == panelCalendarEntity {
		entities[panelCalendarEntity] = g.calendar.published
	}
	g.addAssistantEntitiesLocked(entities, id)
	if id == "" || id == panelDateTimeEntity {
		entities[panelDateTimeEntity] = panelDateTime(time.Now())
	}
	if id == "" || id == panelRuntimeEntity {
		entities[panelRuntimeEntity] = g.panel.runtimeEntity(time.Now())
	}
	if id == "" || id == captureEntity || id == durationEntity || id == captureStatusEntity {
		g.performance.addEntities(entities)
	}
	if id == "" || id == systemRebootEntity || id == temporaryTTYEntity || id == panelRestartEntity {
		for _, id := range []string{systemRebootEntity, temporaryTTYEntity, panelRestartEntity} {
			entities[id] = entity{Attributes: object{"type": "button"}}
		}
	}
}

func jsonResponse(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func failure(w http.ResponseWriter, code int, err any) {
	jsonResponse(w, code, object{"error": fmt.Sprint(err)})
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	return decodeLimited(w, r, value, maxBody)
}

func decodeLimited(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	err := reader.Decode(value)
	if err == nil && reader.Decode(new(any)) == io.EOF {
		return true
	}
	var max *http.MaxBytesError
	if errors.As(err, &max) {
		failure(w, 413, fmt.Sprintf("内容超过 %d MiB", limit>>20))
	} else {
		failure(w, 400, "请求应为有效 JSON")
	}
	return false
}

func cookie(r *http.Request, key string) string {
	if value, err := r.Cookie(key); err == nil {
		return value.Value
	}
	return ""
}

func (g *gateway) admin(r *http.Request) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.sessions[cookie(r, adminCookie)])
}

func (g *gateway) display(r *http.Request) bool {
	allowed := false
	switch r.Method {
	case http.MethodPost:
		switch r.URL.Path {
		case "/api/command", "/api/css-variables", "/api/display/touch", "/api/panel/automation-session":
			allowed = true
		}
	case http.MethodGet, http.MethodHead:
		allowed = r.URL.Path == "/api/layout" || r.URL.Path == "/api/live" || r.URL.Path == "/api/panel/bindings" || strings.HasPrefix(r.URL.Path, "/assets/")
	}
	if !allowed {
		return false
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	credential := cookie(r, displayCookie)
	if r.Header.Get("Origin") == "" {
		if value := r.Header.Get("X-HMI-Display-Key"); value != "" {
			credential = value
		}
	}
	return ip == "127.0.0.1" && host == "127.0.0.1" &&
		subtle.ConstantTimeCompare([]byte(credential), []byte(g.displayKey)) == 1
}

func (g *gateway) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		if r.URL.Path != "/login" && r.URL.Path != "/api/login" &&
			!slices.Contains([]string{"/login-assets/admin.css", "/login-assets/admin.js", "/login-assets/login.js"}, r.URL.Path) &&
			!g.admin(r) && !g.display(r) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				failure(w, 401, "请重新登录")
			} else {
				http.Redirect(w, r, "/login", 302)
			}
			return
		}
		if r.Method == "PUT" || r.Method == "POST" || r.Method == "DELETE" {
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			origin := r.Header.Get("Origin")
			if media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
				(origin != "" && origin != scheme+"://"+r.Host) {
				failure(w, 403, "请求来源或格式无效")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (g *gateway) login(w http.ResponseWriter, r *http.Request) {
	if !g.loginWork.TryLock() {
		failure(w, 429, "登录正在验证，请稍后再试")
		return
	}
	defer g.loginWork.Unlock()
	var req struct{ Username, Password string }
	if !decode(w, r, &req) {
		return
	}
	if len(req.Password) > 256 {
		failure(w, 400, "请输入有效密码")
		return
	}
	now := time.Now()
	if !g.recordPasswordAttempt(now) {
		failure(w, 429, "登录尝试过多，请稍后再试")
		return
	}
	candidate, err := passwordHash(req.Password, g.account.Salt)
	if err != nil || req.Username != g.account.Username || subtle.ConstantTimeCompare([]byte(candidate), []byte(g.account.Hash)) != 1 {
		failure(w, 401, "用户名或密码错误")
		return
	}
	key := token()
	g.mu.Lock()
	g.failures = slices.DeleteFunc(g.failures, func(t time.Time) bool { return t.Equal(now) })
	maps.DeleteFunc(g.sessions, func(_ string, t time.Time) bool { return !now.Before(t) })
	delete(g.sessions, cookie(r, adminCookie))
	g.sessions[key] = now.Add(sessionTTL)
	g.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: key, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, MaxAge: int(sessionTTL.Seconds())})
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) logout(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	delete(g.sessions, cookie(r, adminCookie))
	g.notify()
	g.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) layout(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" || r.Method == "HEAD" {
		g.mu.Lock()
		value := g.project
		g.mu.Unlock()
		jsonResponse(w, 200, value)
		return
	}
	var input project
	if !decodeLimited(w, r, &input, 3*maxBody) {
		return
	}
	if len(input.Layout) > maxBody {
		failure(w, 413, "布局源文件超过 4 MiB")
		return
	}
	if err := validateLayout(input.Layout); err != nil {
		failure(w, 400, err)
		return
	}
	if err := g.compileStyles(&input); err != nil {
		failure(w, 400, err)
		return
	}
	g.layoutWork.Lock()
	defer g.layoutWork.Unlock()
	g.mu.Lock()
	currentRevision := g.project.Revision
	g.mu.Unlock()
	if input.Revision != currentRevision {
		failure(w, 409, "布局已被其他窗口保存，请重新打开编辑器")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	input.Revision++
	if err := writeJSON(filepath.Join(g.data, "layout.json"), input); err != nil {
		failure(w, 500, "无法保存布局")
		return
	}
	g.project = input
	g.beginPanelLocked("save")
	g.notify()
	jsonResponse(w, 200, object{"revision": input.Revision})
}

func (g *gateway) live(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ctrl := http.NewResponseController(w)
	mode := r.URL.Query().Get("mode")
	updates := make(chan struct{}, 1)
	changes := &haDelta{reset: true}
	g.mu.Lock()
	switch mode {
	case "panel", "connection":
		g.panelListeners[updates] = struct{}{}
	case "delta":
		g.deltaListeners[updates] = changes
	default:
		g.listeners[updates] = struct{}{}
	}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.listeners, updates)
		delete(g.panelListeners, updates)
		delete(g.deltaListeners, updates)
		g.mu.Unlock()
	}()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var last []byte
	var clock secondClock
	defer clock.stop()
	var previousLocal map[string]entity
	for g.admin(r) || g.display(r) {
		g.mu.Lock()
		var snapshot object
		var entities map[string]entity
		if mode == "connection" {
			// The API tab needs HA connectivity only, with no entity clock or snapshot.
			snapshot = object{"home_assistant": g.haState}
		} else {
			snapshot = g.snapshotWithHALocked(nil, mode != "panel" && (mode != "delta" || changes.reset))
			entities = snapshot["entities"].(map[string]entity)
			clock.arm(true, entities[panelDateTimeEntity].State)
		}
		switch mode {
		case "panel":
			maps.DeleteFunc(entities, func(id string, _ entity) bool { return !strings.HasPrefix(id, "panel.") })
		case "delta":
			snapshot["full"] = changes.reset
			if changes.reset {
				previousLocal = g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
			} else {
				changed := make(map[string]entity)
				for id, value := range entities {
					if old, found := previousLocal[id]; !found || !reflect.DeepEqual(old, value) {
						changed[id] = value
					}
				}
				var removed []string
				for id := range previousLocal {
					if _, found := entities[id]; !found {
						if remote, exists := g.remote[id]; exists {
							changed[id] = remote
						} else {
							removed = append(removed, id)
						}
					}
				}
				for id := range changes.ids {
					if _, local := entities[id]; local {
						continue
					}
					if value, found := g.remote[id]; found {
						changed[id] = value
					} else if _, wasLocal := previousLocal[id]; !wasLocal {
						removed = append(removed, id)
					}
				}
				slices.Sort(removed)
				snapshot["entities"] = changed
				if len(removed) != 0 {
					snapshot["removed_entities"] = removed
				}
				previousLocal = entities
			}
			*changes = haDelta{}
		}
		g.mu.Unlock()
		current, err := json.Marshal(snapshot)
		if err != nil {
			return
		}
		if (mode == "delta" && (len(snapshot["entities"].(map[string]entity)) != 0 || snapshot["removed_entities"] != nil)) ||
			!bytes.Equal(current, last) {
			_ = ctrl.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err = fmt.Fprintf(w, "data: %s\n\n", current); err != nil || ctrl.Flush() != nil {
				return
			}
			last = current
		}
		select {
		case <-r.Context().Done():
			return
		case <-updates:
		case <-clock.tick:
			clock.tick = nil
		case <-tick.C:
			_ = ctrl.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err = io.WriteString(w, ": keepalive\n\n"); err != nil || ctrl.Flush() != nil {
				return
			}
		}
	}
}

func (g *gateway) overview(w http.ResponseWriter, _ *http.Request) {
	g.mu.Lock()
	device := g.deviceInfo
	revision, ha := g.project.Revision, g.haState
	g.mu.Unlock()
	jsonResponse(w, 200, object{"hostname": device.Hostname, "display_name": device.DisplayName, "system": "Linux", "machine": runtime.GOARCH,
		"kernel": g.kernelVersion, "frontend_version": g.versions.Frontend, "backend_version": g.versions.Backend,
		"revision": revision, "ha_status": ha, "native_status": g.native.status(), "panel": g.panelStatus(),
		"uptime": int(time.Since(g.started).Seconds())})
}

func (g *gateway) peripherals(w http.ResponseWriter, r *http.Request) {
	devices := inventory()
	if r.Method == "PUT" {
		var req struct{ Backlight string }
		if !decode(w, r, &req) {
			return
		}
		if req.Backlight != "" && !slices.Contains(devices["backlight"], req.Backlight) {
			failure(w, 400, "请选择当前系统检测到的背光设备")
			return
		}
		g.backlightWork.Lock()
		defer g.backlightWork.Unlock()
		g.mu.Lock()
		next := g.backlightPrefs
		g.mu.Unlock()
		next.Device = req.Backlight
		if err := g.saveBacklight(next); err != nil {
			failure(w, 500, err)
			return
		}
		g.native.disconnect()
	}
	uart, uartAvailable := uartActivity()
	jsonResponse(w, 200, object{"inventory": devices, "entities": g.localStates(), "backlight": g.hw.pathName(), "npu": npu.Detect(),
		"display": displayDevices(), "i2c": g.detectedI2C(), "uart": uart, "uart_available": uartAvailable, "audio": audioOutputs(), "input": g.detectedInput()})
}

func (g *gateway) commitSettings(settings settings) error {
	if err := writeJSON(filepath.Join(g.data, "settings.json"), settings); err != nil {
		return err
	}
	g.mu.Lock()
	g.config = settings
	if g.deviceInfo.DeviceName != settings.DeviceName || g.deviceInfo.DeviceID != settings.DeviceID {
		g.deviceInfo = newDeviceInfo(settings, g.deviceInfo.MAC)
		g.publishLocalLocked(nil, deviceNameEntity)
	}
	g.mu.Unlock()
	return nil
}

func (g *gateway) apiSettings(w http.ResponseWriter, r *http.Request) {
	g.configMu.Lock()
	defer g.configMu.Unlock()
	current := g.config
	if r.Method == "PUT" {
		var req struct {
			settings
			Rotate bool `json:"rotate_key"`
		}
		if !decode(w, r, &req) {
			return
		}
		var err error
		req.HAURL, err = normalHAURL(req.HAURL)
		if err != nil {
			failure(w, 400, err)
			return
		}
		updated := current
		updated.HAURL = req.HAURL
		if value := strings.TrimSpace(req.HAToken); value != "" {
			updated.HAToken = value
		}
		if updated.HAURL == "" {
			updated.HAToken = ""
		}
		if updated.HAURL != "" && updated.HAToken == "" {
			failure(w, 400, "请填写 HA 长期访问令牌")
			return
		}
		updated.NativeEnabled = req.NativeEnabled
		if req.Rotate || (updated.NativeEnabled && updated.NativeKey == "") {
			updated.NativeKey = base64.StdEncoding.EncodeToString(randomBytes(32))
		}
		if err := g.native.configure(updated); err != nil {
			failure(w, 409, err)
			return
		}
		if err := g.commitSettings(updated); err != nil {
			_ = g.native.configure(current)
			failure(w, 500, "无法保存 API 设置")
			return
		}
		if updated.HAURL != current.HAURL || updated.HAToken != current.HAToken {
			g.ha.configure(updated.HAURL, updated.HAToken)
		}
		current = updated
	}
	g.mu.Lock()
	ha := g.haState
	g.mu.Unlock()
	jsonResponse(w, 200, object{"ha_url": current.HAURL, "has_ha_token": current.HAToken != "", "ha_status": ha,
		"backlight": g.hw.pathName(), "native_enabled": current.NativeEnabled, "native_status": g.native.status(),
		"native_key": current.NativeKey, "native_bind": g.native.bind, "native_port": g.native.port})
}

func (g *gateway) command(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Binding      any
		Action       string
		Data, Target object
	}
	if !decode(w, r, &req) {
		return
	}
	if err := g.scheduleCommand(r.Context(), req.Binding, req.Action, req.Data, req.Target); err != nil {
		failure(w, 400, err)
		return
	}
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) executeCommand(ctx context.Context, binding any, action string, data, target object) error {
	if id, ok := binding.(string); ok && strings.HasPrefix(id, "panel.") {
		return g.localCommandContext(ctx, id, action, data)
	}
	if action == gpioOutputService {
		return errors.New("gpio_output 仅限本机 GPIO 输出")
	}
	return g.ha.call(ctx, binding, action, data, target)
}

func adminAsset(name string) http.HandlerFunc {
	return embeddedAsset("web/", name)
}

func embeddedAsset(prefix, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file, err := adminFiles.ReadFile(prefix + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(file))
	}
}

func (g *gateway) routes() http.Handler {
	r := http.NewServeMux()
	r.HandleFunc("GET /{$}", g.devicePage("admin.html"))
	r.HandleFunc("GET /login", g.devicePage("login.html"))
	r.HandleFunc("GET /api/device-info", g.deviceInfoAPI)
	r.HandleFunc("PUT /api/device-info", g.deviceInfoAPI)
	for _, name := range []string{"admin.css", "admin.js", "login.js"} {
		r.HandleFunc("GET /login-assets/"+name, adminAsset(name))
	}
	r.HandleFunc("POST /api/login", g.login)
	r.HandleFunc("POST /api/logout", g.logout)
	r.HandleFunc("GET /api/system", g.systemSettingsAPI)
	r.HandleFunc("PUT /api/system", g.systemSettingsAPI)
	r.HandleFunc("POST /api/system/password", g.changeAdminPassword)
	r.HandleFunc("GET /api/system/performance", g.performanceAPI)
	g.assistantRoutes(r)
	r.HandleFunc("POST /api/system/performance/stop", g.stopPerformance)
	r.HandleFunc("GET /api/system/performance/export", g.exportPerformance)
	r.HandleFunc("GET /admin/calendar.js", adminAsset("calendar.js"))
	r.HandleFunc("GET /admin/performance.js", adminAsset("performance.js"))
	r.HandleFunc("GET /admin/gpio-pulse.js", adminAsset("gpio-pulse.js"))
	r.HandleFunc("GET /api/overview", g.overview)
	r.HandleFunc("GET /api/layout", g.layout)
	r.HandleFunc("POST /api/bindings/preview", g.previewBindings)
	r.HandleFunc("POST /api/styles/preview", g.previewStyles)
	r.HandleFunc("GET /editor/style-bridge.js", adminAsset("style-bridge.js"))
	r.HandleFunc("GET /editor/code-editor.js", adminAsset("code-editor.js"))
	r.HandleFunc("GET /editor/code-editor.css", adminAsset("code-editor.css"))
	r.HandleFunc("GET /editor/movie.js", adminAsset("movie.js"))
	r.HandleFunc("GET /editor/carousel.js", adminAsset("carousel.js"))
	r.HandleFunc("GET /editor/switch.js", adminAsset("switch.js"))
	r.HandleFunc("GET /editor/roller.js", adminAsset("roller.js"))
	r.HandleFunc("GET /editor/dropdown.js", adminAsset("dropdown.js"))
	r.HandleFunc("GET /editor/roller-tick.wav", adminAsset("roller-tick.wav"))
	r.HandleFunc("GET /editor/slider.js", adminAsset("slider.js"))
	r.HandleFunc("GET /editor/keyboard.js", adminAsset("keyboard.js"))
	r.HandleFunc("GET /editor/toast.js", adminAsset("toast.js"))
	r.HandleFunc("POST /api/editor/pin", g.setPIN)
	r.HandleFunc("GET /editor", g.devicePage("editor.html"))
	r.HandleFunc("GET /editor/model-viewer.js", embeddedAsset("editor/model_3d/", "viewer.js"))
	r.HandleFunc("GET /editor/model-widget.js", embeddedAsset("editor/model_3d/", "widget.js"))
	r.HandleFunc("GET /editor/widget-references.js", adminAsset("widget-references.js"))
	r.HandleFunc("GET /editor/widget-clipboard.js", adminAsset("widget-clipboard.js"))
	for _, file := range []string{"workspace.js", "scrollbar.js", "touch.js", "gestures.js", "layout-editor.js", "buttonmatrix.js", "button.js", "line.js", "line-chart.js", "line-chart-geometry.js", "container-tree.js", "visibility.js", "workspace.css", "js-yaml-5.5.0.min.js", "js-yaml-LICENSE.txt"} {
		r.HandleFunc("GET /editor/"+file, adminAsset(file))
	}
	r.HandleFunc("GET /api/editor/widgets", widgetCatalog)
	r.HandleFunc("GET /api/editor/resources/{version}", g.resourcePreview)
	r.HandleFunc("POST /api/panel", g.managePanel)
	r.HandleFunc("GET /api/panel/bindings", g.bindingStream)
	r.HandleFunc("PUT /api/layout", g.layout)
	r.HandleFunc("GET /api/live", g.live)
	r.HandleFunc("GET /api/peripherals", g.peripherals)
	r.HandleFunc("POST /api/peripherals/i2c/scan", g.scanI2C)
	r.HandleFunc("GET /api/local-entities", g.localEntities)
	r.HandleFunc("GET /api/local-entities/{id}", g.localEntityDetail)
	r.HandleFunc("PUT /api/local-entities", g.localEntities)
	r.HandleFunc("GET /api/audio", g.audioSettingsAPI)
	r.HandleFunc("PUT /api/audio", g.audioSettingsAPI)
	r.HandleFunc("PUT /api/audio/touch", g.touchAudioSettingsAPI)
	r.HandleFunc("POST /api/audio/playback", g.audioPlaybackAPI)
	r.HandleFunc("GET /api/gpio", g.gpioSettingsAPI)
	r.HandleFunc("PUT /api/gpio", g.gpioSettingsAPI)
	r.HandleFunc("GET /api/display", g.displaySettings)
	r.HandleFunc("GET /api/display/backlight", g.backlightSettingsAPI)
	r.HandleFunc("PUT /api/display/backlight", g.backlightSettingsAPI)
	r.HandleFunc("POST /api/display/touch", g.touchDisplay)
	r.HandleFunc("POST /api/display/brightness", g.manualBrightness)
	r.HandleFunc("POST /api/display/test-wake", g.testWakeDisplay)
	r.HandleFunc("PUT /api/display", g.displaySettings)
	r.HandleFunc("GET /api/sensors/calendar", g.calendarSettings)
	r.HandleFunc("PUT /api/sensors/calendar", g.calendarSettings)
	r.HandleFunc("POST /api/sensors/calendar/test", g.testCalendar)
	r.HandleFunc("GET /api/sensors/light", g.lightSettings)
	r.HandleFunc("PUT /api/sensors/light", g.lightSettings)
	r.HandleFunc("GET /api/sensors/climate", g.climateSettings)
	r.HandleFunc("PUT /api/sensors/climate", g.climateSettings)
	r.HandleFunc("GET /api/sensors/diagnostics", g.sensorDiagnostics)
	r.HandleFunc("GET /api/sensors/radar", g.radarSettings)
	r.HandleFunc("PUT /api/sensors/radar", g.radarSettings)
	r.HandleFunc("PUT /api/peripherals", g.peripherals)
	r.HandleFunc("GET /api/settings", g.apiSettings)
	r.HandleFunc("PUT /api/settings", g.apiSettings)
	r.HandleFunc("POST /api/command", g.command)
	r.HandleFunc("POST /api/css-variables", g.persistCSSVariable)
	r.HandleFunc("GET /api/gestures", g.gestureConfig)
	r.HandleFunc("PUT /api/gestures", g.gestureConfig)
	r.HandleFunc("POST /api/gestures/validate", g.gestureConfig)
	r.HandleFunc("GET /api/automation", g.automationConfig)
	r.HandleFunc("GET /api/actions/status", g.actionDiagnostics)
	r.HandleFunc("POST /api/actions/preview", g.previewAction)
	r.HandleFunc("POST /api/actions/preview/devices", g.previewDevices)
	r.HandleFunc("POST /api/styles/preview/theme", g.previewTheme)
	r.HandleFunc("PUT /api/automation", g.automationConfig)
	r.HandleFunc("POST /api/automation/validate", g.automationConfig)
	r.HandleFunc("POST /api/automation/session", g.automationSession)
	r.HandleFunc("POST /api/panel/automation-session", func(w http.ResponseWriter, r *http.Request) {
		if !g.display(r) {
			failure(w, http.StatusForbidden, "仅本机面板可访问此会话")
			return
		}
		g.automationSession(w, r)
	})
	r.HandleFunc("GET /api/panel", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, g.panelStatus())
	})
	if g.assetRoot != nil {
		r.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(g.assetRoot.FS())))
	}
	return g.protected(r)
}

func defaultData() string {
	if value := os.Getenv("HMI_DATA_DIR"); value != "" {
		return value
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/rock3c-lvgl-hmi/data")
}

func initialize(data, user string) error {
	path := filepath.Join(data, "account.json")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("管理账号已存在或目录不可写")
	}
	if strings.TrimSpace(user) == "" {
		return errors.New("用户名不能为空")
	}
	var passwords []string
	for _, prompt := range []string{"管理密码（至少 10 字符）：", "再次输入密码："} {
		fmt.Fprint(os.Stderr, prompt)
		value, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		passwords = append(passwords, string(value))
	}
	if !validAdminPassword(passwords[0]) || passwords[0] != passwords[1] {
		return errors.New("密码长度不符或两次输入不同")
	}
	salt := hex.EncodeToString(randomBytes(16))
	hash, err := passwordHash(passwords[0], salt)
	if err != nil {
		return err
	}
	return writeJSON(path, account{user, salt, hash})
}

func run() error {
	if len(os.Args) < 2 {
		return errors.New("用法：hmi-gateway init|serve [选项]")
	}
	flags := flag.NewFlagSet(os.Args[1], flag.ContinueOnError)
	data := flags.String("data", defaultData(), "数据目录")
	switch os.Args[1] {
	case "init":
		user := flags.String("user", "admin", "管理员")
		if err := flags.Parse(os.Args[2:]); err != nil {
			return err
		}
		return initialize(*data, *user)
	case "serve":
	default:
		return errors.New("用法：hmi-gateway init|serve [选项]")
	}
	dist := flags.String("dist", ".", "资源根目录，用于默认 assets 子目录")
	assets := flags.String("assets", os.Getenv("HMI_ASSETS_DIR"), "用户资源目录，默认使用 dist 下的 assets")
	bind := flags.String("bind", "127.0.0.1", "HTTP 监听地址")
	port := flags.Int("port", 8765, "HTTP 监听端口")
	nativeBind := flags.String("native-bind", "0.0.0.0", "ESPHome 监听地址")
	nativePort := flags.Int("native-port", 6053, "ESPHome 监听端口")
	if err := flags.Parse(os.Args[2:]); err != nil {
		return err
	}
	if *port < 1 || *port > 65535 || *nativePort < 1 || *nativePort > 65535 {
		return errors.New("端口超出范围")
	}
	if err := os.MkdirAll(*data, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(*data, "gateway.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("此数据目录已有 HMI 后端在运行")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	g, err := openGateway(ctx, *data, *dist, *nativeBind, *nativePort)
	if err != nil {
		return err
	}
	// Drain pending pulse feedback before the history checkpoint, and
	// checkpoint before tearing down the native client connection.
	defer g.native.close()
	defer func() {
		if err := g.stopEntityHistory(); err != nil {
			log.Printf("保存本机实体时间失败：%v", err)
		}
	}()
	defer g.closeGPIO()
	g.restoreStartupBrightness()
	assetDirectory := *assets
	if assetDirectory == "" {
		assetDirectory = filepath.Join(*dist, "assets")
	}
	g.assetRoot, err = os.OpenRoot(assetDirectory)
	if err != nil && (*assets != "" || !errors.Is(err, os.ErrNotExist)) {
		return fmt.Errorf("读取用户资源目录失败：%w", err)
	}
	if g.assetRoot != nil {
		defer g.assetRoot.Close()
	}
	defer g.audio.close()
	listener, err := net.Listen("tcp", net.JoinHostPort(*bind, strconv.Itoa(*port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	g.startEntityHistory()
	g.ha.configure(g.config.HAURL, g.config.HAToken)
	if err := g.native.configure(g.config); err != nil {
		log.Print(err)
	}
	go g.runAutomations(ctx)
	go g.pollHardware(ctx)
	go g.runSystemPerformance(ctx)
	go g.pollInputDevices(ctx)
	go pollSensor(ctx, g.lightSensor.wake, g.sampleLight)
	go pollSensor(ctx, g.climateSensor.wake, g.sampleClimate)
	go g.runCalendar(ctx)
	go g.runRadar(ctx)
	go pollSensor(ctx, g.gpio.wake, g.sampleGPIO)
	httpServer := &http.Server{Handler: g.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	serverExit := make(chan error, 1)
	go func() { serverExit <- httpServer.Serve(listener) }()
	log.Printf("HMI 管理服务 http://%s", listener.Addr())
	g.startPanel(ctx, *port)
	go g.pollBacklight(ctx)
	select {
	case <-ctx.Done():
		err = nil
	case err = <-serverExit:
	}
	cancel()
	_ = httpServer.Close()
	return err
}

func (g *gateway) readAssetFile(name string) ([]byte, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" || strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
		return nil, os.ErrNotExist
	}
	if g.assetRoot != nil {
		file, err := g.assetRoot.Open(name)
		if err == nil {
			defer file.Close()
			return io.ReadAll(io.LimitReader(file, 64<<20))
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return os.ReadFile(filepath.Join(g.dist, "assets", name))
}

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}
