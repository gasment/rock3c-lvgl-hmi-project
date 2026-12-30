package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

// Rebuild the native scene exactly as openGateway does, without access to
// original files. Older layout.json files omitted all three SVG timing fields.
func checkMovieRestore(t *testing.T, g *gateway, saved project) *scene.Program {
	t.Helper()
	var restored *scene.Program
	for _, legacy := range []bool{true, false} {
		data, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		var p project
		if err = json.Unmarshal(data, &p); err != nil {
			t.Fatal(err)
		}
		for id, a := range p.Scene.Resources {
			if legacy {
				a.Frames, a.Layers, a.AlphaBytes = 0, 0, 0
				p.Scene.Resources[id] = a
			} else if want := saved.Scene.Resources[id]; a.Frames != want.Frames || a.Layers != want.Layers || a.AlphaBytes != want.AlphaBytes {
				t.Fatalf("lost animation metadata in saved %s: %+v", id, a)
			}
		}
		p.Scene.Blob = nil
		other := &gateway{data: g.data, project: p}
		if err := other.compileStyles(&other.project); err != nil {
			t.Fatal(err)
		}
		restored = other.project.Scene
		if !bytes.Equal(restored.Blob, saved.Scene.Blob) {
			t.Fatalf("native scene changed at restart legacy=%v, got %+v, want %+v", legacy, restored.Resources, saved.Scene.Resources)
		}
	}
	return restored
}

func TestMovieRestore(t *testing.T) {
	g := testGateway(t)
	if err := os.MkdirAll(g.resourceDir(), 0700); err != nil {
		t.Fatal(err)
	}
	resources := map[string]scene.Asset{}
	for i, tc := range []struct {
		id                    string
		frames, layers, alpha int
	}{
		{"fan", 120, 1, 0}, {"fade", 9, 1, 12}, {"multi", 120, 3, 360}, {"still", 0, 0, 0},
	} {
		hash := fmt.Sprintf("%064x", i+1)
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, [8]uint32{vectorMagic, 65, 65, uint32(tc.frames), uint32(tc.layers), 0, uint32(tc.alpha)})
		b.Write(make([]byte, tc.frames*(4+24*tc.layers)+tc.alpha+64))
		if err := os.WriteFile(filepath.Join(g.resourceDir(), hash), b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		a := scene.Asset{Hash: hash, Kind: "image"}
		if err := imageInfo(filepath.Join(g.resourceDir(), hash), &a, int64(b.Len())); err != nil {
			t.Fatal(err)
		}
		resources[tc.id] = a
	}
	resources["blue"] = scene.Asset{Hash: strings.Repeat("a", 64), Kind: "image", Movie: 1210512, Width: 50, Height: 50}
	p := makeResourceProject("resources: {}", "src: fan")
	p.Scene = &scene.Program{Resources: resources}
	g.project = p
	if err := g.compileStyles(&g.project); err != nil {
		t.Fatal(err)
	}
	restored := checkMovieRestore(t, g, g.project)
	for _, s := range []string{"65,65,120,1", "65,65,9,1,12", "65,65,120,3,360", "65,65,0,0", "1210512,50,50"} {
		if !bytes.Contains(restored.Blob, []byte(s)) {
			t.Fatal(s)
		}
	}
}

func TestMovieRealAssetsRestore(t *testing.T) {
	dir := os.Getenv("HMI_MOVIE_ICONS")
	if dir == "" || os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("requires movie fixtures and importer")
	}
	g, temp := resourceTestGateway(t)
	if err := os.WriteFile(filepath.Join(temp, "fade.svg"), []byte(fadeSVG), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(temp, "icon/status_item"), 0700); err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		Resources map[string]assetSpec `yaml:"resources"`
	}
	if err := yaml.Unmarshal([]byte(movieSample), &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, spec := range fixtures.Resources {
		name := spec.Path
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(temp, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	doc := editor.Document{Version: 4, Resources: movieSample + "  fade: {path: fade.svg}\n"}
	for i, id := range []string{"fan65", "fan65", "fan65", "fan30", "fan60", "fade"} {
		size := []int{28, 28, 25, 50, 50, 40}[i]
		doc.Children = append(doc.Children, editor.Element{ID: fmt.Sprintf("pic%d", i), UID: fmt.Sprintf("u%d", i), Type: "image", YAML: fmt.Sprintf("src: %s\nx: %d\ny: 5\nwidth: %d\nheight: %d", id, 5+i*56, size, size)})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw, Revision: 1}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	restored := checkMovieRestore(t, g, p)
	for id, n := range map[string]int{"fan30": 60, "fan60": 120} {
		a := restored.Resources[id]
		b, err := os.ReadFile(filepath.Join(g.resourceDir(), a.Hash))
		if err != nil {
			t.Fatal(err)
		}
		var h [8]uint32
		if err = binary.Read(bytes.NewReader(b), binary.LittleEndian, &h); err != nil {
			t.Fatal(err)
		}
		if a.Vector || a.Movie != int64(len(b)) || h[0] != movieMagic || h[1] != 50 || h[2] != 50 || int(h[3]) != n || h[4] != 0 || h[6]/50*(h[7]/50) < h[3] || binary.LittleEndian.Uint32(b[32+4*(n-1):]) != 2000 {
			t.Fatalf("%s %+v %+v", id, a, h)
		}
	}
	if out := os.Getenv("HMI_MOVIE_RESTORE_OUT"); out != "" {
		if err = os.MkdirAll(out, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(out, "scene.bin"), restored.Blob, 0600); err != nil {
			t.Fatal(err)
		}
		for _, a := range restored.Resources {
			data, err := os.ReadFile(filepath.Join(g.resourceDir(), a.Hash))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(out, a.Hash), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
