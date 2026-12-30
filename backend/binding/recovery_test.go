package binding

import (
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/csslv"
)

// Advance only the retry queue, without sleeping or changing entity times.
func expireRetries(e *Engine) {
	for n, r := range e.retries {
		r.due = time.Now().Add(-time.Second)
		e.retries[n] = r
	}
}

func recoverySource() Source {
	x := js(`if(entity.state==="busy") for(;;){}; return entity.state;`)
	x.Entity = "sensor.a"
	x.Fallback = "--"
	return x
}
func recoverySnapshot(v any) Snapshot {
	return Snapshot{States: map[string]Entity{"sensor.a": {State: v}}}
}

func TestTimeoutRecoveryExhaustion(t *testing.T) {
	e := must(t, document(recoverySource()))
	if r := e.Evaluate(recoverySnapshot("old")); r[0].Value != "old" {
		t.Fatal(r)
	}
	busy := recoverySnapshot("busy")
	before := time.Now()
	r := e.Evaluate(busy, "*")
	for i, delay := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second} {
		due := e.NextRetry()
		if due.Before(before.Add(delay)) || due.After(time.Now().Add(delay)) || len(r) != 1 || r[0].Value != "old" || r[0].Error != errTemplateTimeout.Error() {
			t.Fatalf("attempt %d due %v result %+v", i, due, r)
		}
		if early := e.Evaluate(busy, "unrelated"); len(early) != 0 || !e.NextRetry().Equal(due) {
			t.Fatal(early)
		}
		expireRetries(e)
		before = time.Now()
		r = e.Evaluate(busy)
	}
	if r[0].Value != "--" || r[0].Error == "" || !e.NextRefresh().IsZero() || len(e.Evaluate(busy)) != 0 {
		t.Fatal(r)
	}
	if got := e.Evaluate(recoverySnapshot("new"), "sensor.a"); len(got) != 1 || got[0].Value != "new" || got[0].Error != "" {
		t.Fatal(got)
	}
}

func TestTimeoutRecoveryComputed(t *testing.T) {
	e := must(t, document(js("return computed.val;"), js("return 'other';")), Computed{"val", recoverySource()})
	if r := e.Evaluate(recoverySnapshot("one")); r[0].Value != "one" {
		t.Fatal(r)
	}
	if r := e.Evaluate(recoverySnapshot("busy"), "sensor.a"); len(r) != 0 || e.ComputedErrors()["val"] == "" || e.NextRetry().IsZero() {
		t.Fatal(r)
	}
	expireRetries(e)
	if r := e.Evaluate(recoverySnapshot("two")); len(r) != 1 || r[0].Value != "two" || len(e.ComputedErrors()) != 0 || !e.NextRetry().IsZero() {
		t.Fatal(r)
	}
}

func TestTimeoutRecoverySuperseded(t *testing.T) {
	e := must(t, document(recoverySource()))
	e.Evaluate(recoverySnapshot("busy"))
	if e.NextRetry().IsZero() {
		t.Fatal("missing retry")
	}
	if r := e.Evaluate(recoverySnapshot("new"), "sensor.a"); r[0].Value != "new" || !e.NextRetry().IsZero() {
		t.Fatal(r)
	}
	e.Evaluate(recoverySnapshot("busy"), "sensor.a")
	if r := e.Evaluate(recoverySnapshot(map[string]any{}), "sensor.a"); r[0].Value != "--" || r[0].Error == "" || !e.NextRetry().IsZero() {
		t.Fatal(r)
	}
	e = must(t, document(js("throw Error('bad');"), js("return {};")))
	if r := e.Evaluate(Snapshot{}); r[0].Error == "" || r[1].Error == "" || !e.NextRetry().IsZero() {
		t.Fatal(r)
	}
}

func TestTimeoutRecoverySelector(t *testing.T) {
	x := recoverySource()
	x.Entity = `[[[if(cssVar("--room")==="busy") for(;;){};return cssVar("--room");]]]`
	e := must(t, document(x))
	s := recoverySnapshot("one")
	s.CSS = map[string]string{"--room": "sensor.a"}
	s.States["sensor.b"] = Entity{State: "busy"}
	e.Evaluate(s)
	s.CSS["--room"] = "sensor.b"
	if r := e.Evaluate(s, "css:--room"); r[0].Value != "--" || e.NextRetry().IsZero() {
		t.Fatal(r)
	}
	s.CSS["--room"] = "busy"
	if r := e.Evaluate(s, "css:--room"); r[0].Value != "--" || len(e.retries) != 1 || e.SelectedEntity("0", x.Entity) != "" {
		t.Fatal(r)
	}
	s.CSS["--room"] = "sensor.a"
	expireRetries(e)
	if r := e.Evaluate(s); len(r) != 1 || r[0].Value != "one" || !e.NextRetry().IsZero() || e.SelectedEntity("0", x.Entity) != "sensor.a" {
		t.Fatal(r)
	}
}

func TestTimeoutRecoveryDraft(t *testing.T) {
	var d DraftEngine
	defs := document(recoverySource(), js("return 'A';")).Bindings
	if _, err := d.Evaluate(defs, nil, recoverySnapshot("ready")); err != nil {
		t.Fatal(err)
	}
	s := recoverySnapshot("busy")
	r, err := d.Evaluate(defs, nil, s)
	due := d.NextRefresh()
	if err != nil || r[0].Value != "ready" || due.IsZero() {
		t.Fatal(r, err)
	}
	defs = document(recoverySource(), js("return 'B';")).Bindings
	if r, err = d.Evaluate(defs, nil, s); err != nil || r[1].Value != "B" || !due.Equal(d.NextRefresh()) {
		t.Fatal(r, err)
	}
	expireRetries(d.engine)
	// Keep the snapshot identical and simulate recovery without an update.
	s.States["sensor.a"] = Entity{State: "done"}
	if r, err = d.Evaluate(defs, nil, s); err != nil || r[0].Value != "done" || !d.NextRefresh().IsZero() {
		t.Fatal(r, err)
	}
}

func TestTimeoutRecoveryBatch(t *testing.T) {
	e := &Engine{}
	var nodes []*node
	for range 9 {
		style := new(csslv.Dynamic)
		for range 3 {
			n := &node{}
			n.expr.Style = style
			e.recordTimeout(n, errTemplateTimeout)
			nodes = append(nodes, n)
		}
	}
	e.armRetries()
	for _, size := range []int{12, 12, 3} {
		expireRetries(e)
		dirty := map[*node]bool{}
		e.collectRetries(time.Now(), false, dirty)
		if len(dirty) != size {
			t.Fatal(len(dirty))
		}
		for i := 0; i < len(nodes); i += 3 {
			if dirty[nodes[i]] != dirty[nodes[i+1]] || dirty[nodes[i]] != dirty[nodes[i+2]] {
				t.Fatal("split projections")
			}
		}
		for n := range dirty {
			e.recordTimeout(n, nil)
		}
	}
	if !e.NextRetry().IsZero() {
		t.Fatal("pending")
	}
}
