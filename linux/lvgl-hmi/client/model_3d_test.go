package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestModel3DPipe(t *testing.T) {
	path := os.Getenv("HMI_MODEL3D_FRAMES")
	if path == "" {
		t.Skip("set HMI_MODEL3D_FRAMES after running TestModel3DDynamic")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var frames []frame
	if err = json.Unmarshal(data, &frames); err != nil || len(frames) != 3 || frames[0].Scene == nil {
		t.Fatal("invalid model fixture", err)
	}
	var stream bytes.Buffer
	pipe := nativePipe{page: frames[0].Scene.Page}
	for _, f := range frames {
		b, err := pipe.encode(f)
		if err != nil {
			t.Fatal(err)
		}
		stream.Write(b)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(path), "scene.bin"), stream.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
