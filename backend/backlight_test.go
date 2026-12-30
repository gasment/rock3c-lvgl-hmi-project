package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestBacklightAutoIdleAndTouch(t *testing.T) {
	g := testGateway(t)
	board := t.TempDir()
	for name, value := range map[string]string{"max_brightness": "100", "brightness": "25", "bl_power": "0", "resume_brightness": "25", "fade_ms": "400"} {
		if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	next := g.backlightPrefs
	next.Device, next.Mode, next.IdleSeconds = board, "auto", 10
	if err := g.saveBacklight(next); err != nil {
		t.Fatal(err)
	}
	gate, err := g.openInputGate()
	if err != nil {
		t.Fatal(err)
	}
	defer g.closeInputGate(gate)
	if atomic.LoadUint64(gate.word()) != 0 {
		t.Fatal("first normal tap should pass")
	}
	light := 500.0
	g.light.Filtered = &light
	start := g.backlightRuntime.lastActivity
	g.tickBacklight(start)
	assertHardware := func(name string, want int) {
		t.Helper()
		if got, err := readInt(filepath.Join(board, name)); err != nil || got != want {
			t.Fatalf("%s = %d (%v), want %d", name, got, err, want)
		}
	}
	assertHardware("brightness", 55)
	before := g.snapshot()
	g.tickBacklight(start.Add(11 * time.Second))
	assertHardware("bl_power", 4)
	if atomic.LoadUint64(gate.word()) != inputAsleep {
		t.Fatal("sleep did not close the input gate")
	}
	after := g.snapshot()
	if before["screen_asleep"] != false || after["screen_asleep"] != true {
		t.Fatalf("live snapshot did not report sleep transition")
	}
	assertHardware("fade_ms", 400)
	light = 900
	g.tickBacklight(start.Add(12 * time.Second))
	assertHardware("bl_power", 4)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/display/touch", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("X-HMI-Display-Key", g.displayKey)
	r.Header.Set("Content-Type", "application/json")
	g.routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("touch status %d: %s", w.Code, w.Body)
	}
	g.tickBacklight(time.Now())
	assertHardware("bl_power", 0)
	assertHardware("brightness", 91)
	wake := g.snapshot()
	cutoff := atomic.LoadUint64(gate.word())
	if cutoff == inputAsleep || cutoff == 0 {
		t.Fatal("missing wake event cutoff")
	}
	if wake["screen_asleep"] != false || wake["screen_wake_generation"] != uint64(1) {
		t.Fatalf("live snapshot lost wake transition: %v / %v", wake["screen_asleep"], wake["screen_wake_generation"])
	}
	g.refreshHardware()
	if atomic.LoadUint64(gate.word()) != cutoff {
		t.Fatal("normal refresh invalidated an awake tap")
	}
	if g.snapshot()["screen_wake_generation"] != uint64(1) {
		t.Fatal("hardware refresh was counted as a second wake")
	}
	w = httptest.NewRecorder()
	r.RemoteAddr = "192.168.0.5:12345"
	g.routes().ServeHTTP(w, r)
	if w.Code < 400 {
		t.Fatalf("remote touch was accepted: %d", w.Code)
	}
}

func TestBrightnessMaxLuxEntity(t *testing.T) {
	g := testGateway(t)
	read := func() entity {
		return g.snapshot()["entities"].(map[string]entity)[brightnessMaxLuxEntity]
	}
	if initial := read(); initial.State != 1000.0 || initial.Attributes["unit_of_measurement"] != "lx" {
		t.Fatalf("initial sampling upper limit: %#v", initial)
	}
	g.backlightRuntime.hasLux = true
	if err := g.localCommand(brightnessMaxLuxEntity, "number.set_value", object{"value": 780.5}); err != nil {
		t.Fatal(err)
	}
	if updated := read(); updated.State != 780.5 || g.backlightRuntime.hasLux {
		t.Fatalf("updated limit or mapping cache: %#v, %t", updated, g.backlightRuntime.hasLux)
	}
	for _, invalid := range []any{0.0, -1.0, 100000.0, "200"} {
		if err := g.localCommand(brightnessMaxLuxEntity, "number.set_value", object{"value": invalid}); err == nil {
			t.Fatalf("accepted invalid lux limit %v", invalid)
		}
	}
	var saved backlightSettings
	if err := optionalJSON(filepath.Join(g.data, backlightSettingsFile), &saved); err != nil || saved.MaxLux != 780.5 {
		t.Fatalf("saved upper limit: %v (%v)", saved.MaxLux, err)
	}
}

func TestBrightnessMappingBounded(t *testing.T) {
	prefs := defaultBacklightSettings("")
	prefs.Mapping = "if (lux < 10) return 5;\nreturn lux / maxLux * 100;"
	program, err := prefs.validate()
	if err != nil {
		t.Fatal(err)
	}
	for lux, want := range map[float64]float64{-10: 5, 500: 50, 1500: 100} {
		if got, err := mapBrightness(program, lux, 1000); err != nil || got != want {
			t.Fatalf("lux %g: got %g (%v), want %g", lux, got, err, want)
		}
	}
	prefs.Mapping = "while (true) {}"
	program, err = prefs.validate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mapBrightness(program, 100, 1000); err == nil {
		t.Fatal("infinite JS was accepted")
	}
}

func TestScanAddresses(t *testing.T) {
	output := "     0  1  2  3  4  5  6  7  8  9  a  b  c  d  e  f\n" +
		"00:                         08 -- -- -- -- -- -- --\n" +
		"20: -- -- -- 23 -- -- -- -- -- -- -- -- -- -- -- --\n" +
		"40: 40 -- -- -- -- -- -- -- -- -- -- -- -- -- -- --\n" +
		"70: -- -- -- -- -- -- -- UU\n"
	if got, want := scanAddresses(output), []string{"0x08", "0x23", "0x40"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBacklightRebootRestoresNonzeroLevel(t *testing.T) {
	for _, mode := range []string{"manual", "auto"} {
		t.Run(mode, func(t *testing.T) {
			g := testGateway(t)
			board := t.TempDir()
			for name, value := range map[string]string{"max_brightness": "100", "brightness": "5", "bl_power": "0", "resume_brightness": "5"} {
				if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			prefs := g.backlightPrefs
			prefs.Device, prefs.Mode = board, mode
			if err := g.saveBacklight(prefs); err != nil {
				t.Fatal(err)
			}
			if err := g.setActiveBrightness(64); err != nil {
				t.Fatal(err)
			}
			if err := g.applyBacklight(levelEntity, "number.set_value", object{"value": float64(0)}); err != nil {
				t.Fatal(err)
			}
			restarted, err := openGateway(t.Context(), g.data, g.dist, "127.0.0.1", 0)
			if err != nil {
				t.Fatal(err)
			}
			restarted.hw.setPath(board)
			restarted.refreshHardware()
			restarted.restoreStartupBrightness()
			if got, err := readInt(filepath.Join(board, "brightness")); err != nil || got != 64 {
				t.Fatalf("restarted brightness = %d (%v), want 64", got, err)
			}
		})
	}
}

func TestTouchActivityResetsIdleTimeout(t *testing.T) {
	g := testGateway(t)
	board := t.TempDir()
	for name, value := range map[string]string{"max_brightness": "100", "brightness": "40", "bl_power": "0"} {
		if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	prefs := g.backlightPrefs
	prefs.Device = board
	prefs.IdleSeconds = 5
	prefs.WakeTouch = false
	if err := g.saveBacklight(prefs); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	g.backlightRuntime.lastActivity = start
	for i := range 3 {
		at := start.Add(time.Duration(i+1) * 3 * time.Second)
		g.recordInputActivity(at, true)
		g.tickBacklight(at.Add(2 * time.Second))
		if power, _ := readInt(filepath.Join(board, "bl_power")); power != 0 {
			t.Fatalf("display went to sleep during interaction: bl_power=%d", power)
		}
	}
	g.tickBacklight(g.backlightRuntime.lastActivity.Add(5 * time.Second))
	if power, _ := readInt(filepath.Join(board, "bl_power")); power != 4 {
		t.Fatalf("display did not sleep after the reset timeout: bl_power=%d", power)
	}
}

func TestRadarWakesWithoutChangingIdleTimer(t *testing.T) {
	for _, source := range []string{radarOccupancyEntity} {
		t.Run(source, func(t *testing.T) {
			g := testGateway(t)
			board := t.TempDir()
			for name, value := range map[string]string{
				"max_brightness": "100", "brightness": "0", "bl_power": "4", "resume_brightness": "25", "fade_ms": "400",
			} {
				if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			next := g.backlightPrefs
			next.Device, next.IdleSeconds, next.WakeRadar, next.RadarEntity = board, 10, true, source
			if err := g.saveBacklight(next); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			g.tickBacklight(start)
			assertPower := func(want int) {
				t.Helper()
				if got, err := readInt(filepath.Join(board, "bl_power")); err != nil || got != want {
					t.Fatalf("bl_power = %d (%v), want %d", got, err, want)
				}
			}
			detect := func(active bool) {
				if localRadarSource(source) {
					g.publishRadar(radarReading{Status: "ready", Targets: &radarTargets{
						Occupancy: active, Moving: active && source != radarStillEntity, Still: active && source == radarStillEntity,
					}})
					select {
					case <-g.backlightInput:
					default:
						t.Fatal("local radar did not signal the wake check")
					}
					return
				}
				state := "off"
				if active {
					state = "on"
				}
				g.remote[source] = entity{State: state}
			}

			assertPower(4)
			detect(true)
			g.tickBacklight(start)
			assertPower(0)
			awakeAt := g.backlightRuntime.lastActivity
			g.tickBacklight(awakeAt.Add(5 * time.Second)) // Still occupied.
			detect(false)
			g.tickBacklight(awakeAt.Add(7 * time.Second))
			detect(true)
			g.tickBacklight(awakeAt.Add(9 * time.Second))
			assertPower(0)
			if got := g.backlightRuntime.lastActivity; !got.Equal(awakeAt) {
				t.Fatalf("radar reset the idle timer: %v -> %v", awakeAt, got)
			}
			g.tickBacklight(awakeAt.Add(10 * time.Second))
			assertPower(4)
			g.tickBacklight(awakeAt.Add(11 * time.Second)) // The same detection must not wake the screen again.
			assertPower(4)
			detect(false)
			g.tickBacklight(awakeAt.Add(12 * time.Second))
			assertPower(4)
			detect(true)
			g.tickBacklight(awakeAt.Add(13 * time.Second))
			assertPower(0)
		})
	}
}

func TestExternalWarpCountsWakeGenerationOnce(t *testing.T) {
	g := testGateway(t)
	board := t.TempDir()
	for name, value := range map[string]string{"max_brightness": "100", "brightness": "20", "bl_power": "0", "panel_state": "on", "resume_brightness": "20"} {
		if err := os.WriteFile(filepath.Join(board, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g.hw.setPath(board)
	g.backlightPrefs.Device = board
	g.backlightPrefs.IdleSeconds = 30
	g.local[powerEntity] = entity{State: "off"}
	g.backlightRuntime.idleOff = true
	g.backlightRuntime.lastActivity = time.Now().Add(-time.Minute)
	before := g.backlightRuntime.wakeGeneration
	g.tickBacklight(time.Now())
	if got := g.backlightRuntime.wakeGeneration; got != before+1 {
		t.Fatalf("external wake generation = %d, want %d", got, before+1)
	}
	if g.local[powerEntity].State != "on" || g.backlightRuntime.idleOff {
		t.Fatal("external wake did not reconcile panel state")
	}
	g.tickBacklight(time.Now().Add(time.Second))
	if got := g.backlightRuntime.wakeGeneration; got != before+1 {
		t.Fatalf("external wake was counted more than once: %d", got)
	}
}
