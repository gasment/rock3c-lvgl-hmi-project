package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"testing"
	"testing/synctest"
	"time"
)

func TestTimeAgoClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c secondClock
		defer c.stop()
		now := time.Now()
		minute := now.Truncate(time.Minute).Add(time.Minute)
		c.schedule(false, nil, minute)
		timer := c.timer
		c.schedule(true, now.Unix(), minute)
		if got := <-c.tick; !got.Equal(now.Add(time.Second)) {
			t.Fatal(got)
		}
		c.tick = nil
		c.schedule(false, nil, minute)
		if got := <-c.tick; !got.Equal(minute) || c.timer != timer {
			t.Fatal(got)
		}
		c.tick = nil
		c.schedule(false, nil, minute.Add(time.Minute))
		c.schedule(false, nil, time.Time{})
		if c.tick != nil {
			t.Fatal("unused clock is active")
		}
	})
}

func TestTimeAgoLocalStream(t *testing.T) {
	g, _ := resourceTestGateway(t)
	const id = "panel.relay_test"
	g.mu.Lock()
	if g.system == nil {
		g.system = map[string]entity{}
	}
	g.system[id] = entity{State: "on", Attributes: object{"level": 1}}
	g.mu.Unlock()
	d := streamData{delta: haDelta{reset: true}}
	s, _ := d.collect(g)
	before := s.States[id]
	if _, err := time.Parse(time.RFC3339Nano, before.Changed); err != nil {
		t.Fatal(before, err)
	}
	doc := binding.Document{Version: binding.Version, Bindings: []binding.Definition{
		{ID: 1, Target: binding.Anchor{Page: "root", Widget: "age", Property: "text"}, Source: binding.Source{Entity: id, Mode: "template", Type: "string", Source: `[[[return entity.state+" · "+helpers.timeAgo(entity.last_changed);]]]`}},
	}}
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := streamPlan{engine: e, values: map[uint32]any{}, errors: map[uint32]string{}}
	if f := p.frame(s, nil); f.Values[1] != "on · 刚刚" {
		t.Fatal(f)
	}
	var c secondClock
	defer c.stop()
	c.bindings(e, s, false)
	if c.tick == nil || !c.due.Equal(e.NextMinute()) || e.Observes(panelDateTimeEntity) {
		t.Fatal(c.due)
	}
	g.mu.Lock()
	g.system[id] = entity{State: "on", Attributes: object{"level": 2}}
	g.mu.Unlock()
	s, changes := d.collect(g)
	if v := s.States[id]; v.Changed != before.Changed || v.Updated == before.Updated {
		t.Fatal(v, before)
	}
	if f := p.frame(s, changes); f != nil {
		t.Fatal("unchanged label resent", f)
	}
	g.mu.Lock()
	g.system[id] = entity{State: "off"}
	g.mu.Unlock()
	s, changes = d.collect(g)
	if f := p.frame(s, changes); s.States[id].Changed == before.Changed || f == nil || f.Values[1] != "off · 刚刚" {
		t.Fatal(f, s.States[id])
	}
}

func TestPanelDateTime(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	at := time.Date(2023, 12, 31, 23, 59, 59, 123, zone)
	for i, want := range []object{
		{"year": 2023, "month": 12, "day": 31, "hour": 23, "minute": 59, "second": 59, "weekday": 7},
		{"year": 2024, "month": 1, "day": 1, "hour": 0, "minute": 0, "second": 0, "weekday": 1},
	} {
		now := at.Add(time.Duration(i) * time.Second)
		v := panelDateTime(now)
		if v.State != now.UTC().Unix() {
			t.Fatal(v)
		}
		for k, n := range want {
			if v.Attributes[k] != n {
				t.Fatal(v, k, n)
			}
		}
	}
	g, _ := resourceTestGateway(t)
	entries := map[string]entity{}
	g.addPanelEntitiesLocked(entries, panelDateTimeEntity)
	if len(entries) != 1 || entries[panelDateTimeEntity].State == nil {
		t.Fatal(entries)
	}
	d := streamData{delta: haDelta{reset: true}}
	s, _ := d.collect(g)
	if !s.States[panelDateTimeEntity].Available {
		t.Fatal(s.States[panelDateTimeEntity])
	}
	engine, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: []binding.Definition{
		{ID: 1, Target: binding.Anchor{Page: "root", Widget: "clock", Property: "text"}, Source: binding.Source{Mode: "template", Type: "string", Source: `[[[ if(states["timer.test"]?.state !== "active")return "--"; return String(Math.max(0,Math.ceil(Date.parse(states["timer.test"].attributes.finishes_at)/1000)-states["panel.datetime"].state)); ]]]`}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := engine.Evaluate(s); a[0].Value != "--" || engine.Observes(panelDateTimeEntity) {
		t.Fatal(a)
	}
	sec := s.States[panelDateTimeEntity].State.(int64)
	s.States["timer.test"] = binding.Entity{ID: "timer.test", Available: true, State: "active", Attributes: object{"finishes_at": time.Unix(sec+10, 0).UTC().Format(time.RFC3339)}}
	if a := engine.Evaluate(s, "timer.test"); len(a) != 1 || a[0].Value != "10" || !engine.Observes(panelDateTimeEntity) {
		t.Fatal(a)
	}
	var c secondClock
	defer c.stop()
	c.arm(true, sec)
	select {
	case <-c.tick:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("clock")
	}
	s, changes := d.collect(g)
	if a := engine.Evaluate(s, changes...); len(a) != 1 || a[0].Value != "9" {
		t.Fatal(a, changes)
	}
	delete(s.States, "timer.test")
	engine.Evaluate(s, "timer.test")
	c.arm(engine.Observes(panelDateTimeEntity), sec+1)
	if c.tick != nil {
		t.Fatal("inactive timer still subscribes")
	}
}

func TestLoopScene(t *testing.T) {
	g, _ := resourceTestGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, CSS: ":root{--ac-fill:#00ff00}", Children: []editor.Element{
		{UID: "a", ID: "a", Type: "button", YAML: `x: 0
y: 0
width: 120
height: 80
text: Hello
checkable: true
checked: true
styles:
  container:
    default: {background: red, transition: background 200ms linear}
    checked: {background: var(--ac-fill), animation: breathe 2s ease-in-out infinite}
    pressed: {animation: none}`},
		{UID: "b", ID: "b", Type: "blank", YAML: `x: 160
y: 0
width: 120
height: 80
style: {background: '#ff000080', animation: pulse 2s linear infinite}`},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	var blob bytes.Buffer
	blob.Write(p.Scene.Blob)
	for _, color := range []string{"#00ff00", "#0000ff"} {
		snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
		snap.CSS["--ac-fill"] = color
		if f := plan.frame(snap, []string{"css:--ac-fill"}); f == nil || len(f.Errors) != 0 {
			t.Fatal(f)
		}
		for idx, id := range p.Scene.IDs {
			var n uint32
			switch v := plan.values[id].(type) {
			case int32:
				n = uint32(v)
			case uint32:
				n = v
			default:
				t.Fatalf("%s unexpected value %T", plan.routes[id].Property, v)
			}
			if err := binary.Write(&blob, binary.LittleEndian, []uint32{uint32(idx), 0, n}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if path := os.Getenv("LOOP_SCENE"); path != "" {
		if err := os.WriteFile(path, blob.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTimerCheckedLoop(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "button", `entity: timer.demo_ac
text: 定时
checkable: true
checked: '[[[ return entity?.state === "active"; ]]]'
styles:
  container:
    default:
      background: transparent
      transition: background 200ms ease-out
    checked:
      background: var(--ink)
      animation: breathe 2s ease-in-out infinite`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	const timer = "timer.demo_ac"
	s := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	for _, state := range []string{"idle", "active", "paused", "active", "idle"} {
		s.States[timer] = binding.Entity{ID: timer, Available: true, State: state}
		f := plan.frame(s, []string{timer})
		if f == nil || len(f.Errors) > 0 || len(f.Values) == 0 {
			t.Fatal(state, f)
		}
		var selected any
		for id, target := range plan.routes {
			if target.Property == "checked" {
				selected = f.Values[id]
			}
		}
		if selected != (state == "active") {
			t.Fatal(state, selected)
		}
	}
}
