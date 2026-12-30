package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// Simulate a minute of HA traffic with real polling loops and a virtual clock.
func TestSensorLocalCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{remote: map[string]entity{}}
		l, c := &g.lightSensor, &g.climateSensor
		l.wake, c.wake = make(chan struct{}, 1), make(chan struct{}, 1)
		l.config = lightSensorConfig{Source: "test", TestValue: 55, UpdateInterval: 1000}
		c.config = climateConfig{Source: "test", TestTemperature: 22, TestHumidity: 50, UpdateInterval: 10000}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go pollSensor(ctx, l.wake, g.sampleLight)
		go pollSensor(ctx, c.wake, g.sampleClimate)
		synctest.Wait()
		for i := range 600 {
			g.updateHAState("sensor.noise", &haState{entity: entity{State: i}})
			time.Sleep(100 * time.Millisecond)
		}
		synctest.Wait()
		// Both endpoints count: initial measurement at 0 and last at 60s.
		if l.stats.Samples != 61 || c.temperatureStats.Samples != 7 || c.humidityStats.Samples != 7 ||
			l.stats.LastInterval != 1000 || c.temperatureStats.LastInterval != 10000 {
			t.Fatalf("light=%+v temperature=%+v humidity=%+v", l.stats, c.temperatureStats, c.humidityStats)
		}
	})
}

func configureSensor(t *testing.T, handler http.HandlerFunc, config any) {
	t.Helper()
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest("PUT", "/", bytes.NewReader(data)))
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
}

func TestSensorHAWakeRouting(t *testing.T) {
	g := testGateway(t)
	light, climate, radar := g.lightSensor.config, g.climateSensor.config, g.radarSensor.config
	light.EntityID, climate.TemperatureEntityID, climate.HumidityEntityID, radar.EntityID = "sensor.lux", "sensor.temp", "sensor.rh", "binary_sensor.radar"
	check := func(l, c, r int) {
		t.Helper()
		for i, ch := range []chan struct{}{g.lightSensor.wake, g.climateSensor.wake, g.radarSensor.wake} {
			if len(ch) != []int{l, c, r}[i] {
				t.Fatalf("unexpected channel %d wake count %d", i, len(ch))
			}
			select {
			case <-ch:
			default:
			}
		}
	}
	for _, source := range []string{"sensor", "test", "disabled", "ha", "sensor"} {
		light.Source, climate.Source, radar.Source = source, source, source
		configureSensor(t, g.lightSettings, light)
		configureSensor(t, g.climateSettings, climate)
		configureSensor(t, g.radarSettings, radar)
		check(1, 1, 1)
		g.setHAStates("online", nil)
		if source != "ha" {
			for i := range 1000 {
				g.updateHAState([]string{"sensor.lux", "sensor.temp", "sensor.rh", "binary_sensor.radar", "sensor.other"}[i%5], &haState{entity: entity{State: i}})
			}
			g.setHAStates("offline", nil)
			check(0, 0, 0)
			continue
		}
		check(1, 1, 1)
		g.updateHAState("sensor.other", &haState{entity: entity{State: 2}})
		check(0, 0, 0)
		g.updateHAState("sensor.lux", &haState{entity: entity{State: 2}})
		check(1, 0, 0)
		g.updateHAState("sensor.temp", &haState{entity: entity{State: 21}})
		g.updateHAState("sensor.rh", &haState{entity: entity{State: 55}})
		check(0, 1, 0)
		g.updateHAState("binary_sensor.radar", &haState{entity: entity{State: "on"}})
		check(0, 0, 1)
		g.updateHAState("binary_sensor.radar", nil)
		check(0, 0, 1)
	}
}

const testDeltaFilter = `if (Math.abs(x - globalThis.deltaLast) < 0.2) return null;
globalThis.deltaLast = x;
return x;`

func TestSensorDeltaRecovery(t *testing.T) {
	var d sensorDiagnostics
	var f lightFilter
	var prev *float64
	start := time.Unix(10000, 0)
	for i, v := range []float64{21.92, 21.95, 0, 0, 21.93, 21.92} {
		var err error
		if v == 0 {
			err = errors.New("SHT30 CRC")
		}
		r := d.process(start.Add(time.Duration(i)*10*time.Second), v, err, testDeltaFilter, &f, prev)
		if v == 0 {
			if r.Status != "error" || r.Filtered != nil || f != nil {
				t.Fatalf("error retained filter: %+v", r)
			}
		} else {
			if r.Status != "ready" || r.Filtered == nil || *r.Filtered != []float64{21.92, 21.92, 0, 0, 21.93, 21.93}[i] {
				t.Fatalf("unexpected sample %d: %+v", i, r)
			}
		}
		prev = r.Filtered
	}
	if d.Samples != 6 || d.Skipped != 2 || d.Failures != 2 || d.Consecutive != 0 || d.LastInterval != 10000 || d.LastError != "SHT30 CRC" || d.LastSuccess != start.Add(50*time.Second).UnixMilli() {
		t.Fatal(d)
	}
}

func TestSensorIndependentRecovery(t *testing.T) {
	g := testGateway(t)
	c, l := g.climateSensor.config, g.lightSensor.config
	c.Source, c.TemperatureEntityID, c.HumidityEntityID = "ha", "sensor.temp", "sensor.rh"
	c.TemperatureFilter, c.HumidityFilter = testDeltaFilter, testDeltaFilter
	l.Source, l.EntityID, l.FilterJS = "ha", "sensor.lux", testDeltaFilter
	configureSensor(t, g.climateSettings, c)
	configureSensor(t, g.lightSettings, l)
	update := func(id string, value any) { g.updateHAState(id, &haState{entity: entity{State: value}}) }
	update("sensor.temp", 22)
	update("sensor.rh", 55)
	update("sensor.lux", 20)
	sample := func() {
		g.sampleClimate(context.Background(), time.Now())
		g.sampleLight(context.Background(), time.Now())
	}
	sample()
	update("sensor.temp", "unavailable")
	update("sensor.lux", "NaN")
	sample()
	if g.climate.Temperature.Status != "error" || g.climate.Humidity.Status != "ready" || g.light.Status != "error" {
		t.Fatal(g.climate, g.light)
	}
	update("sensor.temp", 22.01)
	update("sensor.lux", 20.01)
	sample()
	if g.climate.Temperature.Status != "ready" || *g.climate.Temperature.Filtered != 22.01 || g.light.Status != "ready" || *g.light.Filtered != 20.01 {
		t.Fatal(g.climate, g.light)
	}
	update("sensor.rh", 55.01)
	g.sampleClimate(context.Background(), time.Now())
	if *g.climate.Humidity.Filtered != 55 {
		t.Fatal("unrelated filter was reset")
	}
	rec := httptest.NewRecorder()
	g.sensorDiagnostics(rec, httptest.NewRequest("GET", "/api/sensors/diagnostics", nil))
	var diag map[string]sensorDiagnostics
	if err := json.Unmarshal(rec.Body.Bytes(), &diag); err != nil {
		t.Fatal(err)
	}
	if len(diag) != 4 || diag["humidity"].Samples != 2 || diag["humidity"].Skipped != 1 || diag["temperature"].Samples != 3 || diag["temperature"].Failures != 1 || diag["light"].Failures != 1 {
		t.Fatal(diag)
	}
}

func TestSensorFilterRuntimeError(t *testing.T) {
	var d sensorDiagnostics
	var f lightFilter
	const source = `if(globalThis.bad) return null; if(x < 0){globalThis.bad=true;throw Error("bad");} return x*2;`
	if d.process(time.Now(), -1, nil, source, &f, nil).Status != "error" {
		t.Fatal("expected error")
	}
	if v := d.process(time.Now(), 3, nil, source, &f, nil); v.Filtered == nil || *v.Filtered != 6 {
		t.Fatal(v)
	}
	f = nil
	if v := d.process(time.Now(), 3, nil, "return null;", &f, nil); v.Filtered != nil || v.Status != "waiting" {
		t.Fatal("intentional skip bypassed")
	}
}
