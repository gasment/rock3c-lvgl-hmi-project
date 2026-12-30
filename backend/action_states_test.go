package main

import (
	"fmt"
	"testing"
	"time"
)

func TestActionTimerRemaining(t *testing.T) {
	g := testGateway(t)
	g.setHAStates("online", []haState{
		{EntityID: "timer.fan", entity: entity{State: "paused", Attributes: object{"remaining": "1:02:30"}}},
		{EntityID: "timer.ac", entity: entity{State: "active", Attributes: object{"finishes_at": time.Now().Add(90 * time.Second).Format(time.RFC3339Nano)}}},
		{EntityID: "timer.light", entity: entity{State: "idle"}},
	})
	p := flowProgram(t, `- set_css_variable:
    variable: --pause
    value: '[[[ return helpers.timerRemaining(entity); ]]]'
- set_css_variable:
    variable: --running
    value: '[[[ return helpers.timerRemaining("timer.ac"); ]]]'
- if:
    condition: '[[[ return helpers.timerRemaining(states["timer.fan"]) === "01:03"; ]]]'
    then:
      - set_css_variable:
          variable: --idle
          value: '[[[ return helpers.timerRemaining(variables.timer); ]]]'
      - set_css_variable:
          variable: --missing
          value: '[[[ return helpers.timerRemaining("timer.missing", "offline"); ]]]'`)
	p.Entity = "timer.fan"
	p.Variables = object{"timer": "timer.light"}
	if err := actionTestRun(t, g, p); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"--pause": "01:03", "--running": "00:02", "--idle": "00:00", "--missing": "offline"} {
		if got := g.automationValues[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestActionSnapshotLazyAndIsolated(t *testing.T) {
	g := testGateway(t)
	attrs := object{"levels": []any{float64(3), float64(5)}}
	g.mu.Lock()
	g.remote = map[string]entity{"light.test": {State: "on", Attributes: attrs}}
	for i := 0; i < 2057; i++ {
		// An unused entity must never cross the VM boundary.
		g.remote[fmt.Sprintf("sensor.test%d", i)] = entity{State: "off", Attributes: object{"bad": func() {}}}
	}
	g.mu.Unlock()
	p := automationProgram{automationRule: automationRule{Scope: "device", Entity: "light.test"}}
	steps := []object{
		{"action": "javascript", "code": `[[[
   const id = entity.entity_id;
   if (entity !== states[id] || !entity.available || entity.state !== "on") throw Error("alias");
   if (helpers.timeAgo(entity.last_changed) !== "刚刚" || helpers.timeAgo(null,"无") !== "无") throw Error("timeAgo");
   if (!helpers.isLegal(id, string) || helpers.isLegal(id, float) || helpers.isLegal("missing", int)) throw Error("legal");
   const path = id + ".attributes.levels.0";
   if (helpers.state(id+".state") !== "on" || !helpers.isLegal(path, int, 3, 3) || helpers.state(path) !== 3) throw Error("path");
   if (states.missing !== undefined || !("sensor.test1000" in states)) throw Error("lookup");
   entity.attributes.levels[0]=42;
   if (states[id].attributes.levels[0] !== 42) throw Error("cache");
   delete states[id];
   if (helpers.state(path, -1) !== -1 || helpers.isLegal(path, float)) throw Error("deleted path");
   if (helpers.isLegal(id, string)) throw Error("deleted");
   states.extra={state:"local"};
   if (states[id] !== undefined || states.extra.state !== "local") throw Error("local");
  ]]]`},
		{"action": "set_css_variable", "variable": "--check", "value": `[[[
   if (states.extra || !Object.keys(states).includes("sensor.test1000")) throw Error("keys");
   if (!helpers.isLegal(entity.entity_id, string)) throw Error("stale snapshot");
   return helpers.state(entity.entity_id+".attributes.levels.0");
  ]]]`},
	}
	if err := compileActionList(&p, steps); err != nil {
		t.Fatal(err)
	}
	if err := actionTestRun(t, g, p); err != nil {
		t.Fatal(err)
	}
	if g.automationValues["--check"] != "3" || attrs["levels"].([]any)[0] != float64(3) {
		t.Fatal("action mutated gateway snapshot")
	}
}
