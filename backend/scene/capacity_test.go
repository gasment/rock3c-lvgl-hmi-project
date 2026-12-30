package scene

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
)

func TestRouteCapacity(t *testing.T) {
	for _, test := range []struct {
		mode, label string
		limit       int
	}{{"entity", "动态路由", MaxDynamicRoutes}, {"static", "静态路由", MaxStaticRoutes}} {
		t.Run(test.mode, func(t *testing.T) {
			line := Node{ID: "line", Attrs: map[string]string{"data-widget": "line"}, Options: make([]int32, 27)}
			line.Options[0] = int32(test.limit/2+1) << 16
			defs := make([]binding.Definition, test.limit+1)
			for i := range defs {
				defs[i] = binding.Definition{ID: uint32(i + 1), Target: binding.Anchor{Page: "root", Widget: "line", Property: fmt.Sprintf("point%d_%c", i/2, 'x'+i%2)}, Source: binding.Source{Mode: test.mode, Type: "int", Value: 0}}
			}
			for _, n := range []int{4096, 4097, test.limit, test.limit + 1} {
				p, err := CompileDraft([]Node{line}, binding.Document{Bindings: defs[:n]}, nil, nil)
				if n > test.limit {
					var capacity *CapacityError
					if !errors.As(err, &capacity) || !strings.Contains(err.Error(), fmt.Sprintf("%s %d / %d", test.label, n, test.limit)) || capacity.Stats.Dynamic+capacity.Stats.Static != n {
						t.Fatalf("wrong overflow %v", err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if s := p.Stats; s.Dynamic != len(p.IDs) || s.Bytes != len(p.Blob) || s.Dynamic+s.Static != n || s.Widgets["line"] != (RouteCounts{s.Dynamic, s.Static}) {
					t.Fatal(s)
				}
			}
		})
	}
}

func TestSceneByteCapacity(t *testing.T) {
	nodes := make([]Node, MaxSceneBytes/4096)
	for i := range nodes {
		nodes[i] = Node{ID: fmt.Sprint("label", i), Tag: "span", Text: strings.Repeat("A", 4096), Options: make([]int32, 27)}
	}
	_, err := CompileDraft(nodes, binding.Document{}, nil, nil)
	var overflow *CapacityError
	if !errors.As(err, &overflow) || overflow.Stats.Bytes <= MaxSceneBytes || !strings.Contains(err.Error(), "字节数") {
		t.Fatal(err)
	}
}

func TestDraftCapacityComposition(t *testing.T) {
	n := []Node{
		{ID: "a", Tag: "div", Options: make([]int32, 27)},
		{ID: "b", Tag: "span", Options: make([]int32, 27), Attrs: map[string]string{"data-gesture": "allow"}},
		{ID: "m", Options: make([]int32, 27), Attrs: map[string]string{"data-widget": "buttonmatrix"}, ButtonMatrix: &ButtonMatrix{Rows: []int{1}, Keys: []ButtonMatrixKey{{ID: "k", Width: 1, Text: "K", Controlled: ButtonMatrixControlledText}}}},
	}
	d := []binding.Definition{
		{ID: 1, Target: binding.Anchor{Page: "root", Widget: "a", Property: "x"}, Source: binding.Source{Mode: "static", Type: "int", Value: 5}},
		{ID: 2, Target: binding.Anchor{Page: "root", Widget: "b", Property: "text"}, Source: binding.Source{Mode: "entity", Type: "string"}},
		{ID: 3, Target: binding.Anchor{Page: "root", Widget: "m", Item: "k", Property: "text"}, Source: binding.Source{Mode: "entity", Type: "string"}},
	}
	compile := func(nodes []Node, defs []binding.Definition) *Stats {
		t.Helper()
		p, err := CompileDraft(nodes, binding.Document{Bindings: defs}, nil, map[string]Asset{"font": {Kind: "font", Hash: "sample"}})
		if err != nil {
			t.Fatal(err)
		}
		return p.Stats
	}
	all := compile(n, d)
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
		var total Stats
		for _, i := range order {
			total.Add(compile(n[i:i+1], d[i:i+1]))
		}
		if !reflect.DeepEqual(&total, all) || total.Widgets["m"].Dynamic != 1 || total.Dynamic != 2 || total.Static != 1 {
			t.Fatalf("partial %+v != full %+v", total, all)
		}
	}
}
