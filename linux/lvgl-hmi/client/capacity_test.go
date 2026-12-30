package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestNativeRouteCapacity(t *testing.T) {
	const n = scene.MaxDynamicRoutes
	line := scene.Node{ID: "l", Attrs: map[string]string{"data-widget": "line"}, Options: make([]int32, 27)}
	line.Options[0] = n / 2 << 16
	defs := make([]binding.Definition, n)
	f := frame{Op: "snapshot", ListRevision: 17, RefreshBackdrop: true, Routes: map[uint32]binding.Anchor{}, Values: map[uint32]any{}}
	for i := range defs {
		id := uint32(70000 + 3*i)
		a := binding.Anchor{Widget: "l", Page: "root", Property: fmt.Sprintf("point%d_%c", i/2, 'x'+i%2)}
		defs[i] = binding.Definition{ID: id, Target: a, Source: binding.Source{Mode: "entity", Type: "int"}}
		f.Routes[id] = a
		f.Values[id] = float64(i + 1)
	}
	p, err := scene.CompileDraft([]scene.Node{line}, binding.Document{Bindings: defs}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.Scene = p
	pipe := nativePipe{page: "root"}
	snapshot, err := pipe.encode(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot) != len(p.Blob)+24+n*12 || binary.LittleEndian.Uint32(snapshot[len(p.Blob):]) != 0xc0000000|n {
		t.Fatal("truncated snapshot")
	}
	patch, err := pipe.encode(frame{Op: "patch", Values: map[uint32]any{p.IDs[n-1]: float64(-123)}})
	if err != nil || binary.LittleEndian.Uint32(patch[20:]) != n-1 {
		t.Fatalf("last slot: %v", err)
	}
	if path := os.Getenv("HMI_ROUTE_SCENE"); path != "" {
		bad := append([]byte(nil), p.Blob...)
		// SCN3: 8-byte header, 4 node words, two string lengths, kind,
		// 27 options, static and dynamic counts.
		offset := 8 + 16 + 8 + len("line") + 27*4 + 4
		if binary.LittleEndian.Uint32(bad[offset:]) != n {
			t.Fatal("unexpected SCN3 format")
		}
		binary.LittleEndian.PutUint32(bad[offset:], n+1)
		if err := os.WriteFile(path+".bad", bad, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(snapshot, patch...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p.IDs = append(p.IDs, 70001)
	f.Routes[70001] = binding.Anchor{}
	f.Values[70001] = true
	if _, err := pipe.encode(f); err == nil {
		t.Fatal("accepted excess route")
	}
	p.IDs = p.IDs[:n]
	delete(f.Values, 70001)
	last := p.IDs[n-1]
	delete(f.Routes, last)
	if _, err := pipe.encode(f); err == nil {
		t.Fatal("accepted missing route")
	}
	f.Routes[last] = defs[n-1].Target
	p.IDs[n-1] = p.IDs[0]
	if _, err := pipe.encode(f); err == nil {
		t.Fatal("accepted duplicate route")
	}
	if len(pipe.routes) != n {
		t.Fatal("bad snapshot corrupted route table")
	}
}

func TestNativeBatchTextBudget(t *testing.T) {
	p := nativePipe{page: "root", routes: map[uint32]uint32{}}
	f := frame{Op: "patch", Values: map[uint32]any{}}
	text := strings.Repeat("a", 4096)
	for id := uint32(0); id <= maxFrameBytes/4096; id++ {
		p.routes[id] = id
		f.Values[id] = text
	}
	if _, err := p.encode(f); err == nil {
		t.Fatal("accepted excessive text payload")
	}
}
