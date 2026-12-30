package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"reflect"
	"sync"
	"time"
)

const (
	climateSensorFile = "climate-sensor.json"
	temperatureEntity = "panel.temperature"
	humidityEntity    = "panel.humidity"
)

type climateConfig struct {
	Source              string  `json:"source"`
	Model               string  `json:"model"`
	Bus                 int     `json:"i2c_bus"`
	Address             string  `json:"i2c_address"`
	TemperatureEntityID string  `json:"temperature_entity_id"`
	HumidityEntityID    string  `json:"humidity_entity_id"`
	UpdateInterval      int64   `json:"update_interval_ms"`
	TestTemperature     float64 `json:"test_temperature"`
	TestHumidity        float64 `json:"test_humidity"`
	TemperatureFilter   string  `json:"temperature_filter_js"`
	HumidityFilter      string  `json:"humidity_filter_js"`
}

type climateReadout struct {
	Temperature lightReadout `json:"temperature"`
	Humidity    lightReadout `json:"humidity"`
}

type climateSensor struct {
	route                             sensorRoute
	temperatureStats, humidityStats   sensorDiagnostics
	mu                                sync.Mutex
	config                            climateConfig
	temperatureFilter, humidityFilter lightFilter
	revision                          uint64
	wake                              chan struct{}
}

func (c *climateConfig) prepare() (lightFilter, lightFilter, error) {
	if c.Source == "ha" {
		if !validHAEntityID(c.TemperatureEntityID) {
			return nil, nil, errors.New("HA 温度实体 ID 无效，例如 sensor.temperature")
		}
		if !validHAEntityID(c.HumidityEntityID) {
			return nil, nil, errors.New("HA 湿度实体 ID 无效，例如 sensor.humidity")
		}
		temp, err := prepareSensorFilter(&c.TemperatureFilter)
		if err != nil {
			return nil, nil, fmt.Errorf("温度过滤器：%w", err)
		}
		humidity, err := prepareSensorFilter(&c.HumidityFilter)
		if err != nil {
			return nil, nil, fmt.Errorf("湿度过滤器：%w", err)
		}
		return temp, humidity, nil
	}
	switch c.Source {
	case "disabled", "test", "sensor":
	default:
		return nil, nil, errors.New("温湿度数据来源须为 disabled、test、sensor 或 ha")
	}
	if c.Bus < 0 {
		return nil, nil, errors.New("I²C 总线号须为非负整数")
	}
	address, err := sensorAddress(c.Address)
	if err != nil {
		return nil, nil, err
	}
	switch c.Model {
	case "sht2x":
		if address != "0x40" {
			return nil, nil, errors.New("SHT2x 的地址固定为 0x40")
		}
	case "sht30":
		if address != "0x44" && address != "0x45" {
			return nil, nil, errors.New("SHT30-DIS 的地址是 0x44 或 0x45")
		}
	default:
		return nil, nil, errors.New("请选择 SHT2x 或 SHT30-DIS")
	}
	c.Address = address
	if c.UpdateInterval < 1 || c.UpdateInterval > math.MaxInt64/int64(time.Millisecond) {
		return nil, nil, errors.New("更新间隔须为正整数（毫秒）")
	}
	if !finite(c.TestTemperature) || c.TestTemperature < -45 || c.TestTemperature > 130 ||
		!finite(c.TestHumidity) || c.TestHumidity < 0 || c.TestHumidity > 100 {
		return nil, nil, errors.New("测试温度须在 -45 到 130 °C，测试湿度须在 0 到 100%")
	}
	temp, err := prepareSensorFilter(&c.TemperatureFilter)
	if err != nil {
		return nil, nil, fmt.Errorf("温度过滤器：%w", err)
	}
	humidity, err := prepareSensorFilter(&c.HumidityFilter)
	if err != nil {
		return nil, nil, fmt.Errorf("湿度过滤器：%w", err)
	}
	return temp, humidity, nil
}

func (g *gateway) loadClimateSensor() error {
	config := climateConfig{Source: "disabled", Model: "sht2x", Bus: 4, Address: "0x40",
		UpdateInterval: 10000, TestTemperature: 25, TestHumidity: 50}
	if err := optionalJSON(filepath.Join(g.data, climateSensorFile), &config); err != nil {
		return err
	}
	temp, humidity, err := config.prepare()
	if err != nil {
		return err
	}
	g.climateSensor.config = config
	g.climateSensor.temperatureFilter, g.climateSensor.humidityFilter = temp, humidity
	g.climateSensor.wake = make(chan struct{}, 1)
	g.routeSensor(&g.climateSensor.route, config.Source, config.TemperatureEntityID, config.HumidityEntityID)
	g.climate = config.initialReadout()
	return nil
}

func (c climateConfig) initialReadout() climateReadout {
	status := "waiting"
	if c.Source == "disabled" {
		status = "disabled"
	}
	initial := lightReadout{Status: status}
	return climateReadout{initial, initial}
}

func (g *gateway) publishClimate(next climateReadout) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !reflect.DeepEqual(next, g.climate) {
		g.climate = next
		g.publishLocalLocked(nil, temperatureEntity)
	}
}

func (g *gateway) sampleClimate(ctx context.Context, now time.Time) time.Duration {
	sensor := &g.climateSensor
	sensor.mu.Lock()
	config, revision := sensor.config, sensor.revision
	mask := g.beginSample(&sensor.route, sensor.wake)
	sensor.mu.Unlock()
	if config.Source == "disabled" {
		return 0
	}
	temp, humidity := config.TestTemperature, config.TestHumidity
	var tempErr, humidityErr error
	switch config.Source {
	case "ha":
		if mask&1 != 0 {
			var ok bool
			temp, ok = g.haNumericValue(config.TemperatureEntityID)
			if !ok {
				tempErr = errors.New("HA 温度实体不可用或不是数值")
			}
		}
		if mask&2 != 0 {
			var ok bool
			humidity, ok = g.haNumericValue(config.HumidityEntityID)
			if !ok {
				humidityErr = errors.New("HA 湿度实体不可用或不是数值")
			}
		}
	case "sensor":
		temp, humidity, tempErr = g.sampleClimateHardware(ctx, config)
		humidityErr = tempErr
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
	next := g.climate
	g.mu.Unlock()
	if mask&1 != 0 {
		next.Temperature = sensor.temperatureStats.process(now, temp, tempErr, config.TemperatureFilter, &sensor.temperatureFilter, next.Temperature.Filtered)
	}
	if mask&2 != 0 {
		next.Humidity = sensor.humidityStats.process(now, humidity, humidityErr, config.HumidityFilter, &sensor.humidityFilter, next.Humidity.Filtered)
	}
	g.publishClimate(next)
	if config.Source == "ha" {
		return 0
	}
	return time.Duration(config.UpdateInterval) * time.Millisecond
}

func (g *gateway) sampleClimateHardware(ctx context.Context, config climateConfig) (float64, float64, error) {
	g.i2cScan.RLock()
	defer g.i2cScan.RUnlock()
	device, err := openSensor(config.Bus, config.Address)
	if err != nil {
		return 0, 0, err
	}
	defer device.Close()
	if config.Model == "sht2x" {
		return readSHT2x(ctx, device)
	}
	return readSHT30(ctx, device)
}

func (g *gateway) climateSettings(w http.ResponseWriter, r *http.Request) {
	var input climateConfig
	var tempFilter, humidityFilter lightFilter
	if r.Method == http.MethodPut {
		if !decode(w, r, &input) {
			return
		}
		var err error
		tempFilter, humidityFilter, err = input.prepare()
		if err != nil {
			failure(w, 400, err)
			return
		}
	}
	sensor := &g.climateSensor
	sensor.mu.Lock()
	defer sensor.mu.Unlock()
	if r.Method == http.MethodPut && sensor.config != input {
		if err := writeJSON(filepath.Join(g.data, climateSensorFile), input); err != nil {
			failure(w, 500, "无法保存温湿度传感器设置")
			return
		}
		sensor.config = input
		sensor.revision++
		sensor.temperatureStats, sensor.humidityStats = sensorDiagnostics{}, sensorDiagnostics{}
		g.routeSensor(&sensor.route, input.Source, input.TemperatureEntityID, input.HumidityEntityID)
		sensor.temperatureFilter, sensor.humidityFilter = tempFilter, humidityFilter
		g.publishClimate(input.initialReadout())
		signalUpdate(sensor.wake)
	}
	g.mu.Lock()
	readout := g.climate
	g.mu.Unlock()
	jsonResponse(w, 200, object{"config": sensor.config, "reading": readout})
}

func (r climateReadout) addEntities(entities map[string]entity) {
	entities[temperatureEntity] = r.Temperature.entity("°C", "temperature")
	entities[humidityEntity] = r.Humidity.entity("%", "humidity")
}
