package main

import "testing"

func TestRadarHABinarySensor(t *testing.T) {
	g := testGateway(t)
	config := g.radarSensor.config
	config.Source = "ha"
	config.EntityID = "binary_sensor.room_presence"
	if err := config.validate(); err != nil {
		t.Fatal(err)
	}
	g.remote[config.EntityID] = entity{State: "on"}
	reading := g.haRadarReading(config.EntityID)
	if reading.Status != "ready" || reading.Targets == nil || !reading.Targets.Occupancy {
		t.Fatalf("HA radar on = %+v", reading)
	}
	g.remote[config.EntityID] = entity{State: "off"}
	reading = g.haRadarReading(config.EntityID)
	if reading.Status != "ready" || reading.Targets == nil || reading.Targets.Occupancy {
		t.Fatalf("HA radar off = %+v", reading)
	}
	config.EntityID = "sensor.not_a_binary_sensor"
	if err := config.validate(); err == nil {
		t.Fatal("accepted non-binary_sensor HA radar")
	}
}

func TestBacklightSourcesAreLocal(t *testing.T) {
	g := testGateway(t)
	next := g.backlightPrefs
	next.LuxSource = "sensor.remote_lux"
	next.RadarEntity = "binary_sensor.remote_presence"
	if err := g.saveBacklight(next); err != nil {
		t.Fatal(err)
	}
	if g.backlightPrefs.LuxSource != illuminanceEntity ||
		g.backlightPrefs.RadarEntity != radarOccupancyEntity {
		t.Fatalf("backlight sources not fixed: %+v", g.backlightPrefs)
	}
}
