package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestEntityHistoryGPIOReconciliation(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		const feedback, relay = "panel.input_gpio104", "panel.output_gpio97"
		start := func(fault string, high bool) (*gateway, *gpioLine) {
			g := &gateway{data: dir}
			in := &gpioLine{gpioSpec: gpioSpec{gpioEntry: gpioEntry{GPIO: 104, Name: "private-input", Inverted: true}}, port: &mockGPIO{}, high: high, err: fault}
			out := &gpioLine{gpioSpec: gpioSpec{gpioEntry: gpioEntry{GPIO: 97}, output: true}, port: &mockGPIO{}, pulses: &pulseRuntime{feedback: in}}
			g.gpio.lines = []*gpioLine{in, out}
			g.publishGPIO()
			g.startEntityHistory()
			return g, in
		}
		stop := func(g *gateway) {
			if err := g.stopEntityHistory(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
		}
		g, _ := start("", false)
		first := g.history.entries[relay].entityTimes
		if g.gpioEntities[relay].State != "on" || g.gpioEntities[feedback].State != true {
			t.Fatal("incorrect feedback")
		}
		stop(g)
		file := filepath.Join(dir, "entity_history.json")
		b, err := os.ReadFile(file)
		if err != nil || bytes.Contains(b, []byte("private-input")) {
			t.Fatal("history privacy", err)
		}
		for _, id := range []string{panelRuntimeEntity, panelDateTimeEntity, panelRestartEntity, captureEntity} {
			if bytes.Contains(b, []byte(id+"\"")) {
				t.Fatal("volatile entity on disk", id)
			}
		}
		g, in := start("settling", false)
		if v := g.gpioEntities[relay]; v.State != "unavailable" {
			t.Fatal("replayed saved state", v)
		}
		stop(g)
		if got := readHistoryFile(t, file)[relay].entityTimes; got != first {
			t.Fatal("transient overwrote good sample", got)
		}
		g, in = start("settling", false)
		time.Sleep(time.Second)
		in.err = ""
		g.publishGPIO()
		if got := g.history.entries[relay].entityTimes; got != first {
			t.Fatal("lost feedback continuity", first, got)
		}
		time.Sleep(time.Second)
		g.gpio.lines[1].pulses.Busy = true
		g.publishGPIO()
		attr := g.history.entries[relay].entityTimes
		if attr.Changed != first.Changed || attr.Updated == first.Updated {
			t.Fatal("attribute-only change", attr)
		}
		time.Sleep(time.Second)
		g.publishGPIO()
		if got := g.history.entries[relay].entityTimes; got != attr {
			t.Fatal("repeat sample", got)
		}
		// Both edges happen without a single subscriber.
		in.high = true
		g.publishGPIO()
		time.Sleep(time.Second)
		in.high = false
		g.publishGPIO()
		last := g.history.entries[relay].entityTimes
		if last.Changed == attr.Changed || last.Updated != last.Changed {
			t.Fatal("coalesced edges", last)
		}
		stop(g)
		g, _ = start("", false)
		if got := g.history.entries[relay].entityTimes; got.Changed != last.Changed || got.Updated == last.Updated {
			t.Fatal("changed attributes at restart", got)
		}
		stop(g)
		g, _ = start("", true)
		if got := g.history.entries[relay].entityTimes; got.Changed == last.Changed || got.Changed != got.Updated || g.gpioEntities[relay].State != "off" {
			t.Fatal("changed while stopped", got)
		}
		g.gpio.lines = nil
		g.publishGPIO()
		stop(g)
		if _, ok := readHistoryFile(t, file)[relay]; ok {
			t.Fatal("removed GPIO persisted")
		}
	})
}

func TestEntityHistoryClockAndStartup(t *testing.T) {
	dir := t.TempDir()
	const id = "panel.test_temperature"
	v := entity{State: 12.5, Attributes: object{"unit": "C"}}
	now := time.Now()
	future := now.Add(15 * time.Minute).UTC().Format(time.RFC3339Nano)
	saved := historyRecord{historyFingerprint(v.State), historyFingerprint(v.Attributes), entityTimes{future, future}}
	file := filepath.Join(dir, "entity_history.json")
	if err := writeJSON(file, historyFile{1, map[string]historyRecord{id: saved}}); err != nil {
		t.Fatal(err)
	}
	g := &gateway{data: dir, local: map[string]entity{id: v}, config: settings{NativeEnabled: true}}
	g.startEntityHistory()
	defer g.stopEntityHistory()
	e := g.history.entries[id]
	if !e.awaitClock || e.Changed == future {
		t.Fatal("future time exposed", e)
	}
	// A persisted timestamp becomes usable once the RTC catches up.
	if g.history.entries[nativeConnectedEntity].confirmed {
		t.Fatal("client startup already confirmed")
	}
	corrected := now.Add(time.Hour).Round(0)
	g.maintainHistoryLocked(corrected)
	if e.awaitClock || e.entityTimes != saved.entityTimes {
		t.Fatal("saved time lost on clock sync", e)
	}
	if !g.history.entries[nativeConnectedEntity].confirmed {
		t.Fatal("startup grace not bounded")
	}
	// Model an NTP correction by supplying separate wall and elapsed
	// intervals. Existing absolute timestamps must not move.
	orig := g.history.entries[themeModeEntity]
	before := orig.changed
	orig.rebase(before.Add(time.Hour+time.Second), time.Second, time.Second)
	e.rebase(before.Add(time.Hour+time.Second), time.Second, time.Second)
	if !orig.changed.Equal(before.Add(time.Hour)) || e.changed.UTC().Format(time.RFC3339Nano) != future {
		t.Fatal("clock correction", orig.Changed, e.Changed)
	}
}

func TestEntityHistoryConcurrentPublish(t *testing.T) {
	g := &gateway{data: t.TempDir()}
	g.startEntityHistory()
	defer g.stopEntityHistory()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for j := range 250 {
				if i == 0 {
					g.mu.Lock()
					g.system = map[string]entity{cpuUsageEntity: {State: j}}
					g.publishLocalLocked(g.system)
					g.mu.Unlock()
				} else {
					d := streamData{delta: haDelta{reset: true}}
					s, _ := d.collect(g)
					e := s.States[cpuUsageEntity]
					if e.ID != "" && (e.Changed == "" || e.Updated != e.Changed) {
						t.Error("torn snapshot", e)
					}
				}
			}
		})
	}
	wg.Wait()
	if err := g.stopEntityHistory(); err != nil {
		t.Fatal(err)
	}
	records := readHistoryFile(t, filepath.Join(g.data, "entity_history.json"))
	if got := records[cpuUsageEntity]; got.State != historyFingerprint(249) || got.entityTimes != g.history.entries[cpuUsageEntity].entityTimes {
		t.Fatal("did not drain final sample", got)
	}
}
