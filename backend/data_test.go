package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRock3CBacklightControls(t *testing.T) {
	board := t.TempDir()
	for name, value := range map[string]string{
		"max_brightness": "255", "brightness": "0", "actual_brightness": "0",
		"bl_power": "0", "panel_state": "sleep", "resume_brightness": "128", "fade_ms": "300",
	} {
		if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	hw := hardware{path: board}
	states := hw.read()
	if power := states[powerEntity]; power.State != "off" || power.Attributes["panel_state"] != "sleep" {
		t.Fatalf("panel sleep is not reflected in power: %+v", power)
	}
	if fade := states[levelEntity].Attributes["fade_ms"]; fade != 300 {
		t.Fatalf("fade_ms = %v", fade)
	}

	if err := hw.command(powerEntity, "switch.toggle", nil); err != nil {
		t.Fatal(err)
	}
	if level, _ := readInt(filepath.Join(board, "brightness")); level != 128 {
		t.Fatalf("waking at zero restored brightness %d", level)
	}
	if err := hw.command(powerEntity, "switch.turn_off", nil); err != nil {
		t.Fatal(err)
	}
	if err := hw.command(levelEntity, "number.set_value", object{"value": float64(50), "fade_ms": float64(800)}); err != nil {
		t.Fatal(err)
	}
	if power, _ := readInt(filepath.Join(board, "bl_power")); power != 0 {
		t.Fatalf("positive brightness did not wake panel: %d", power)
	}
	if fade, _ := readInt(filepath.Join(board, "fade_ms")); fade != 800 {
		t.Fatalf("fade_ms was not written: %d", fade)
	}
}

func TestCPUUsageFromAggregateCounters(t *testing.T) {
	previous := aggregateCPU("cpu 100 20 30 200 10 5 5 0 8 4\ncpu0 10 2 3 20 1 1 0 0")
	current := aggregateCPU("cpu 130 20 35 250 15 10 10 0 28 4")
	got, ok := current.usage(previous)
	if !ok || got != 45 {
		t.Fatalf("CPU usage = %g, available = %t", got, ok)
	}
	if _, ok := current.usage(cpuTimes{}); ok {
		t.Fatal("CPU usage requires two samples")
	}
}

func TestSystemTemperatureZones(t *testing.T) {
	root := t.TempDir()
	for zone, files := range map[string]map[string]string{
		"thermal_zone7": {"type": "soc-thermal\n", "temp": "44375\n"},
		"thermal_zone3": {"type": "gpu-thermal\n", "temp": "41875\n"},
		"thermal_zone1": {"type": "cpu_thermal\n", "temp": "bad\n"},
		"thermal_zone9": {"type": "other\n", "temp": "50000\n"},
	} {
		dir := filepath.Join(root, zone)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for name, value := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	readings := thermalZoneTemperatures(root)
	if cpu, gpu := temperatureReading(readings, "cpu-thermal", "soc-thermal"), temperatureReading(readings, "gpu-thermal"); cpu.State != 44.4 || gpu.State != 41.9 {
		t.Fatalf("CPU and GPU temperatures = %v, %v", cpu.State, gpu.State)
	}
	if err := os.WriteFile(filepath.Join(root, "thermal_zone1", "temp"), []byte("46000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := temperatureReading(thermalZoneTemperatures(root), "cpu-thermal", "soc-thermal").State; got != 46.0 {
		t.Fatalf("dedicated CPU temperature = %v", got)
	}
}
