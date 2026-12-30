package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLightSensorTheme(t *testing.T) {
	g := testGateway(t)
	g.displayPrefs.Source = "sensor"
	g.displayPrefs.DarkStart, g.displayPrefs.DarkEnd = "0000", "0000"
	in := g.lightSensor.config
	in.Source, in.TestValue = "test", 4
	in.FilterJS = "let lux = x * 2;\nif (lux >= 0) lux += 1;\nreturn lux;"
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)

	save := func(want int) {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		g.lightSettings(rec, httptest.NewRequest(http.MethodPut, "/api/sensors/light", bytes.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("status %d want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	save(200)
	if interval := g.sampleLight(context.Background(), now); interval != time.Second {
		t.Fatalf("sampling delay %v", interval)
	}
	check := func(status, theme string, value any) {
		t.Helper()
		s := g.snapshot()
		entity := s["entities"].(map[string]entity)[illuminanceEntity]
		if s["light_sensor"].(lightReadout).Status != status || s["theme"] != theme || entity.State != value {
			t.Fatalf("status/theme/value = %v / %v / %v", s["light_sensor"], s["theme"], entity.State)
		}
	}
	check("ready", "dark", float64(9))
	in.TestValue = 30
	save(200)
	g.sampleLight(context.Background(), now.Add(time.Second))
	check("ready", "light", float64(61))

	valid := in.FilterJS
	in.FilterJS = "let lux = ;"
	save(400)
	in.FilterJS = valid
	reopened, err := openGateway(context.Background(), g.data, g.dist, "127.0.0.1", 0)
	if err != nil || reopened.lightSensor.config != in {
		t.Fatalf("sensor settings did not reload: %v", err)
	}

	in.Source = "sensor"
	in.Bus = 100000
	in.Address = "0x5c"
	save(200)
	if d := g.sampleLight(context.Background(), now); d != time.Second {
		t.Fatalf("driver error did not schedule retry: %v", d)
	}
	check("error", "light", "unavailable")
	in.Source = "disabled"
	save(200)
	g.sampleLight(context.Background(), now)
	check("disabled", "light", "unavailable")
}

func TestLightFilterDropAndTimeout(t *testing.T) {
	filter, err := jsLightFilter("if (x < 2) return null; return x * 2;")
	if err != nil {
		t.Fatal(err)
	}
	if _, emit, err := filter(1); err != nil || emit {
		t.Fatalf("null should skip a sample, emitted: %t, error: %v", emit, err)
	}
	if value, emit, err := filter(3); err != nil || !emit || value != 6 {
		t.Fatalf("numeric result: %v, emitted: %t, error: %v", value, emit, err)
	}
	filter, err = jsLightFilter("while (true) {}")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := filter(0); err == nil {
		t.Fatal("unbounded filter completed without an error")
	}
}

func TestLightHAEntityAndFilter(t *testing.T) {
	g := testGateway(t)
	g.remote["sensor.test_lux"] = entity{State: float64(42), Attributes: object{}}
	in := g.lightSensor.config
	in.Source = "ha"
	in.EntityID = "sensor.test_lux"
	in.FilterJS = "return x * 2 + 1;"
	body, _ := json.Marshal(in)
	rec := httptest.NewRecorder()
	g.lightSettings(rec, httptest.NewRequest(http.MethodPut, "/api/sensors/light", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save HA light: %d %s", rec.Code, rec.Body.String())
	}
	if interval := g.sampleLight(context.Background(), time.Now()); interval != 0 {
		t.Fatalf("HA light should not poll, got %v", interval)
	}
	if g.light.Status != "ready" || g.light.Filtered == nil || *g.light.Filtered != 85 {
		t.Fatalf("HA light readout = %+v", g.light)
	}
	g.remote["sensor.test_lux"] = entity{State: "unavailable", Attributes: object{}}
	g.sampleLight(context.Background(), time.Now())
	if g.light.Status != "error" {
		t.Fatalf("unavailable HA light = %+v", g.light)
	}
}

func TestClimateHAEntityAttributesAndFilters(t *testing.T) {
	g := testGateway(t)
	g.remote["sensor.room_temperature"] = entity{State: float64(21.5), Attributes: object{}}
	g.remote["sensor.room_humidity"] = entity{State: float64(48), Attributes: object{}}
	in := g.climateSensor.config
	in.Source = "ha"
	in.TemperatureEntityID = "sensor.room_temperature"
	in.HumidityEntityID = "sensor.room_humidity"
	in.TemperatureFilter = "return x + 0.5;"
	in.HumidityFilter = "return x - 8;"
	body, _ := json.Marshal(in)
	rec := httptest.NewRecorder()
	g.climateSettings(rec, httptest.NewRequest(http.MethodPut, "/api/sensors/climate", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save HA climate: %d %s", rec.Code, rec.Body.String())
	}
	if interval := g.sampleClimate(context.Background(), time.Now()); interval != 0 {
		t.Fatalf("HA climate should not poll, got %v", interval)
	}
	if g.climate.Temperature.Filtered == nil || *g.climate.Temperature.Filtered != 22 ||
		g.climate.Humidity.Filtered == nil || *g.climate.Humidity.Filtered != 40 {
		t.Fatalf("HA climate readout = %+v", g.climate)
	}
}
