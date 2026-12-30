package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVectorResolution(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("importer")
	}
	g, dir := resourceTestGateway(t)
	// At the intrinsic size the line covers only 1/4 pixel. At 8x it must
	// occupy exactly two opaque columns, with transparent pixels on both sides.
	const line = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect x="1.25" width=".25" height="4" fill="red"/></svg>`
	const inline = `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><g style="fill:red; opacity: 0"><animate attributeName="opacity" values="0;1" dur="150ms" fill="freeze"/><rect width="4" height="4" fill-opacity=".5"/></g></svg>`
	for name, src := range map[string]string{"line": line, "multi": animatedSVG, "inline": inline} {
		if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	assets, err := g.importResources("resources: {line: {path: line.svg}, multi: {path: multi.svg}, inline: {path: inline.svg}}")
	if err != nil {
		t.Fatal(err)
	}
	render := func(id, query string, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/?"+query, nil)
		r.SetPathValue("version", assets[id].Hash)
		g.resourcePreview(w, r)
		if w.Code != status || bytes.Contains(w.Body.Bytes(), []byte("<svg")) {
			t.Fatalf("%s %s: %d", id, query, w.Code)
		}
		return w.Body.Bytes()
	}
	if !assets["line"].Vector || assets["line"].Width != 4 || assets["multi"].Layers != 3 {
		t.Fatal(assets)
	}
	for _, tc := range []struct {
		query       string
		left, right int
	}{
		{"fit=0", 26, 28}, {"fit=0&pos=0", 10, 12}, {"fit=1", 20, 24}, {"fit=2", 20, 24},
	} {
		img, err := png.Decode(bytes.NewReader(render("line", "w=64&h=32&"+tc.query, 200)))
		if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 32 {
			t.Fatal(err)
		}
		for x := 0; x < 64; x++ {
			_, _, _, alpha := img.At(x, 16).RGBA()
			want := uint32(0)
			if x >= tc.left && x < tc.right {
				want = 65535
			}
			if alpha != want {
				t.Fatalf("%s x=%d alpha=%d want=%d", tc.query, x, alpha, want)
			}
		}
	}
	for _, fit := range []string{"3", "4"} {
		img, err := png.Decode(bytes.NewReader(render("line", "w=64&h=32&fit="+fit, 200)))
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, alpha := img.At(31, 16).RGBA()
		if alpha == 0 || alpha >= 32768 {
			t.Fatal(alpha)
		}
	}
	m := render("multi", "w=120&h=80&fit=2", 200)
	word := func(i int) uint32 { return binary.LittleEndian.Uint32(m[i*4:]) }
	if word(0) != movieMagic || word(1) != 40 || word(2) != 40 || word(6) != 120 || word(7) != 80 || len(m) != 32+120*4+120*3*24+120*80*4*3 {
		t.Fatal("layer resolution")
	}
	// Nine samples require three padding bytes before the scaled texture.
	m = render("inline", "w=12&h=12", 200)
	const alpha = 32 + 9*(4+24)
	const pixels = alpha + 12
	if word(0) != 0x32544f4d || len(m) != pixels+12*12*4 || m[alpha] != 0 || m[alpha+8] != 255 || m[pixels+2] != 255 || m[pixels+3] != 128 {
		t.Fatalf("inline opacity, size=%d, first pixel=%v", len(m), m[pixels:pixels+4])
	}
	render("line", "w=8193", 400)
	render("line", "fit=5", 400)
}
