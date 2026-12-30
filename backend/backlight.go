package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const (
	backlightSettingsFile  = "backlight-settings.json"
	backlightResumeFile    = "backlight-resume.json"
	brightnessModeEntity   = "panel.brightness_mode"
	brightnessMaxLuxEntity = "panel.brightness_max_lux"
	idleTimeoutEntity      = "panel.screen_idle_timeout"
	wakeTouchEntity        = "panel.wake_on_touch"
	wakeRadarEntity        = "panel.wake_on_radar"
	wakeTestEntity         = "panel.wake_test_override"
	nativeLightEntity      = "panel.backlight_light"
	maxIdleSeconds         = 86400
)

var brightnessModes = []string{"manual", "auto"}

type backlightSettings struct {
	Device      string  `json:"device"`
	Mode        string  `json:"mode"`
	ManualLevel float64 `json:"manual_level"`
	LuxSource   string  `json:"lux_source"`
	MaxLux      float64 `json:"max_lux"`
	Mapping     string  `json:"mapping"`
	IdleSeconds int     `json:"idle_seconds"`
	WakeTouch   bool    `json:"wake_touch"`
	WakeRadar   bool    `json:"wake_radar"`
	WakeTest    bool    `json:"wake_test"`
	RadarEntity string  `json:"radar_entity"`
}

func defaultBacklightSettings(device string) backlightSettings {
	return backlightSettings{Device: device, Mode: "manual", ManualLevel: -1,
		LuxSource: illuminanceEntity, MaxLux: 1000, Mapping: "return 10 + 90 * lux / maxLux;",
		WakeTouch: true, RadarEntity: radarOccupancyEntity}
}

func validSource(id, domain string) bool {
	name, ok := strings.CutPrefix(id, domain+".")
	return ok && name != "" && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func (s backlightSettings) validate() (*goja.Program, error) {
	if !slices.Contains(brightnessModes, s.Mode) || !finite(s.ManualLevel) ||
		(s.ManualLevel != -1 && (s.ManualLevel < 0 || s.ManualLevel > 100)) {
		return nil, errors.New("请选择有效的亮度模式和 0–100% 的手动亮度")
	}
	if s.LuxSource != illuminanceEntity {
		return nil, errors.New("光照来源固定为本机光照传感器 panel.illuminance")
	}
	if !finite(s.MaxLux) || s.MaxLux <= 0 || s.MaxLux > maxLightThreshold {
		return nil, errors.New("光照上限须大于 0 且不超过 99999 lx")
	}
	if s.IdleSeconds < 0 || s.IdleSeconds > maxIdleSeconds {
		return nil, errors.New("自动息屏时间须为 0–86400 秒的整数")
	}
	if s.RadarEntity != radarOccupancyEntity {
		return nil, errors.New("雷达来源固定为本机雷达传感器 panel.occupancy")
	}
	if len(s.Mapping) > 8192 || strings.TrimSpace(s.Mapping) == "" {
		return nil, errors.New("请填写亮度映射 JavaScript，最多 8192 字节")
	}
	program, err := goja.Compile("brightness-mapping", "(function(lux, maxLux) {\n"+s.Mapping+"\n})", true)
	if err != nil {
		return nil, fmt.Errorf("亮度映射语法错误：%w", err)
	}
	return program, nil
}

func mapBrightness(program *goja.Program, lux, maxLux float64) (float64, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	result, err := boundedJS(vm, func() (goja.Value, error) {
		function, err := vm.RunProgram(program)
		if err != nil {
			return nil, err
		}
		call, ok := goja.AssertFunction(function)
		if !ok {
			return nil, errors.New("需要可执行的亮度映射")
		}
		return call(goja.Undefined(), vm.ToValue(math.Max(0, math.Min(lux, maxLux))), vm.ToValue(maxLux))
	})
	if err != nil {
		return 0, err
	}
	if kind := result.ExportType(); kind != reflect.TypeFor[int64]() && kind != reflect.TypeFor[float64]() {
		return 0, errors.New("亮度映射须返回 0–100 的数值")
	}
	value := result.ToFloat()
	if !finite(value) {
		return 0, errors.New("亮度映射须返回有限数值")
	}
	return math.Round(math.Max(0, math.Min(value, 100))), nil
}

func (s backlightSettings) addEntities(entities map[string]entity) {
	entities[brightnessModeEntity] = entity{s.Mode, object{"type": "select", "options": brightnessModes}}
	entities[brightnessMaxLuxEntity] = entity{s.MaxLux, object{"type": "number", "unit_of_measurement": "lx", "max": maxLightThreshold}}
	entities[idleTimeoutEntity] = entity{s.IdleSeconds, object{"type": "number", "min": 0, "max": maxIdleSeconds, "unit_of_measurement": "s"}}
	for id, enabled := range map[string]bool{wakeTouchEntity: s.WakeTouch, wakeRadarEntity: s.WakeRadar, wakeTestEntity: s.WakeTest} {
		state := "off"
		if enabled {
			state = "on"
		}
		entities[id] = entity{state, object{"type": "switch"}}
	}
}

type backlightRuntime struct {
	blanking       bool
	wakeGeneration uint64
	resumeLevel    float64
	idleOff        bool
	lastActivity   time.Time
	inputPending   bool
	radarOn        bool
	radarSource    string
	autoZero       bool
	lastLux        float64
	lastLevel      float64
	hasLux         bool
	mappingError   string
	program        *goja.Program
}

func (g *gateway) loadBacklight() error {
	g.backlightPrefs = defaultBacklightSettings(g.config.Backlight)
	if err := optionalJSON(filepath.Join(g.data, backlightSettingsFile), &g.backlightPrefs); err != nil {
		return err
	}
	g.backlightPrefs.LuxSource = illuminanceEntity
	g.backlightPrefs.RadarEntity = radarOccupancyEntity
	var resume struct{ Level float64 }
	if err := optionalJSON(filepath.Join(g.data, backlightResumeFile), &resume); err != nil {
		return err
	}
	if finite(resume.Level) && resume.Level > 0 && resume.Level <= 100 {
		g.backlightRuntime.resumeLevel = resume.Level
	}
	program, err := g.backlightPrefs.validate()
	g.backlightRuntime.program = program
	g.backlightRuntime.lastActivity = time.Now()
	return err
}

// Call with backlightWork held. Only brief state updates hold g.mu.
func (g *gateway) saveBacklight(next backlightSettings) error {
	next.LuxSource = illuminanceEntity
	next.RadarEntity = radarOccupancyEntity
	program, err := next.validate()
	if err != nil {
		return err
	}
	g.mu.Lock()
	old := g.backlightPrefs
	g.mu.Unlock()
	if next == old {
		return nil
	}
	if err := writeJSON(filepath.Join(g.data, backlightSettingsFile), next); err != nil {
		return fmt.Errorf("无法保存背光设置：%w", err)
	}
	if next.Device != old.Device {
		g.hw.setPath(next.Device)
		g.refreshHardware()
	}
	g.mu.Lock()
	g.backlightPrefs = next
	rt := &g.backlightRuntime
	rt.program = program
	if next.LuxSource != old.LuxSource || next.MaxLux != old.MaxLux || next.Mapping != old.Mapping || next.Mode != old.Mode || next.Device != old.Device {
		rt.hasLux = false
		rt.mappingError = ""
		rt.autoZero = false
	}
	if next.IdleSeconds != old.IdleSeconds || next.Device != old.Device {
		rt.lastActivity = time.Now()
		rt.idleOff = false
	}
	g.publishLocalLocked(nil, brightnessModeEntity)
	g.mu.Unlock()
	return nil
}

func (g *gateway) backlightSettingsAPI(w http.ResponseWriter, r *http.Request) {
	devices := inventory()["backlight"]
	if r.Method == http.MethodPut {
		var next backlightSettings
		if !decode(w, r, &next) {
			return
		}
		g.backlightWork.Lock()
		defer g.backlightWork.Unlock()
		g.mu.Lock()
		old := g.backlightPrefs
		on := g.local[powerEntity].State == "on"
		g.mu.Unlock()
		if next.Device != "" && next.Device != old.Device && !slices.Contains(devices, next.Device) {
			failure(w, 400, "请选择系统检测到的背光设备")
			return
		}
		next.ManualLevel = old.ManualLevel
		if err := g.saveBacklight(next); err != nil {
			failure(w, 400, err)
			return
		}
		if next.Device != old.Device {
			g.native.disconnect()
		}
		if next.Device != "" && slices.Contains(devices, next.Device) && next.Mode == "manual" && next.ManualLevel >= 0 &&
			(old.Device != next.Device || (on && old.Mode != next.Mode)) {
			if err := g.backlightCommandLocked(levelEntity, "number.set_value", object{"value": next.ManualLevel}); err != nil {
				failure(w, 409, fmt.Sprintf("设置已保存，亮度应用失败：%v", err))
				return
			}
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	jsonResponse(w, 200, object{"settings": g.backlightPrefs, "devices": devices, "entities": g.local, "mapping_error": g.backlightRuntime.mappingError})
}

func (g *gateway) screenAsleepLocked() bool {
	return g.backlightRuntime.blanking || g.local[powerEntity].State == "off"
}

func (g *gateway) touchDisplay(w http.ResponseWriter, r *http.Request) {
	if !g.display(r) {
		failure(w, 403, "仅本机面板可报告触控")
		return
	}
	g.recordInputActivity(time.Now(), true)
	jsonResponse(w, 200, object{})
}

func (g *gateway) recordInputActivity(now time.Time, wake bool) {
	g.recordDeviceInput(now, wake, false)
}

func (g *gateway) recordDeviceInput(now time.Time, wake, touchscreen bool) {
	g.mu.Lock()
	asleep := g.screenAsleepLocked()
	tone := touchscreen && wake && !asleep && g.audioPrefs.TouchEnabled
	if now.After(g.backlightRuntime.lastActivity) {
		g.backlightRuntime.lastActivity = now
	}
	if wake && g.backlightPrefs.WakeTouch && asleep {
		g.backlightRuntime.inputPending = true
		signalUpdate(g.backlightInput)
	}
	g.mu.Unlock()
	if tone {
		g.audio.playTouch(now)
	}
}

func (g *gateway) testWakeDisplay(w http.ResponseWriter, _ *http.Request) {
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	g.mu.Lock()
	enabled := g.backlightPrefs.WakeTest
	g.mu.Unlock()
	if !enabled {
		failure(w, 409, "请先启用并保存测试亮屏")
		return
	}
	if err := g.wakeBacklight(); err != nil {
		failure(w, 409, err)
		return
	}
	jsonResponse(w, 200, object{})
}

func (g *gateway) manualBrightness(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Device string
		Level  *float64
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Level == nil || !finite(*input.Level) || *input.Level < 0 || *input.Level > 100 {
		failure(w, 400, "亮度范围为 0–100")
		return
	}
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	g.mu.Lock()
	prefs := g.backlightPrefs
	g.mu.Unlock()
	if prefs.Mode != "manual" || input.Device == "" || prefs.Device != input.Device {
		failure(w, 409, "请先保存手动模式和背光设备")
		return
	}
	if err := g.backlightCommandLocked(levelEntity, "number.set_value", object{"value": *input.Level}); err != nil {
		failure(w, 409, err)
		return
	}
	jsonResponse(w, 200, object{"level": *input.Level})
}

// Called within the serialized backlight operations.
func (g *gateway) rememberBrightness(level float64) {
	if !finite(level) || level <= 0 || level > 100 || level == g.backlightRuntime.resumeLevel {
		return
	}
	if err := writeJSON(filepath.Join(g.data, backlightResumeFile), object{"level": level}); err != nil {
		log.Printf("无法保存背光恢复亮度：%v", err)
		return
	}
	g.backlightRuntime.resumeLevel = level
}

func (g *gateway) restoreStartupBrightness() {
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	level := g.backlightRuntime.resumeLevel
	if level <= 0 {
		level = g.backlightPrefs.ManualLevel
	}
	if level > 0 {
		if err := g.setActiveBrightness(level); err != nil {
			log.Printf("无法恢复开机背光亮度：%v", err)
		}
		return
	}
	if g.local[powerEntity].State == "on" {
		observed, _ := brightnessValue(g.local[levelEntity].State)
		g.rememberBrightness(observed)
	}
}

func (g *gateway) setActiveBrightness(level float64) error {
	if err := g.applyBacklight(levelEntity, "number.set_value", object{"value": level}); err != nil {
		return err
	}
	g.mu.Lock()
	on := g.local[powerEntity].State == "on"
	g.mu.Unlock()
	if !on && level > 0 {
		return g.applyBacklight(powerEntity, "turn_on", nil)
	}
	return nil
}

func brightnessValue(state any) (float64, bool) {
	number, err := strconv.ParseFloat(fmt.Sprint(state), 64)
	return number, err == nil && finite(number)
}

func (g *gateway) applyBacklight(id, action string, data object) error {
	g.mu.Lock()
	level, hasLevel := data["value"].(float64)
	powerAction := strings.TrimPrefix(action, "switch.")
	blanking := !g.screenAsleepLocked() && (id == levelEntity && hasLevel && level == 0 ||
		id == powerEntity && (powerAction == "turn_off" || powerAction == "toggle"))
	if blanking {
		g.backlightRuntime.blanking = true
		g.syncInputGateLocked()
		g.notify()
	}
	g.mu.Unlock()

	err := g.hw.command(id, action, data)
	if err == nil {
		g.refreshHardware()
		if id == levelEntity && hasLevel {
			g.rememberBrightness(level)
		}
	}
	if blanking {
		g.mu.Lock()
		g.backlightRuntime.blanking = false
		g.syncInputGateLocked()
		g.notify()
		g.mu.Unlock()
	}
	return err
}

func (g *gateway) wakeBacklight() error {
	g.mu.Lock()
	prefs, rt := g.backlightPrefs, g.backlightRuntime
	on := g.local[powerEntity].State == "on"
	g.backlightRuntime.lastActivity = time.Now()
	g.backlightRuntime.idleOff = false
	g.backlightRuntime.autoZero = false
	g.mu.Unlock()
	if on {
		return nil
	}
	if prefs.Mode == "auto" && rt.hasLux && rt.lastLevel > 0 {
		return g.setActiveBrightness(rt.lastLevel)
	}
	if rt.resumeLevel > 0 {
		return g.setActiveBrightness(rt.resumeLevel)
	}
	return g.applyBacklight(powerEntity, "turn_on", nil)
}

func (g *gateway) tickBacklight(now time.Time) {
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	// Read outside g.mu: refreshHardware takes hw.mu then g.mu, while the
	// backlight tick must not take g.mu then hw.mu.
	hardware := g.hw.read()
	g.mu.Lock()
	if g.systemManagement.status.Console {
		g.mu.Unlock()
		return
	}
	prefs, rt := g.backlightPrefs, g.backlightRuntime
	_, available := g.local[powerEntity]
	on := g.local[powerEntity].State == "on"
	// displayctl and other direct sysfs users can light the panel without
	// going through the gateway. Reconcile that hardware state here; otherwise
	// a stale idleOff/local=off latch permanently suppresses auto blanking.
	if sample, ok := hardware[powerEntity]; ok && sample.State == "on" && (!on || rt.idleOff) {
		// displayctl and other direct sysfs users can light the panel without
		// going through the gateway. Use the same panel_state-aware read as
		// refreshHardware, then publish the transition so SSE clients
		// do not miss it.
		if !on {
			g.backlightRuntime.wakeGeneration++
		}
		g.local[powerEntity] = sample
		g.syncInputGateLocked()
		g.backlightRuntime.idleOff = false
		g.backlightRuntime.autoZero = false
		g.backlightRuntime.lastActivity = now
		g.publishLocalLocked(g.local, nativeLightEntity)
		on, rt.idleOff = true, false
	}
	brightness, _ := brightnessValue(g.local[levelEntity].State)
	radar := prefs.WakeRadar && g.radar.active(radarOccupancyEntity)
	lux, valid := 0.0, false
	if g.light.Filtered != nil {
		lux, valid = *g.light.Filtered, true
	}
	inputPending := g.backlightRuntime.inputPending
	g.backlightRuntime.inputPending = false
	g.backlightRuntime.radarSource = radarOccupancyEntity
	g.backlightRuntime.radarOn = radar
	protected := g.panel.protected(now)
	g.mu.Unlock()
	if !available {
		return
	}
	if protected {
		if !on || rt.idleOff {
			_ = g.wakeBacklight()
		}
		return
	}

	wakeFromTouch := prefs.WakeTouch && inputPending && (!on || rt.idleOff)
	wakeFromRadar := !on && radar && (!rt.radarOn || rt.radarSource != radarOccupancyEntity)
	changed := false
	if prefs.Mode == "auto" && !valid && rt.hasLux {
		g.mu.Lock()
		g.backlightRuntime.hasLux = false
		g.mu.Unlock()
	}
	lux = math.Max(0, math.Min(lux, prefs.MaxLux))
	if prefs.Mode == "auto" && valid && (!rt.hasLux || lux != rt.lastLux) {
		level, err := mapBrightness(rt.program, lux, prefs.MaxLux)
		g.mu.Lock()
		g.backlightRuntime.lastLux = lux
		g.backlightRuntime.hasLux = true
		g.backlightRuntime.lastLevel = level
		oldError := g.backlightRuntime.mappingError
		g.backlightRuntime.mappingError = ""
		if err != nil {
			g.backlightRuntime.mappingError = err.Error()
		}
		if oldError != g.backlightRuntime.mappingError {
			g.notify()
		}
		rt = g.backlightRuntime
		g.mu.Unlock()
		changed = err == nil
	}
	if wakeFromTouch || wakeFromRadar {
		_ = g.wakeBacklight()
		return
	}

	g.mu.Lock()
	lastActivity := g.backlightRuntime.lastActivity
	g.mu.Unlock()
	if prefs.IdleSeconds != 0 && now.Sub(lastActivity) >= time.Duration(prefs.IdleSeconds)*time.Second {
		if !rt.idleOff && (on || rt.autoZero) {
			if g.applyBacklight(powerEntity, "turn_off", nil) == nil {
				g.mu.Lock()
				g.backlightRuntime.autoZero = false
				g.backlightRuntime.idleOff = true
				g.mu.Unlock()
			}
		}
		return
	}
	if changed && !rt.idleOff && (on || rt.autoZero) && (brightness != rt.lastLevel || (!on && rt.lastLevel > 0)) {
		if g.setActiveBrightness(rt.lastLevel) == nil {
			g.mu.Lock()
			g.backlightRuntime.autoZero = rt.lastLevel == 0
			g.mu.Unlock()
		} else {
			g.mu.Lock()
			g.backlightRuntime.hasLux = false
			g.mu.Unlock()
		}
	}
}

func (g *gateway) backlightLightLevel(level float64) error {
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	if err := g.backlightCommandLocked(levelEntity, "number.set_value", object{"value": level}); err != nil || level == 0 {
		return err
	}
	g.mu.Lock()
	on := g.local[powerEntity].State == "on"
	g.mu.Unlock()
	if !on {
		return g.applyBacklight(powerEntity, "turn_on", nil)
	}
	return nil
}

func (g *gateway) backlightCommand(id, action string, data object) error {
	g.backlightWork.Lock()
	defer g.backlightWork.Unlock()
	return g.backlightCommandLocked(id, action, data)
}

func (g *gateway) backlightCommandLocked(id, action string, data object) error {
	g.mu.Lock()
	next := g.backlightPrefs
	g.mu.Unlock()
	switch id {
	case brightnessModeEntity:
		option, ok := data["option"].(string)
		if !ok || action != "select.select_option" {
			return errors.New("请选择亮度模式")
		}
		old := next.Mode
		next.Mode = option
		if err := g.saveBacklight(next); err != nil {
			return err
		}
		g.mu.Lock()
		on := g.local[powerEntity].State == "on"
		g.mu.Unlock()
		if on && old != option && option == "manual" && next.ManualLevel >= 0 {
			return g.applyBacklight(levelEntity, "number.set_value", object{"value": next.ManualLevel})
		}
		return nil
	case brightnessMaxLuxEntity:
		value, ok := data["value"].(float64)
		if !ok || action != "number.set_value" {
			return errors.New("光照采样上限需要使用 number.set_value 写入数值")
		}
		next.MaxLux = value
	case idleTimeoutEntity:
		value, ok := data["value"].(float64)
		if !ok || !finite(value) || value < 0 || value > maxIdleSeconds || value != math.Trunc(value) || action != "number.set_value" {
			return errors.New("自动息屏时间须为 0–86400 秒的整数")
		}
		next.IdleSeconds = int(value)
	case wakeTouchEntity, wakeRadarEntity, wakeTestEntity:
		target := &next.WakeTouch
		if id == wakeRadarEntity {
			target = &next.WakeRadar
		} else if id == wakeTestEntity {
			target = &next.WakeTest
		}
		switch strings.TrimPrefix(action, "switch.") {
		case "turn_on":
			*target = true
		case "turn_off":
			*target = false
		case "toggle":
			*target = !*target
		default:
			return errors.New("无效的亮屏开关操作")
		}
	case levelEntity, powerEntity:
		if id == powerEntity {
			g.mu.Lock()
			asleep := g.screenAsleepLocked()
			g.mu.Unlock()
			powerAction := strings.TrimPrefix(action, "switch.")
			if powerAction == "turn_on" || (powerAction == "toggle" && asleep) {
				return g.wakeBacklight()
			}
		}
		if err := g.applyBacklight(id, action, data); err != nil {
			return err
		}
		g.mu.Lock()
		g.backlightRuntime.lastActivity = time.Now()
		g.backlightRuntime.idleOff = false
		g.backlightRuntime.autoZero = false
		g.mu.Unlock()
		if id != levelEntity || next.Mode != "manual" {
			return nil
		}
		next.ManualLevel = data["value"].(float64)
	}
	return g.saveBacklight(next)
}

func (g *gateway) pollBacklight(ctx context.Context) {
	timer := time.NewTicker(250 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.backlightInput:
			g.tickBacklight(time.Now())
		case now := <-timer.C:
			g.tickBacklight(now)
		}
	}
}
