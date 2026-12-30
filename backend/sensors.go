package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

const (
	sensorsFile       = "sensors.json"
	illuminanceEntity = "panel.illuminance"
)

type lightSensorConfig struct {
	Source         string  `json:"source"`
	TestValue      float64 `json:"test_value"`
	Model          string  `json:"model"`
	Bus            int     `json:"i2c_bus"`
	Address        string  `json:"i2c_address"`
	EntityID       string  `json:"entity_id"`
	UpdateInterval int64   `json:"update_interval_ms"`
	FilterJS       string  `json:"filter_js"`
}

type sensorConfig struct {
	Light lightSensorConfig `json:"light"`
}

type lightReadout struct {
	Status   string   `json:"status"`
	Raw      *float64 `json:"raw"`
	Filtered *float64 `json:"filtered"`
	Error    string   `json:"error,omitempty"`
}

type lightSensor struct {
	route    sensorRoute
	stats    sensorDiagnostics
	mu       sync.Mutex
	config   lightSensorConfig
	filter   lightFilter
	revision uint64
	wake     chan struct{}
}

func (c *lightSensorConfig) prepare() (lightFilter, error) {
	switch c.Source {
	case "ha":
		if !validHAEntityID(c.EntityID) {
			return nil, errors.New("HA 光照实体 ID 无效，例如 sensor.illuminance")
		}
		return prepareSensorFilter(&c.FilterJS)
	case "sensor":
		if !finite(c.TestValue) || c.TestValue < 0 {
			return nil, errors.New("光照测试值须为非负数值")
		}
	case "disabled", "test":
		if !finite(c.TestValue) || c.TestValue < 0 {
			return nil, errors.New("光照测试值须为非负数值")
		}
	default:
		return nil, errors.New("光照数据来源须为 disabled、test、sensor 或 ha")
	}
	if !finite(c.TestValue) || c.TestValue < 0 {
		return nil, errors.New("光照测试值须为非负数值")
	}
	if c.Model != "bh1750" {
		return nil, errors.New("请选择 BH1750")
	}
	if c.Bus < 0 {
		return nil, errors.New("I²C 总线号须为非负整数")
	}
	address, err := sensorAddress(c.Address)
	if err != nil {
		return nil, err
	}
	c.Address = address
	if c.UpdateInterval < 1 || c.UpdateInterval > math.MaxInt64/int64(time.Millisecond) {
		return nil, errors.New("更新间隔须为正整数（毫秒）")
	}
	return prepareSensorFilter(&c.FilterJS)
}

func prepareSensorFilter(source *string) (lightFilter, error) {
	if strings.TrimSpace(*source) == "" {
		*source = ""
		return nil, nil
	}
	filter, err := jsLightFilter(*source)
	if err != nil {
		return nil, fmt.Errorf("过滤器 JavaScript 无效：%w", err)
	}
	return filter, nil
}

func (c lightSensorConfig) initialReadout() lightReadout {
	switch c.Source {
	case "test", "sensor", "ha":
		return lightReadout{Status: "waiting"}
	default:
		return lightReadout{Status: "disabled"}
	}
}

func (g *gateway) loadSensors() error {
	config := sensorConfig{Light: lightSensorConfig{
		Source: "disabled", Model: "bh1750", Address: "0x23", UpdateInterval: 1000,
	}}
	if err := optionalJSON(filepath.Join(g.data, sensorsFile), &config); err != nil {
		return err
	}
	filter, err := config.Light.prepare()
	if err != nil {
		return err
	}
	g.lightSensor.config = config.Light
	g.lightSensor.filter = filter
	g.lightSensor.wake = make(chan struct{}, 1)
	g.routeSensor(&g.lightSensor.route, config.Light.Source, config.Light.EntityID)
	g.light = config.Light.initialReadout()
	return nil
}

func (g *gateway) publishLight(next lightReadout, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	changed := !reflect.DeepEqual(g.light, next)
	g.light = next
	if g.refreshThemeLocked(now) || changed {
		g.publishLocalLocked(nil, illuminanceEntity, themeCurrentEntity)
	}
}

// A failed acquisition clears the published value. Discard the matching JS
// runtime too, so a delta filter cannot keep suppressing the recovery sample.
// Recreate lazily, only when valid input returns. Never bypass deliberate nulls.
func (d *sensorDiagnostics) process(now time.Time, raw float64, err error, source string, filter *lightFilter, previous *float64) lightReadout {
	if err == nil && !finite(raw) {
		err = errors.New("传感器读数须为有限数值")
	}
	if err == nil && *filter == nil && source != "" {
		*filter, err = jsLightFilter(source)
	}
	var next lightReadout
	var skipped bool
	if err != nil {
		next = lightReadout{Status: "error", Error: err.Error()}
	} else {
		next, skipped = sensorReading(raw, *filter, previous)
	}
	if next.Status == "error" {
		*filter = nil
	}
	d.record(now, next.Error, skipped)
	return next
}

func sensorReading(raw float64, filter lightFilter, previous *float64) (lightReadout, bool) {
	next := lightReadout{Status: "waiting", Raw: &raw}
	filtered, emit := raw, true
	if filter != nil {
		var err error
		filtered, emit, err = filter(raw)
		if err != nil {
			next.Status, next.Error = "error", err.Error()
			return next, false
		}
		if emit && !finite(filtered) {
			next.Status, next.Error = "error", "过滤结果须为有限数值"
			return next, false
		}
	}
	next.Filtered = previous
	if emit {
		next.Filtered = &filtered
	}
	if next.Filtered != nil {
		next.Status = "ready"
	}
	return next, !emit
}

func (g *gateway) sampleLight(ctx context.Context, now time.Time) time.Duration {
	sensor := &g.lightSensor
	sensor.mu.Lock()
	config, revision := sensor.config, sensor.revision
	g.beginSample(&sensor.route, sensor.wake)
	sensor.mu.Unlock()
	if config.Source == "disabled" {
		return 0
	}

	var raw float64
	var err error
	switch config.Source {
	case "ha":
		var ok bool
		raw, ok = g.haNumericValue(config.EntityID)
		if !ok {
			err = errors.New("HA 光照实体不可用或不是数值")
		}
	case "sensor":
		raw, err = g.sampleBH1750(ctx, config)
	default:
		raw = config.TestValue
	}
	if ctx.Err() != nil {
		return 0
	}

	sensor.mu.Lock()
	defer sensor.mu.Unlock()
	if revision != sensor.revision {
		return 0
	}
	g.mu.Lock()
	previous := g.light.Filtered
	g.mu.Unlock()
	next := sensor.stats.process(now, raw, err, config.FilterJS, &sensor.filter, previous)
	g.publishLight(next, now)
	if config.Source == "ha" {
		return 0
	}
	return time.Duration(config.UpdateInterval) * time.Millisecond
}

func (g *gateway) sampleBH1750(ctx context.Context, config lightSensorConfig) (float64, error) {
	g.i2cScan.RLock()
	defer g.i2cScan.RUnlock()
	device, err := openSensor(config.Bus, config.Address)
	if err != nil {
		return 0, err
	}
	defer device.Close()
	return readBH1750(ctx, device)
}

// Poll each sensor independently and resample immediately when its settings change.
func pollSensor(ctx context.Context, wake <-chan struct{}, sample func(context.Context, time.Time) time.Duration) {
	for ctx.Err() == nil {
		started := time.Now()
		interval := sample(ctx, started)
		var timer *time.Timer
		var elapsed <-chan time.Time
		if interval > 0 {
			timer = time.NewTimer(max(time.Millisecond, interval-time.Since(started)))
			elapsed = timer.C
		}
		select {
		case <-elapsed:
		case <-wake:
		case <-ctx.Done():
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (g *gateway) lightSettings(w http.ResponseWriter, r *http.Request) {
	var input lightSensorConfig
	var filter lightFilter
	if r.Method == http.MethodPut {
		if !decode(w, r, &input) {
			return
		}
		var err error
		filter, err = input.prepare()
		if err != nil {
			failure(w, 400, err)
			return
		}
	}

	sensor := &g.lightSensor
	sensor.mu.Lock()
	defer sensor.mu.Unlock()
	if r.Method == http.MethodPut && sensor.config != input {
		if err := writeJSON(filepath.Join(g.data, sensorsFile), sensorConfig{Light: input}); err != nil {
			failure(w, 500, "无法保存光照传感器设置")
			return
		}
		if input.Source != sensor.config.Source || input.FilterJS != sensor.config.FilterJS ||
			input.EntityID != sensor.config.EntityID || input.Bus != sensor.config.Bus || input.Address != sensor.config.Address {
			sensor.filter = filter
			g.publishLight(input.initialReadout(), time.Now())
		}
		sensor.config = input
		sensor.revision++
		sensor.stats = sensorDiagnostics{}
		g.routeSensor(&sensor.route, input.Source, input.EntityID)
		signalUpdate(sensor.wake)
	}
	g.mu.Lock()
	readout := g.light
	g.mu.Unlock()
	jsonResponse(w, 200, object{"config": sensor.config, "reading": readout})
}

func (r lightReadout) entity(unit, class string) entity {
	value := any("unavailable")
	if r.Filtered != nil {
		value = *r.Filtered
	}
	return entity{value, object{"unit_of_measurement": unit, "device_class": class, "status": r.Status}}
}
