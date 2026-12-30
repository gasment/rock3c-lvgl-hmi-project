package binding

import (
	"slices"
	"strings"
	"testing"
)

func TestCollectionRows(t *testing.T) {
	type obj map[string]any
	data := obj{"设备10": 1, "设备2": 2, "设备02": 3, "设备1": 4, "设备123456789123456789012345": 5}
	src := Snapshot{States: map[string]Entity{"id": {State: data, Attributes: obj{"data": obj{"items": data}}}}}.WithCollections()
	for _, p := range []string{"entity.state", "entity.attributes.data.items"} {
		c := src.Collection("id", p)
		if c != src.Collection("id", p) || !slices.Equal(c.keys, []string{"设备1", "设备2", "设备02", "设备10", "设备123456789123456789012345"}) {
			t.Fatal(c)
		}
		for i, k := range c.keys {
			key, item, ok := c.Row(i)
			if !ok || key != k || item != data[k] {
				t.Fatal(key, item)
			}
		}
		for _, i := range []int{-1, len(data)} {
			if _, _, ok := c.Row(i); ok {
				t.Fatal("invalid index")
			}
		}
	}
}

func TestCollectionTemplateScope(t *testing.T) {
	for _, a := range []struct {
		raw any
		key string
	}{
		{map[string]any{"__proto__": map[string]any{"n": 3}}, "__proto__"},
		{map[string]any{"设备-1": map[string]any{"n": 3}}, "设备-1"},
		{[]any{map[string]any{"n": 3}}, "0"},
	} {
		x := js("return [key,index,item.n,Object.isFrozen(item)].join('/');")
		x.Row = &RowBinding{Path: "entity.attributes.d.rows", Index: 0, Empty: " "}
		x.Entity = "id"
		y := x
		y.Source = "[[[ return String(list[key]===item && entity.attributes.d.rows===list && Object.isFrozen(list)); ]]]"
		z := x
		z.Source = "[[[ const key='local'; return key+item.n; ]]]"
		eng := must(t, document(x, y, z))
		s := Snapshot{States: map[string]Entity{"id": {Attributes: map[string]any{"d": map[string]any{"rows": a.raw}}}}}
		for i, r := range eng.Evaluate(s, "*") {
			if r.Error != "" || r.Value != []string{a.key + "/0/3/true", "true", "local3"}[i] {
				t.Fatalf("%s %+v", a.key, r)
			}
		}
		if len(eng.Evaluate(s, "other")) != 0 {
			t.Fatal("unrelated invalidation")
		}
		for _, r := range eng.Evaluate(Snapshot{}, "id") {
			if r.Error != "" || r.Value != " " || !slices.Contains(r.Dependencies, "id") {
				t.Fatal(r)
			}
		}
	}
}

func TestCollectionRowEncoding(t *testing.T) {
	first := &countedDays{data: `{"n":2}`}
	second := &countedDays{data: `{"n":3}`}
	x := js("return String(item.n);")
	x.Row = &RowBinding{Path: "entity.state", Index: 0, Empty: " "}
	x.Entity = "id"
	e := must(t, document(x, x, x))
	s := Snapshot{States: map[string]Entity{"id": {State: map[string]any{"a": first, "b": second}}}}
	for _, r := range e.Evaluate(s) {
		if r.Error != "" || r.Value != "2" {
			t.Fatal(r)
		}
	}
	if first.calls.Load() != 1 || second.calls.Load() != 0 {
		t.Fatal("repeated row or full list encoding")
	}
	for _, bad := range []string{"entity.state.x", "entity.attributes.x;return 1", "entity.attributes.x-y", "entity.attributes." + strings.Repeat("a.", 3)} {
		if ValidCollectionPath(bad) {
			t.Fatal(bad)
		}
	}
}
