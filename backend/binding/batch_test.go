package binding

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/dop251/goja"
)

type countedDays struct {
	calls atomic.Int32
	data  string
}

func (d *countedDays) MarshalJSON() ([]byte, error) {
	d.calls.Add(1)
	return []byte(d.data), nil
}

func TestBatchAttributeIsolation(t *testing.T) {
	days := &countedDays{data: `[{"kwh":12}]`}
	other := &countedDays{data: `[{"kwh":7}]`}
	s := Snapshot{States: map[string]Entity{
		"curr": {Attributes: map[string]any{"days": days}},
		"prev": {Attributes: map[string]any{"days": other}},
	}}
	x := js(`const a=entity.attributes.days;
	if (!Object.isFrozen(a) || (a.length && !Object.isFrozen(a[0]))) throw Error();
	return String(a[0]?.kwh ?? "");`)
	x.Entity = "curr"
	y := js(`return [computed.daily,states.curr.attributes.days[0]?.kwh,states.prev.attributes.days[0].kwh].join("/");`)
	e := must(t, document(x, y, x), Computed{"daily", x})
	for i, tc := range []struct{ data, val string }{{days.data, "12"}, {`[]`, ""}, {`[{"kwh":15}]`, "15"}} {
		days.data = tc.data
		results := e.Evaluate(s, "curr")
		if len(results) != 3 || len(e.ComputedErrors()) != 0 {
			t.Fatal(results, e.ComputedErrors())
		}
		for _, r := range results {
			want := tc.val
			if r.ID == 2 {
				want = tc.val + "/" + tc.val + "/7"
			}
			if r.Error != "" || r.Value != want {
				t.Fatalf("batch %d, want %q, got %+v", i, want, r)
			}
		}
		if days.calls.Load() != int32(i+1) || other.calls.Load() != int32(i+1) {
			t.Fatal("expected one encoding per attribute per batch")
		}
	}
}

func TestTemplateInterruptRecovery(t *testing.T) {
	x := js(`try {return String(entity.attributes.days[0]);} catch(e){return "masked";}`)
	x.Entity = "curr"
	s := Snapshot{States: map[string]Entity{"curr": {Attributes: map[string]any{"days": []int{1}}}}}
	e := must(t, document(x))
	if r := e.Evaluate(s); r[0].Value != "1" {
		t.Fatal(r)
	}
	expr := e.nodes[0].expr
	// Simulate interruption inside JSON conversion without timing a busy loop.
	interrupt := func(goja.Value, ...goja.Value) (goja.Value, error) { return nil, &goja.InterruptedError{} }
	expr.realm.decode = interrupt
	s.States["curr"].Attributes["days"] = []int{2}
	if r := e.Evaluate(s, "curr"); len(r) != 1 || r[0].Error != "" || r[0].Value != "2" {
		t.Fatal(r)
	}
	inputs := &batchInputs{Snapshot: s}
	inputs.retries.Store(4)
	expr.realm.decode = interrupt
	if v, err := expr.run(inputs, nil, deps{}, false); v != nil || !errors.Is(err, errTemplateTimeout) {
		t.Fatal(v, err)
	}
}

func TestTemplateErrorNoRetry(t *testing.T) {
	e := must(t, document(js(`throw Error("invalid");`)))
	inputs := &batchInputs{}
	if _, err := e.nodes[0].expr.run(inputs, nil, deps{}, false); err == nil || errors.Is(err, errTemplateTimeout) || inputs.retries.Load() != 0 {
		t.Fatal(err)
	}
}
