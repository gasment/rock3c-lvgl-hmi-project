package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	displaySettingsFile = "display-settings.json"
	themeModeEntity     = "panel.theme"
	themeCurrentEntity  = "panel.theme_current"
	themeSourceEntity   = "panel.auto_theme_source"
	darkStartEntity     = "panel.dark_start"
	darkEndEntity       = "panel.dark_end"
	darkThresholdEntity = "panel.dark_threshold"
	minLightThreshold   = 0
	maxLightThreshold   = 99999
	defaultThemeDelayMS = 300
	maxThemeDelayMS     = math.MaxInt64 / int64(time.Millisecond)
)

var themeModes = []string{"auto", "light", "dark"}
var themeSources = []string{"time", "sensor"}

type displaySettings struct {
	Theme         string  `json:"theme"`
	ThemeDelayMS  int64   `json:"theme_delay_ms"`
	Source        string  `json:"auto_theme_source"`
	DarkStart     string  `json:"dark_start"`
	DarkEnd       string  `json:"dark_end"`
	DarkThreshold float64 `json:"dark_threshold"`
}

func defaultDisplaySettings() displaySettings {
	return displaySettings{Theme: "auto", ThemeDelayMS: defaultThemeDelayMS, Source: "time", DarkStart: "2000", DarkEnd: "0700", DarkThreshold: 20}
}

func minuteOfDay(value string) (int, bool) {
	if len(value) != 4 {
		return 0, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	number, _ := strconv.Atoi(value)
	hour, minute := number/100, number%100
	return hour*60 + minute, hour < 24 && minute < 60
}

func (s displaySettings) validate() error {
	if !slices.Contains(themeModes, s.Theme) {
		return errors.New("主题须为 auto、light 或 dark")
	}
	if s.ThemeDelayMS < 0 || s.ThemeDelayMS > maxThemeDelayMS {
		return errors.New("主题切换延迟须为有效的非负整数毫秒，0 为禁用")
	}
	if !slices.Contains(themeSources, s.Source) {
		return errors.New("自动主题依据须为 time 或 sensor")
	}
	if _, ok := minuteOfDay(s.DarkStart); !ok {
		return errors.New("深色开始时间须为四位 HHMM 字符串，如 0800")
	}
	if _, ok := minuteOfDay(s.DarkEnd); !ok {
		return errors.New("深色结束时间须为四位 HHMM 字符串，如 1645")
	}
	if math.IsNaN(s.DarkThreshold) || s.DarkThreshold < minLightThreshold || s.DarkThreshold > maxLightThreshold {
		return errors.New("光照阈值须为 0 到 99999 之间的数值")
	}
	return nil
}

func (s displaySettings) effectiveTheme(now time.Time, lightLevel *float64) string {
	if s.Theme != "auto" {
		return s.Theme
	}
	var dark bool
	if s.Source == "sensor" && lightLevel != nil {
		dark = *lightLevel < s.DarkThreshold
	} else {
		start, _ := minuteOfDay(s.DarkStart)
		end, _ := minuteOfDay(s.DarkEnd)
		current := now.Hour()*60 + now.Minute()
		if start <= end {
			dark = start <= current && current < end
		} else {
			dark = current >= start || current < end
		}
	}
	if dark {
		return "dark"
	}
	return "light"
}

// currentThemeLocked projects the committed value. Re-evaluating preferences
// here would bypass the configured switch delay. Callers hold g.mu.
func (g *gateway) currentThemeLocked() entity {
	return entity{g.resolvedTheme, object{"type": "text_sensor", "friendly_name": "当前生效主题"}}
}

func (s displaySettings) addEntities(entities map[string]entity) {
	entities[themeModeEntity] = entity{s.Theme, object{"options": themeModes, "type": "select"}}
	entities[themeSourceEntity] = entity{s.Source, object{"options": themeSources, "type": "select"}}
	entities[darkStartEntity] = entity{s.DarkStart, object{"type": "text"}}
	entities[darkEndEntity] = entity{s.DarkEnd, object{"type": "text"}}
	entities[darkThresholdEntity] = entity{s.DarkThreshold, object{"type": "number", "unit_of_measurement": "lx", "min": minLightThreshold, "max": maxLightThreshold}}
}

func isDisplayEntity(id string) bool {
	switch id {
	case themeModeEntity, themeSourceEntity, darkStartEntity, darkEndEntity, darkThresholdEntity:
		return true
	default:
		return false
	}
}

func (g *gateway) nativeStates() map[string]entity {
	g.mu.Lock()
	defer g.mu.Unlock()
	entities := g.snapshotWithHALocked(nil, false)["entities"].(map[string]entity)
	if _, ok := entities[cpuUsageEntity]; !ok {
		entities[cpuUsageEntity] = entity{State: "unavailable"}
	}
	for _, id := range []string{cpuTemperatureEntity, gpuTemperatureEntity} {
		if _, ok := entities[id]; !ok {
			entities[id] = temperatureReading(nil)
		}
	}
	return entities
}

// saveDisplayLocked serializes updates from the admin, panel and ESPHome.
func (g *gateway) saveDisplayLocked(next displaySettings) error {
	if err := next.validate(); err != nil {
		return err
	}
	if next == g.displayPrefs {
		return nil
	}
	if err := writeJSON(filepath.Join(g.data, displaySettingsFile), next); err != nil {
		return errors.New("无法保存显示设置")
	}
	// Any automatic-theme input can change the effective theme. Route those
	// changes through the same delay as a manual theme-mode switch so the
	// panel never flips immediately when the basis changes.
	themeBasisChanged := next.Theme == "auto" && (next.Source != g.displayPrefs.Source ||
		next.DarkStart != g.displayPrefs.DarkStart || next.DarkEnd != g.displayPrefs.DarkEnd ||
		next.DarkThreshold != g.displayPrefs.DarkThreshold)
	reschedule := next.Theme != g.displayPrefs.Theme || themeBasisChanged ||
		(g.themeTimer != nil && next.ThemeDelayMS != g.displayPrefs.ThemeDelayMS)
	g.displayPrefs = next
	if reschedule {
		g.scheduleThemeLocked()
	}
	g.refreshThemeLocked(time.Now())
	g.publishLocalLocked(nil, themeModeEntity, themeCurrentEntity)
	return nil
}

func (g *gateway) scheduleThemeLocked() {
	g.cancelThemeTimerLocked()
	delay := time.Duration(g.displayPrefs.ThemeDelayMS) * time.Millisecond
	if delay == 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.themeTimer != timer {
			return
		}
		g.themeTimer = nil
		if g.refreshThemeLocked(time.Now()) {
			g.publishLocalLocked(nil, themeCurrentEntity)
		}
	})
	g.themeTimer = timer
}

func (g *gateway) cancelThemeTimerLocked() {
	if g.themeTimer != nil {
		g.themeTimer.Stop()
		g.themeTimer = nil
	}
}

func (g *gateway) refreshThemeLocked(now time.Time) bool {
	if g.themeTimer != nil {
		return false
	}
	next := g.displayPrefs.effectiveTheme(now, g.light.Filtered)
	if next == g.resolvedTheme {
		return false
	}
	g.resolvedTheme = next
	signalUpdate(g.panel.themeChanged)
	return true
}

func (g *gateway) refreshTheme(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.refreshThemeLocked(now) {
		g.publishLocalLocked(nil, themeCurrentEntity)
	}
}

func (g *gateway) displayCommand(id, action string, data object) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	next := g.displayPrefs
	switch id {
	case themeModeEntity, themeSourceEntity:
		value, ok := data["option"].(string)
		if action != "select.select_option" || !ok {
			return errors.New("请选择有效的主题选项")
		}
		if id == themeModeEntity {
			next.Theme = value
		} else {
			next.Source = value
		}
	case darkStartEntity, darkEndEntity:
		value, ok := data["value"].(string)
		if action != "text.set_value" || !ok {
			return errors.New("时间值须使用带引号的 HHMM 字符串")
		}
		if id == darkStartEntity {
			next.DarkStart = value
		} else {
			next.DarkEnd = value
		}
	case darkThresholdEntity:
		value, ok := data["value"].(float64)
		if action != "number.set_value" || !ok {
			return errors.New("光照阈值须为数值")
		}
		next.DarkThreshold = value
	default:
		return errors.New("未知显示设置")
	}
	return g.saveDisplayLocked(next)
}

func (g *gateway) displaySettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		displaySettings
		ThemeDelayMS *int64 `json:"theme_delay_ms"`
	}
	if r.Method == http.MethodPut && !decode(w, r, &input) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Method == http.MethodPut {
		input.displaySettings.ThemeDelayMS = g.displayPrefs.ThemeDelayMS
		if input.ThemeDelayMS != nil {
			input.displaySettings.ThemeDelayMS = *input.ThemeDelayMS
		}
		if err := g.saveDisplayLocked(input.displaySettings); err != nil {
			failure(w, 400, err)
			return
		}
	}
	jsonResponse(w, 200, struct {
		displaySettings
		Effective       string `json:"effective_theme"`
		SensorAvailable bool   `json:"sensor_available"`
	}{displaySettings: g.displayPrefs, Effective: g.resolvedTheme, SensorAvailable: g.light.Filtered != nil})
}

func (g *gateway) localCommand(id, action string, data object) error {
	return g.localCommandContext(context.Background(), id, action, data)
}

func (g *gateway) localCommandContext(ctx context.Context, id, action string, data object) error {
	if action == gpioOutputService && !strings.HasPrefix(id, "panel.output_gpio") {
		return errors.New("gpio_output 仅限本机 GPIO 输出")
	}
	if id == "panel.audio_player" {
		source, _ := data["source"].(string)
		return g.audioCommand(action, source)
	}
	if strings.HasPrefix(id, "panel.output_gpio") {
		command, _ := data["command"].(string)
		return g.runGPIO(ctx, id, action, command)
	}
	switch id {
	case assistantInput:
		return g.assistantWrite(ctx, action, data)
	case assistantOutput:
		return errors.New("控制助手反馈是只读文本传感器")
	case captureEntity, durationEntity, captureStatusEntity:
		return g.performanceCommand(id, action, data)
	case themeCurrentEntity:
		return errors.New("当前生效主题是只读文本传感器，请通过 panel.theme 设置主题")
	case panelRestartEntity:
		if action != "button.press" {
			return errors.New("重启 LVGL 面板需要执行 button.press")
		}
		return g.controlPanel("restart")
	case systemRebootEntity, temporaryTTYEntity:
		return g.systemButton(id, action)
	case audioSDEnabledEntity, audioVolumeEntity, audioTouchEntity, audioTouchVolumeEntity:
		return g.audioEntityCommand(id, action, data)
	case radarBluetoothEntity:
		return g.radarCommand(action)
	case wifiScanEntity, wifiSwitchEntity:
		return g.wifiCommand(id, action, data)
	case levelEntity, powerEntity, brightnessModeEntity, brightnessMaxLuxEntity, idleTimeoutEntity, wakeTouchEntity, wakeRadarEntity, wakeTestEntity:
		return g.backlightCommand(id, action, data)
	}
	if isDisplayEntity(id) {
		return g.displayCommand(id, action, data)
	}
	if !strings.HasPrefix(id, "panel.") {
		return errors.New("未知本机实体")
	}
	if err := g.hw.command(id, action, data); err != nil {
		return err
	}
	g.refreshHardware()
	return nil
}
