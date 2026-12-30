package main

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type sequenceGPIO struct {
	mockGPIO
	readLevel func() (bool, error)
}

func (s *sequenceGPIO) read() (bool, error) { return s.readLevel() }

func TestGPIOStableBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{data: t.TempDir()}
		defer g.closeGPIO()
		var configured bool
		var started time.Time
		var reads [3]int
		var previous any
		g.gpio.open = func(n int, output, high bool, bias gpioBias) (gpioPort, error) {
			return &sequenceGPIO{readLevel: func() (bool, error) {
				if !configured {
					t.Fatal("read before bias was applied")
				}
				if v := g.gpioEntities["panel.input_gpio1"].State; v != previous {
					t.Fatalf("published intermediate level %v", v)
				}
				i := reads[n]
				reads[n]++
				if elapsed := time.Since(started); elapsed != time.Duration(20+i*5)*time.Millisecond {
					t.Fatalf("line %d read %d at %v", n, i, elapsed)
				}
				if n == 2 && i == 2 {
					return false, errors.New("transient")
				}
				if n == 1 {
					return i >= 3, nil
				}
				return true, nil
			}}, nil
		}
		g.gpio.exchangeBias = func(_ int, _ gpioBias) (gpioBias, error) {
			configured = true
			started = time.Now()
			return gpioBiasDisabled, nil
		}
		settings := gpioSettings{Inputs: []gpioEntry{{GPIO: 1, Name: "A", Bias: gpioBiasDefault}, {GPIO: 2, Name: "B", Bias: gpioBiasUp}}}
		if err := g.applyGPIO(settings, false); err != nil {
			t.Fatal(err)
		}
		if time.Since(started) != 45*time.Millisecond || reads != [3]int{0, 6, 6} {
			t.Fatalf("inputs were not settled together: %v %v", reads, time.Since(started))
		}
		if g.gpioEntities["panel.input_gpio1"].State != true || g.gpioEntities["panel.input_gpio2"].State != true {
			t.Fatal(g.gpioEntities)
		}
		previous = true
		reads = [3]int{}
		configured = false
		settings.Inputs[1].Name = "renamed"
		if err := g.applyGPIO(settings, true); err != nil {
			t.Fatal(err)
		}
		settings.Inputs[1].Bias = gpioBiasDown
		if err := g.applyGPIO(settings, true); err != nil {
			t.Fatal(err)
		}
		if reads != [3]int{0, 0, 6} {
			t.Fatalf("bias change sampled unrelated inputs: %v", reads)
		}
	})
}

func TestGPIOStableTimeoutAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{data: t.TempDir()}
		defer g.closeGPIO()
		reads := 0
		noisy := true
		g.gpio.open = func(n int, output, high bool, bias gpioBias) (gpioPort, error) {
			if n == 1 {
				return &mockGPIO{high: true}, nil
			}
			return &sequenceGPIO{readLevel: func() (bool, error) {
				reads++
				return noisy && reads%2 == 1, nil
			}}, nil
		}
		settings := gpioSettings{Inputs: []gpioEntry{{GPIO: 1, Name: "A"}, {GPIO: 2, Name: "B"}}}
		start := time.Now()
		if err := g.applyGPIO(settings, true); err != nil {
			t.Fatal(err)
		}
		if time.Since(start) != 200*time.Millisecond || g.gpioEntities["panel.input_gpio1"].State != true {
			t.Fatal("one unstable input blocked a stable input")
		}
		check := func(want any) {
			t.Helper()
			e := g.gpioEntities["panel.input_gpio2"]
			if e.State != want || (want == "unavailable") != (e.Attributes["error"] != nil) {
				t.Fatalf("want %v, got %+v", want, e)
			}
		}
		check("unavailable")
		poll := func(count int) {
			t.Helper()
			before := reads
			if g.sampleGPIO(t.Context(), time.Now()) != 100*time.Millisecond || reads-before != count {
				t.Fatalf("poll made %d reads, want %d", reads-before, count)
			}
		}
		poll(3)
		check("unavailable")
		noisy = false
		poll(3)
		check(false)
		poll(1)
		check(false)
	})
}

func TestGPIOStableInitialAutomation(t *testing.T) {
	g := testGateway(t)
	const id = "panel.input_gpio104"
	for _, initial := range []bool{false, true} {
		rule := automationRule{Entity: id, TriggerOnInitialState: initial, OnValue: &automationOnValue{Action: object{
			"action": "js", "code": `[[[ setCssVar("--edges",cssVar("--edges","")+trigger.from+"->"+trigger.to+"|"); ]]]`,
		}}}
		programs, err := compileAutomation(automationDocument{Automations: []automationRule{rule}})
		if err != nil {
			t.Fatal(err)
		}
		rt := newAutomationRuntime(programs, "session", true)
		events := map[string]entity{}
		for _, v := range []any{nil, "unavailable", false, "unavailable", false, true, true} {
			if v != nil {
				events[id] = entity{State: v}
			}
			g.automation.mu.Lock()
			g.collectAutomation(rt, time.Now(), events, map[string]string{})
			g.automation.mu.Unlock()
			awaitAutomation(t, func() bool {
				g.automation.mu.Lock()
				defer g.automation.mu.Unlock()
				return rt.state[0].outstanding == 0
			})
		}
		want := "false->true|"
		if initial {
			want = "null->false|" + want
		}
		if rt.values["--edges"] != want {
			t.Fatalf("initial=%v: %v %v", initial, rt.values, rt.log)
		}
	}
}
