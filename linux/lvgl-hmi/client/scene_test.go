package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
	"testing"
)

func TestNativePipe(t *testing.T) {
	pipe := nativePipe{page: "home"}
	f := frame{Op: "snapshot", Scene: &scene.Program{Page: "home", Blob: []byte("SCN1test"), IDs: []uint32{6}}, Routes: map[uint32]binding.Anchor{6: {}}, Values: map[uint32]any{6: float64(-20)}}
	b, e := pipe.encode(f)
	if e != nil || len(b) != 40 {
		t.Fatal(e, len(b))
	}
	b, e = pipe.encode(f)
	if e != nil || len(b) != 32 {
		t.Fatal("repeated header")
	}
	f.RefreshBackdrop = true
	b, e = pipe.encode(f)
	if e != nil || binary.LittleEndian.Uint32(b) != 0x80000001 {
		t.Fatal(e, b)
	}
	f.ListRevision = 37
	b, e = pipe.encode(f)
	if e != nil || len(b) != 36 || binary.LittleEndian.Uint32(b) != 0xc0000001 || binary.LittleEndian.Uint32(b[20:]) != 37 {
		t.Fatal(e, b)
	}
	f.Values = map[uint32]any{50: true}
	if _, e = pipe.encode(f); e == nil {
		t.Fatal("unknown route")
	}
}
func TestWidgetsPipe(t *testing.T) {
	dir := os.Getenv("HMI_SCENE_OUTPUT")
	if dir == "" {
		t.Skip("native integration")
	}
	b, e := os.ReadFile(filepath.Join(dir, "widgets.json"))
	if e != nil {
		t.Fatal(e)
	}
	var frames []frame
	if e = json.Unmarshal(b, &frames); e != nil {
		t.Fatal(e)
	}
	pipe := nativePipe{page: "home"}
	var out bytes.Buffer
	for _, f := range frames {
		b, e := pipe.encode(f)
		if e != nil {
			t.Fatal(e)
		}
		out.Write(b)
	}
	if e = os.WriteFile(filepath.Join(dir, "widgets.bin"), out.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
}
