package binding

import (
	"slices"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestTimeAgoFormats(t *testing.T) {
	vm := goja.New()
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	format, _ := goja.AssertFunction(timeAgoHelper(vm, func() time.Time { return at }))
	for _, c := range []struct {
		value any
		want  string
	}{
		{"2026-12-26T08:00:01+08:00", "刚刚"},
		{"2026-12-25T23:59:00.000000001Z", "刚刚"},
		{"2026-12-26T07:59:00+08:00", "1m前"},
		{at.Unix() - 3599, "59m前"},
		{at.UnixMilli() - 3600000, "1h前"},
		{at.Unix() - 86399, "23h前"},
		{at.Unix() - 86400, "1d前"},
		{"2026-12-01T00:00:00Z", "25d前"},
		{nil, "--"}, {false, "--"}, {"unknown", "--"}, {"2026-02-30T01:00:00Z", "--"},
	} {
		got, err := format(goja.Undefined(), vm.ToValue(c.value))
		if err != nil || got.String() != c.want {
			t.Fatalf("%v: %v %v", c.value, got, err)
		}
	}
}

func TestTimeAgoSubscriptions(t *testing.T) {
	src := js(`return entity?.available ? helpers.timeAgo(entity.last_changed,"未知") : "离线";`)
	src.Entity = "panel.relay"
	d := document(src, js(`return computed.age;`), js(`return "other";`))
	c := Computed{ID: "age", Source: src}
	e := must(t, d, c)
	s := Snapshot{States: map[string]Entity{}}
	if a := e.Evaluate(s); len(a) != 3 || a[0].Value != "离线" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	set := func(stamp string) { s.States[src.Entity] = Entity{ID: src.Entity, Changed: stamp, Available: true} }
	set("invalid")
	if a := e.Evaluate(s, src.Entity); len(a) != 2 || a[0].Value != "未知" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	set(time.Now().Add(-90 * time.Second).Format(time.RFC3339Nano))
	if a := e.Evaluate(s, src.Entity); len(a) != 2 || a[0].Value != "1m前" || a[1].Value != "1m前" || !slices.Contains(a[0].Dependencies, minuteKey) || e.Observes("panel.datetime") || e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	// Simulate a minute rollover with no entity event. Only the dependent
	// template and the consumer of the changed computed result should run.
	set(time.Now().Add(-150 * time.Second).Format(time.RFC3339Nano))
	e.minute = e.minute.Add(-time.Minute)
	if a := e.Evaluate(s); len(a) != 2 || a[0].Value != "2m前" || a[1].Value != "2m前" {
		t.Fatal(a)
	}
	delete(s.States, src.Entity)
	if a := e.Evaluate(s, src.Entity); len(a) != 2 || a[0].Value != "离线" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
}

func TestTimeAgoDraft(t *testing.T) {
	var draft DraftEngine
	d := document(js(`return helpers.timeAgo(states.a?.last_changed);`))
	at := time.Now().Add(-90 * time.Second)
	snapshot := func() Snapshot {
		return Snapshot{States: map[string]Entity{"a": {Changed: at.Format(time.RFC3339Nano)}}}
	}
	if a, err := draft.Evaluate(d.Bindings, nil, snapshot()); err != nil || a[0].Value != "1m前" || draft.NextMinute().IsZero() {
		t.Fatal(a, err)
	}
	draft.engine.minute = draft.engine.minute.Add(-time.Minute)
	draft.engine.nodes[0].last = "stale"
	if a, err := draft.Evaluate(d.Bindings, nil, snapshot()); err != nil || a[0].Value != "1m前" {
		t.Fatal(a, err)
	}
	if _, err := draft.Evaluate(document(js(`return "static";`)).Bindings, nil, snapshot()); err != nil || !draft.NextMinute().IsZero() {
		t.Fatal(err)
	}
}
