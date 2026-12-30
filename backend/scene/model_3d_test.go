package scene

import (
	"errors"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
)

func TestModel3DInstanceBudget(t *testing.T) {
	model := &ModelAsset{Bytes: MaxModelBytes / 2, Vertices: MaxModelVertices / 2}
	assets := map[string]Asset{"room": {Kind: "model_3d", Model: model, Hash: "fixture"}}
	n := Node{Type: "model_3d", Attrs: map[string]string{"data-widget": "model_3d"}, Options: make([]int32, 27), Model3D: &ModelSpec{Src: "room"}}
	a, b := n, n
	a.ID, b.ID = "a", "b"
	run := func(label string) {
		t.Helper()
		both, err := CompileDraft([]Node{a, b}, binding.Document{}, nil, assets)
		var stats Stats
		for _, part := range []Node{a, b} {
			p, e := CompileDraft([]Node{part}, binding.Document{}, nil, assets)
			if e != nil {
				t.Fatal(e)
			}
			stats.Add(p.Stats)
		}
		if label == "" {
			if err != nil || stats.Check() != nil || stats.Bytes != len(both.Blob) {
				t.Fatal(err, stats)
			}
			if count, size, vertices := stats.ModelUsage(); count != 2 || size != MaxModelBytes || vertices != MaxModelVertices {
				t.Fatal(count, size, vertices)
			}
			return
		}
		for _, e := range []error{err, stats.Check()} {
			var c *CapacityError
			if !errors.As(e, &c) || !strings.Contains(e.Error(), label) {
				t.Fatal("expected", label, "got", e)
			}
		}
	}
	run("")
	model.Vertices++
	run("三维模型顶点数")
	model.Vertices--
	model.Bytes++
	run("三维模型字节数")
}
