package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const pulseID = "panel.output_gpio97"
const pulseInputID = "panel.input_gpio104"

type pulseMock struct {
	mockGPIO
	times  []time.Time
	levels []bool
	hook   func(bool)
}

func (m *pulseMock) write(high bool) error {
	if err := m.mockGPIO.write(high); err != nil {
		return err
	}
	m.times = append(m.times, time.Now())
	m.levels = append(m.levels, high)
	if m.hook != nil {
		m.hook(high)
	}
	return nil
}

func pulseSettings() gpioSettings {
	return gpioSettings{
		Inputs: []gpioEntry{{GPIO: 104, Inverted: true, Name: "反馈"}},
		Outputs: []gpioEntry{{GPIO: 97, Name: "测试", Mode: "pulse", Pulse: &pulseConfig{
			Idle: "low", Startup: 500, Before: 150, After: 80,
			Symbols:  map[string]pulseSymbol{"S": {"high", 40, 25, 60}, "L": {"high", 100, 80, 130}, "G": {"low", 40, 25, 60}},
			Commands: map[string][]string{"turn_on": {"S", "G", "L"}, "turn_off": {"L", "G", "S"}, "toggle": {"L", "G", "L"}, "复位": {"S"}},
		}}}}
}

func setupPulse(t *testing.T, g *gateway, s gpioSettings) (*pulseMock, *mockGPIO) {
	t.Helper()
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	out := &pulseMock{}
	in := &mockGPIO{high: true}
	g.gpio.open = func(n int, output, high bool, b gpioBias) (gpioPort, error) {
		if !output {
			return in, nil
		}
		if n != 97 {
			return &mockGPIO{output: true, high: high}, nil
		}
		out.output, out.high = true, high
		return out, nil
	}
	if err := g.applyGPIO(s, true); err != nil {
		t.Fatal(err)
	}
	return out, in
}

func TestPulseProtocol(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{data: t.TempDir()}
		defer g.closeGPIO()
		s := pulseSettings()
		out, _ := setupPulse(t, g, s)
		start := time.Now()
		if len(out.times) != 0 || out.high || g.gpioEntities[pulseID].State != "unknown" {
			t.Fatal("startup replayed command or fabricated state")
		}
		for i, op := range []string{"switch.turn_on", "switch.turn_off", "switch.toggle"} {
			out.times = nil
			out.levels = nil
			if err := g.gpioCommand(pulseID, op); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.levels, []bool{false, true, false, true, false}) {
				t.Fatal(out.levels)
			}
			var widths []int
			for j := 1; j < len(out.times); j++ {
				widths = append(widths, int(out.times[j].Sub(out.times[j-1]).Milliseconds()))
			}
			widths = append(widths, int(time.Since(out.times[4]).Milliseconds()))
			if i == 0 && out.times[0].Sub(start) != 500*time.Millisecond {
				t.Fatal("startup guard")
			}
			if !slices.Equal(widths, [][]int{{150, 40, 40, 100, 80}, {150, 100, 40, 40, 80}, {150, 100, 40, 100, 80}}[i]) {
				t.Fatal(widths)
			}
			t.Logf("wave %s %d %d %d %d %d", op, widths[0], widths[1], widths[2], widths[3], widths[4])
		}
		for _, op := range []string{"gpio.set_high", "gpio.set_low", "button.press"} {
			if g.gpioCommand(pulseID, op) == nil {
				t.Fatal(op)
			}
		}
		var saved gpioSettings
		if err := readJSON(filepath.Join(g.data, gpioSettingsFile), &saved); err != nil || saved.validate() != nil || saved.Outputs[0].Pulse.Commands["复位"][0] != "S" {
			t.Fatal(err, saved)
		}
		s.Outputs[0].Pulse.Idle = "high"
		if err := g.applyGPIO(s, true); err != nil || !out.high {
			t.Fatal(err, out.high)
		}
		s.Outputs[0].Pulse = nil
		s.Outputs[0].Mode = "continuous"
		if err := g.applyGPIO(s, true); err != nil || !out.high {
			t.Fatal(err, out.high)
		}
		if err := g.runGPIO(t.Context(), pulseID, gpioOutputService, "turn_on"); err == nil {
			t.Fatal("continuous output accepted pulse")
		}
	})
}

func TestPulseFeedback(t *testing.T) {
	for _, tc := range []struct {
		name, command                string
		retries, successAt, attempts int
		fail                         bool
	}{
		{"retry", "turn_on", 2, 2, 2, false},
		{"exhausted", "turn_on", 2, 0, 3, true},
		{"disabled", "turn_on", 0, 0, 1, true},
		{"custom", "复位", 1, 2, 2, false},
		{"no expectation", "复位", 2, 0, 1, false},
		{"toggle", "toggle", 1, 2, 2, false},
		{"late toggle", "toggle", 1, 0, 1, false},
		{"derived", "toggle", 1, 1, 1, false},
		{"read error", "turn_on", 2, 0, 0, true},
		{"unstable", "toggle", 2, 0, 0, true},
		{"timeout", "turn_on", 2, 0, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &gateway{data: t.TempDir()}
				defer g.closeGPIO()
				s := pulseSettings()
				p := s.Outputs[0].Pulse
				p.Feedback = &pulseFeedback{Entity: pulseInputID, Retries: tc.retries}
				if tc.name == "custom" {
					p.Feedback.Expect = map[string]bool{"复位": true}
				}
				if tc.name == "derived" {
					delete(p.Commands, "toggle")
				}
				out, in := setupPulse(t, g, s)
				if g.gpioEntities[pulseID].State != "off" {
					t.Fatal("wrong inversion")
				}
				stepCount := 5
				if tc.command == "复位" {
					stepCount = 3
				}
				if tc.name == "read error" {
					in.closed = true
				}
				if tc.name == "unstable" {
					g.gpio.lines[0].port = &sequenceGPIO{readLevel: func() (bool, error) { in.high = !in.high; return in.high, nil }}
				}
				out.hook = func(high bool) {
					if tc.name == "timeout" && high {
						time.Sleep(30 * time.Millisecond)
					}
					if len(out.times) == stepCount*tc.successAt {
						in.high = false
					}
					if tc.name == "late toggle" && len(out.times) == stepCount {
						time.AfterFunc(410*time.Millisecond, func() {
							g.gpio.mu.Lock()
							in.high = false
							g.gpio.mu.Unlock()
						})
					}
				}
				err := g.runGPIO(t.Context(), pulseID, gpioOutputService, tc.command)
				v := g.gpioEntities[pulseID]
				if (err != nil) != tc.fail || v.Attributes["attempts"] != tc.attempts || v.Attributes["busy"] != false || out.high {
					t.Fatalf("%v %+v %v", err, v, out.levels)
				}
				if tc.name == "timeout" && (v.Attributes["timing_error"] != true || len(out.times) != 3) {
					t.Fatal(v, out.levels)
				}
				if tc.name == "derived" && out.times[2].Sub(out.times[1]) != 40*time.Millisecond {
					t.Fatal("wrong derived command")
				}
				if !tc.fail && tc.name != "no expectation" {
					if v.State != "on" || g.gpioEntities[pulseInputID].State != true {
						t.Fatal(v)
					}
					in.high = true
					g.sampleGPIO(t.Context(), time.Now())
					if g.gpioEntities[pulseID].State != "off" {
						t.Fatal("missing external update")
					}
				}
			})
		})
	}
}

func TestPulseSerialAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{data: t.TempDir()}
		s := pulseSettings()
		s.Outputs = append(s.Outputs, gpioEntry{GPIO: 98, Name: "other"})
		out, _ := setupPulse(t, g, s)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 2)
		edge := make(chan struct{}, 1)
		out.hook = func(high bool) {
			if high && len(out.times) == 2 {
				edge <- struct{}{}
			}
		}
		go func() { done <- g.runGPIO(ctx, pulseID, "switch.turn_on", "") }()
		<-edge
		time.Sleep(10 * time.Millisecond)
		cancel()
		go func() { done <- g.gpioCommand(pulseID, "switch.turn_off") }()
		synctest.Wait()
		if err := g.gpioCommand("panel.output_gpio98", "switch.turn_on"); err != nil {
			t.Fatal(err)
		}
		g.gpio.mu.Lock()
		err := g.applyGPIO(s, true)
		g.gpio.mu.Unlock()
		if err == nil {
			t.Fatal("changed active lines")
		}
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		synctest.Wait()
		g.closeGPIO()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !out.closed || len(out.times) != 10 || out.times[2].Sub(out.times[1]) != 40*time.Millisecond || out.times[5].Sub(out.times[4]) < 80*time.Millisecond {
			t.Fatal(out.times)
		}
	})
}

func TestPulseActionAndAPI(t *testing.T) {
	g := testGateway(t)
	defer g.closeGPIO()
	s := pulseSettings()
	p := s.Outputs[0].Pulse
	p.Startup, p.Before, p.After = 0, 0, 0
	p.Symbols["S"] = pulseSymbol{Level: "high", Duration: 2}
	out, _ := setupPulse(t, g, s)
	action := func(service string, data any) object {
		return object{"action": "call-service", "service": service, "data": data, "target": object{"entity_id": pulseID}}
	}
	for _, a := range []object{action("switch.turn_on", "复位"), action("gpio_output", object{"level": "high"}), action("gpio_output", ""), action("gpio_output", false)} {
		if compileActionList(&automationProgram{}, a) == nil {
			t.Fatal(a)
		}
	}
	var prog automationProgram
	if err := compileActionList(&prog, []object{action("gpio_output", "[[[ return trigger.button.id; ]]]"), action("gpio_output", "missing"), action("gpio_output", "复位")}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	g.automation.mu.Lock()
	err := g.submitProgramLocked(g.automation.device, prog, automationTrigger{Kind: "tap", Button: &buttonTrigger{ID: "复位"}}, "widget:pulse", true, func(err error) { result <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil || !strings.Contains(err.Error(), "missing") || len(out.times) != 3 {
		t.Fatal(err, out.times)
	}
	w := httptest.NewRecorder()
	g.gpioSettingsAPI(w, httptest.NewRequest("GET", "/api/gpio", nil))
	var snap struct {
		Outputs []struct {
			Command string       `json:"last_command"`
			Pulse   *pulseConfig `json:"pulse"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil || len(snap.Outputs) != 1 || snap.Outputs[0].Command != "复位" || snap.Outputs[0].Pulse == nil {
		t.Fatal(err, w.Body.String())
	}
}

func TestPulseInvalidConfig(t *testing.T) {
	for i, change := range []func(*gpioEntry){
		func(e *gpioEntry) { e.Restore = true }, func(e *gpioEntry) { e.Inverted = true },
		func(e *gpioEntry) { e.Pulse.Commands["bad"] = []string{"missing"} },
		func(e *gpioEntry) { e.Pulse.Feedback = &pulseFeedback{Entity: pulseID} },
		func(e *gpioEntry) { e.Pulse.Feedback = &pulseFeedback{Entity: pulseInputID, Retries: -1} },
		func(e *gpioEntry) { e.Pulse.Feedback = &pulseFeedback{Entity: pulseInputID, Retries: 11} },
		func(e *gpioEntry) { e.Pulse.Feedback = &pulseFeedback{Entity: pulseInputID, Retries: 2, Timeout: 5000} },
		func(e *gpioEntry) { e.Pulse.Symbols["L"] = pulseSymbol{"high", 40, 50, 100} },
	} {
		s := pulseSettings()
		change(&s.Outputs[0])
		if s.validate() == nil {
			t.Fatalf("accepted invalid config %d", i)
		}
	}
	s := pulseSettings()
	for i := range 200 {
		s.Outputs[0].Pulse.Commands[fmt.Sprint(i)] = []string{"L"}
	}
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPulsePreviewAndFeedbackFailure(t *testing.T) {
	g := testGateway(t)
	defer g.closeGPIO()
	settings := pulseSettings()
	p := settings.Outputs[0].Pulse
	p.Startup, p.Before, p.After = 0, 0, 0
	p.Symbols["S"] = pulseSymbol{Level: "high", Duration: 2}
	p.Feedback = &pulseFeedback{Entity: pulseInputID, Samples: 1, Timeout: 10, Retries: 1, Expect: map[string]bool{"复位": true}}
	out, _ := setupPulse(t, g, settings)
	doc := dynamicProject(t, "label", `text: Relay
tap_action:
  - action: call-service
    service: gpio_output
    target: {entity_id: panel.output_gpio97}
    data: 复位
  - action: call-service
    service: gpio_output
    target: {entity_id: panel.output_gpio97}
    data: toggle`)
	if err := g.compileStyles(&doc); err != nil {
		t.Fatal(err)
	}
	draft := g.openActionDraft(httptest.NewRequest("POST", "/", nil), doc, &streamData{draft: &doc}, make(chan struct{}, 1))
	defer g.closeActionDraft(draft)
	w := httptest.NewRecorder()
	g.previewAction(w, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"draft":%q,"widget":"target","event":"tap"}`, draft.id))))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "模拟 gpio_output 复位") || len(out.times) != 0 {
		t.Fatal(w.Body.String(), out.times)
	}
	if err := actionTestRun(t, g, *doc.Actions["target"].Tap); err == nil || !strings.Contains(err.Error(), "反馈超时") || len(out.times) != 6 || g.gpioEntities[pulseID].Attributes["last_command"] != "复位" {
		t.Fatal(err, out.times)
	}
}

func fastPulseSettings() gpioSettings {
	s := pulseSettings()
	p := s.Outputs[0].Pulse
	p.BeforeMode, p.Before, p.After = "remaining", 110, 60
	p.Symbols = map[string]pulseSymbol{"S": {"high", 15, 9, 24}, "G": {"low", 15, 9, 24}, "L": {"high", 50, 40, 65}}
	p.Feedback = &pulseFeedback{Precheck: "auto", Entity: pulseInputID, Samples: 3, Interval: 5, Timeout: 300, Retries: 1}
	return s
}

func TestPulseIdleCredit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gateway{data: t.TempDir()}
		defer g.closeGPIO()
		s := fastPulseSettings()
		out, in := setupPulse(t, g, s)
		end := time.Now()
		for i, tc := range []struct {
			command                    string
			pause, wait, pre, duration int
			op                         string
		}{
			{"turn_on", 0, 0, 0, 650, "turn_on"},
			{"turn_off", 0, 100, 0, 250, "turn_off"},
			{"turn_on", 40, 60, 0, 210, "turn_on"},
			{"toggle", 110, 0, 10, 195, "toggle"},
			{"turn_on", 200, 0, 0, 150, "turn_on"},
			{"toggle", 200, 0, 10, 160, "turn_off"},
			{"turn_on", 200, 110, 0, 260, "turn_on"},
		} {
			if i == 5 {
				delete(s.Outputs[0].Pulse.Commands, "toggle")
				if err := g.applyGPIO(s, true); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(msPulse(tc.pause))
			if i == 6 {
				out.high = true
			} // continuity lost
			out.times = nil
			out.hook = func(bool) {
				if len(out.times) == 5 {
					in.high = i%2 != 0
				}
			}
			if err := g.gpioCommand(pulseID, "switch."+tc.command); err != nil {
				t.Fatal(err)
			}
			a := g.gpioEntities[pulseID].Attributes
			d := a["last_timing"].(object)
			if d["sequence"] != tc.op || d["idle_wait_us"] != int64(tc.wait*1000) || d["idle_saved_us"] != int64((110-tc.wait)*1000) ||
				d["precheck_us"] != int64(tc.pre*1000) || d["feedback_us"] != int64(10000) || a["last_duration_ms"] != int64(tc.duration) {
				t.Fatalf("case %d %+v", i, a)
			}
			if gap := out.times[1].Sub(end); gap < 170*time.Millisecond || (i == 1 || i == 2) && gap != 170*time.Millisecond {
				t.Fatal(i, gap)
			}
			widths := []int64{}
			for j, part := range d["segments"].([]object) {
				w := out.times[j+2].Sub(out.times[j+1])
				if part["actual_us"] != w.Microseconds() || part["out_of_range"] != false {
					t.Fatal(part)
				}
				widths = append(widths, w.Milliseconds())
			}
			t.Logf("frame %d %d %d %d %d", out.times[1].Sub(end).Milliseconds(), widths[0], widths[1], widths[2], (i+1)%2)
			end = out.times[4]
		}
		rec := httptest.NewRecorder()
		g.gpioSettingsAPI(rec, httptest.NewRequest("GET", "/api/gpio", nil))
		if !strings.Contains(rec.Body.String(), `"actual_us":15000`) || !strings.Contains(rec.Body.String(), `"precheck":"auto"`) {
			t.Fatal(rec.Body.String())
		}
	})
}

func TestPulsePrecheckAndTiming(t *testing.T) {
	for _, tc := range []struct {
		name                string
		prechecks, attempts int
		fail                bool
	}{
		{"legacy", 1, 1, false}, {"pending", 1, 1, false}, {"custom", 0, 1, false}, {"broken", 1, 0, true},
		{"retry", 1, 2, false}, {"late", 1, 1, false}, {"toggle", 2, 2, false}, {"overrun", 0, 1, true},
		{"final", 0, 1, true}, {"edge", 0, 1, true}, {"long", 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &gateway{data: t.TempDir()}
				defer g.closeGPIO()
				s := fastPulseSettings()
				p := s.Outputs[0].Pulse
				cmd := "turn_on"
				if tc.name == "legacy" {
					p.Feedback.Precheck = ""
					p.BeforeMode = ""
				}
				if tc.name == "custom" {
					cmd = "复位"
				}
				if tc.name == "toggle" {
					cmd = "toggle"
				}
				if tc.name == "long" {
					cmd = "复位"
					p.Commands[cmd] = strings.Fields(strings.Repeat("S G ", 50))
				}
				out, in := setupPulse(t, g, s)
				if tc.name == "pending" || tc.name == "broken" {
					g.gpio.lines[0].pending = true
				}
				if tc.name == "broken" {
					in.closed = true
				}
				out.hook = func(bool) {
					switch tc.name {
					case "retry", "toggle":
						if len(out.times) == 10 {
							in.high = false
						}
					case "late":
						if len(out.times) == 5 {
							time.AfterFunc(364*time.Millisecond, func() { g.gpio.mu.Lock(); in.high = false; g.gpio.mu.Unlock() })
						}
					case "edge", "final", "overrun":
						if len(out.times) == map[string]int{"edge": 3, "final": 5, "overrun": 2}[tc.name] {
							time.Sleep(20 * time.Millisecond)
						}
					default:
						in.high = false
					}
				}
				err := g.runGPIO(t.Context(), pulseID, gpioOutputService, cmd)
				a := g.gpioEntities[pulseID].Attributes
				d := a["last_timing"].(object)
				if (err != nil) != tc.fail || d["prechecks"] != tc.prechecks || a["attempts"] != tc.attempts || out.high {
					t.Fatalf("%v %+v", err, a)
				}
				if tc.name == "legacy" && a["last_duration_ms"] != int64(770) {
					t.Fatal(a)
				}
				if tc.name == "toggle" && d["sequence"] != "turn_on" {
					t.Fatal(d)
				}
				parts := d["segments"].([]object)
				if tc.name == "long" && (len(parts) != 64 || parts[63]["index"] != 100) {
					t.Fatal(d)
				}
				if tc.fail && tc.name != "broken" {
					last := parts[len(parts)-1]
					if a["timing_error"] != true || last["out_of_range"] != true || last["actual_us"] != int64((last["target_ms"].(int)+20)*1000) {
						t.Fatal(a)
					}
					out.hook = nil
					in.high = false
					time.Sleep(time.Second)
					if err := g.gpioCommand(pulseID, "switch.turn_on"); err != nil {
						t.Fatal(err)
					}
					if g.gpioEntities[pulseID].Attributes["last_timing"].(object)["idle_wait_us"] != int64(110000) {
						t.Fatal("reused after timing failure")
					}
				}
			})
		})
	}
	for _, key := range []string{"idle_before_mode", "precheck"} {
		s := fastPulseSettings()
		if key == "precheck" {
			s.Outputs[0].Pulse.Feedback.Precheck = "sometimes"
		} else {
			s.Outputs[0].Pulse.BeforeMode = "none"
		}
		if err := s.validate(); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatal(key, err)
		}
	}
}
