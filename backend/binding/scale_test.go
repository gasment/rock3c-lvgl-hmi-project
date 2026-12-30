package binding

import (
	"fmt"
	"testing"
)

// Each entity feeds one direct binding and one additional output. Exactly
// 2,000 of the additional outputs use JS. This checks fan-out, not frame time.
func TestLargeSnapshot(t *testing.T) {
	if testing.Short() {
		t.Skip("large snapshot")
	}
	s := Snapshot{States: make(map[string]Entity, 5000)}
	sources := make([]Source, 0, 10000)
	for i := 0; i < 5000; i++ {
		id := fmt.Sprintf("sensor.test_%d", i)
		s.States[id] = Entity{State: i, Available: true}
		sources = append(sources, Source{Mode: "entity", Entity: id, Type: "int"})
		if i < 2000 {
			x := js("return String(entity.state);")
			x.Entity = id
			sources = append(sources, x)
		} else {
			sources = append(sources, Source{Mode: "entity", Entity: id, Path: "entity.available", Type: "bool"})
		}
	}
	e := must(t, document(sources...))
	initial := e.Evaluate(s)
	if len(initial) != 10000 {
		t.Fatal(len(initial))
	}
	for _, r := range initial {
		if r.Error != "" {
			t.Fatalf("%+v", r)
		}
	}
	const id = "sensor.test_47"
	s.States[id] = Entity{State: 9001, Available: true}
	delta := e.Evaluate(s, id, id)
	if len(delta) != 2 || delta[0].ID != 95 || delta[0].Value != int32(9001) || delta[1].ID != 96 || delta[1].Value != "9001" {
		t.Fatalf("unexpected delta size %d", len(delta))
	}
	if got := e.Evaluate(s, "sensor.unrelated"); len(got) != 0 {
		t.Fatal(len(got))
	}
}
