package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"io"
	"math"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestMovieComposition(t *testing.T) {
	pal := color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	frame := func(x, i int) *image.Paletted {
		p := image.NewPaletted(image.Rect(x, 0, x+1, 1), pal)
		p.Pix[0] = byte(i)
		return p
	}
	g := gif.GIF{Image: []*image.Paletted{frame(0, 1), frame(1, 2), frame(0, 1)}, Config: image.Config{ColorModel: pal, Width: 2, Height: 1}, LoopCount: 2, Delay: []int{2, 4, 6}, Disposal: []byte{1, 3, 1}}
	var buf, out bytes.Buffer
	if e := gif.EncodeAll(&buf, &g); e != nil {
		t.Fatal(e)
	}
	if e := gifMovie(&out, buf.Bytes()); e != nil {
		t.Fatal(e)
	}
	b := out.Bytes()
	if len(b) != 68 || binary.LittleEndian.Uint32(b[20:]) != 3 || binary.LittleEndian.Uint32(b[40:]) != 120 || b[46] != 255 || b[56] != 255 || b[67] != 0 {
		t.Fatal(b)
	}
}

const animatedSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40"><rect width="2" height="2"/><g transform-origin="10 20"><rect x="8" y="8" width="6" height="4"/><animateTransform attributeName="transform" type="rotate" values="0;360" dur="1s" repeatCount="indefinite"/><g style="transform-box:fill-box;transform-origin:center"><rect x="8" y="8" width="4" height="4"/><animateTransform attributeName="transform" type="scale" values="1;2;1" dur="2s" repeatCount="indefinite"/></g></g></svg>`

const fadeTrack = `<animate attributeName="opacity" values="0;1;1;0" begin="0s" dur="2s" fill="freeze" repeatCount="indefinite" keyTimes="0; 0.24166; 0.81668; 1"></animate>`
const fadeSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="40" height="40" fill="red" opacity="0">` + fadeTrack + `</rect></svg>`

func TestOpacityAnimation(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("importer")
	}
	g, dir := resourceTestGateway(t)
	for name, src := range map[string]string{
		"fade": fadeSVG,
		"layers": `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="2" height="2"/>
		<g style="fill:blue;opacity:0"><animate attributeName="opacity" values="0%;100%" dur="1s" repeatCount="indefinite"/>
		<animateTransform attributeName="transform" type="rotate" values="0;360" dur="1s" repeatCount="indefinite"/>
		<rect width="3" height="3"/><g><animate attributeName="opacity" from=".5" to=".5" dur="1s" repeatCount="indefinite"/>
		<rect x="8" width="4" height="4"/></g></g></svg>`,
		"finite": `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><g style="opacity:0.25;fill:red">
		<animate attributeName="opacity" begin="50ms" dur="100ms" to="1" fill="freeze" calcMode="spline" keyTimes="0;1" keySplines="0.42 0 0.58 1"/>
		<rect width="4" height="4"/></g></svg>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	assets, err := g.importResources("resources: {fade: {path: fade.svg}, layers: {path: layers.svg}, finite: {path: finite.svg}}")
	if err != nil {
		t.Fatal(err)
	}
	table := func(name string, frames, layers, loops int) ([]byte, []byte) {
		t.Helper()
		a := assets[name]
		b, err := os.ReadFile(filepath.Join(g.resourceDir(), a.Hash))
		if err != nil || !a.Vector || a.Movie == 0 || a.Frames != frames || a.Layers != layers || a.AlphaBytes != (frames*layers+3)&^3 || int(binary.LittleEndian.Uint32(b[20:])) != loops {
			t.Fatalf("%s: %+v %v", name, a, err)
		}
		m := 32 + 4*frames
		i := m + 24*frames*layers
		if bytes.Contains(b[i+a.AlphaBytes:], []byte("<animate")) {
			t.Fatal("animation leaked to texture")
		}
		return b[m:i], b[i : i+a.AlphaBytes]
	}
	_, a := table("fade", 120, 1, 0)
	for frame, want := range map[int]byte{0: 0, 15: 132, 29: 255, 60: 255, 98: 255, 109: 128, 119: 12} {
		if a[frame] != want {
			t.Fatalf("frame %d: %d want %d", frame, a[frame], want)
		}
	}
	m, a := table("layers", 60, 3, 0)
	if !bytes.Equal(a[45:48], []byte{255, 64, 32}) || math.Float32frombits(binary.LittleEndian.Uint32(m[46*24+4:])) != 1 {
		t.Fatalf("rotation and opacity: %v", a[45:48])
	}
	_, a = table("finite", 9, 1, 1)
	if a[0] != 64 || a[6] != 159 || a[8] != 255 {
		t.Fatal(a)
	}
}

func TestOpacityValidation(t *testing.T) {
	for _, attr := range []string{`attributeName="fill"`, `attributeName="stroke-opacity"`, `attributeName="href"`, `attributeName="opacity" href="#a"`, `attributeName="opacity" values="0;NaN"`, `attributeName="opacity" values="0;2"`, `attributeName="opacity" keyTimes="0;0"`, `attributeName="opacity" repeatCount="0"`} {
		src := []byte(`<svg><rect><animate ` + attr + ` from="0" to="1" dur="1s"/></rect></svg>`)
		if _, err := inspectSVG(src); err != nil {
			continue
		}
		if err := svgMovie(&bytes.Buffer{}, src, func([]byte, io.Writer) error { t.Fatalf("unexpected render of %s", attr); return nil }); err == nil || !strings.Contains(err.Error(), "opacity") {
			t.Fatal(attr, err)
		}
	}
	for _, src := range []string{`<svg><script/></svg>`, `<svg><set/></svg>`, `<svg><animateMotion/></svg>`, `<svg><image href="file.png"/></svg>`} {
		if _, err := inspectSVG([]byte(src)); err == nil {
			t.Fatal(src)
		}
	}
}

func TestMovieSVG(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("importer")
	}
	g, dir := resourceTestGateway(t)
	os.WriteFile(filepath.Join(dir, "multi.svg"), []byte(animatedSVG), 0600)
	a, e := g.importResources("resources: {multi: {path: multi.svg}}")
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(g.resourceDir(), a["multi"].Hash))
	if e != nil {
		t.Fatal(e)
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i*4:]) }
	if u(3) != 120 || u(4) != 3 || u(5) != 0 {
		t.Fatal("layer table")
	}
	// 90 degrees at 250ms around (10,20). Nested scale is about its own center.
	at := func(frame, layer, k int) float32 { return math.Float32frombits(u(8 + 120 + (frame*3+layer)*6 + k)) }
	if at(15, 1, 1) != 1 || at(15, 1, 4) != 30 || at(15, 1, 5) != 10 || at(60, 2, 0) != 2 || at(60, 2, 4) != -10 {
		t.Fatal("origins")
	}
	if dir := os.Getenv("HMI_MOVIE_ICONS"); dir != "" {
		g.assetRoot.Close()
		g.assetRoot, e = os.OpenRoot(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer g.assetRoot.Close()
		manifest, err := g.importResources(movieSample)
		if err != nil {
			t.Fatal(err)
		}
		for id, v := range manifest {
			if v.Movie == 0 {
				t.Fatal(id)
			}
		}
	}
}

const threeFrameWebP = "UklGRrQAAABXRUJQVlA4WAoAAAACAAAAAwAAAwAAQU5JTQYAAAD/////AABBTk1GKAAAAAAAAAAAAAMAAAMAAGQAAAJWUDhMDwAAAC8DwAAABxDR//4HIqL/AQBBTk1GKAAAAAAAAAAAAAMAAAMAAGQAAABWUDhMDwAAAC8DwAAAB9D/iP4HIqL/AQBBTk1GKAAAAAAAAAAAAAMAAAMAAGQAAABWUDhMDwAAAC8DwAAABxD9j/4HIqL/AQA="

// Exercise all three bitmap importer paths with the same presentation clock.
func writeMovieMixAssets(t *testing.T, dir string) {
	t.Helper()
	for path, encoded := range map[string]string{
		"three.webp": threeFrameWebP,
		"tiles.webp": "UklGRhwAAABXRUJQVlA4TA8AAAAvA8AAAAcQ/Y/+ByKi/wEA", // 4x4 red
	} {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pal := color.Palette{color.RGBA{B: 255, A: 255}, color.RGBA{G: 255, A: 255}}
	g := gif.GIF{Delay: []int{10, 10}}
	for i := 0; i < 2; i++ {
		frame := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		for j := range frame.Pix {
			frame.Pix[j] = byte(i)
		}
		g.Image = append(g.Image, frame)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &g); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pair.gif"), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMovieWebP(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("importer")
	}
	// Three 4x4 lossless frames (blue, green, red) with 100 ms duration.
	raw, err := base64.StdEncoding.DecodeString(threeFrameWebP)
	if err != nil {
		t.Fatal(err)
	}
	g, dir := resourceTestGateway(t)
	if err = os.WriteFile(filepath.Join(dir, "three.webp"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := g.importResources("resources: {three: {path: three.webp}}")
	if err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(filepath.Join(g.resourceDir(), a["three"].Hash))
	if err != nil || a["three"].Movie != 236 || len(buf) != 236 {
		t.Fatal(err, len(buf))
	}
	for i := 0; i < 3; i++ {
		if binary.LittleEndian.Uint32(buf[32+4*i:]) != uint32(100*(i+1)) || buf[44+64*i+i] != 255 {
			t.Fatal(i)
		}
	}
}

func TestMovieTabsAndBindings(t *testing.T) {
	if _, e := editor.Decode([]byte(`{"version":4,"children":[],"resourceTabs":[{"name":"a","text":"resources: {x: {path: a.png}}"},{"name":"b","text":"resources: {x: {path: b.png}}"}]}`)); e == nil {
		t.Fatal("duplicate id")
	}
	d, e := editor.Decode([]byte(`{"version":4,"children":[],"cssTabs":[{"name":"a","text":"a{}"},{"name":"b","text":"b{}"}]}`))
	if e != nil || d.CSS != "a{}\nb{}" {
		t.Fatal(e, d)
	}
	g := testGateway(t)
	p := makeResourceProject("", "animation: {playing: var(--play), speed: '[[[ return 1.25; ]]]', loop: 2, hidden_behavior: restart}\ntap_action: {action: animation, target: one, operation: pause}")
	p.Layout = bytes.Replace(p.Layout, []byte("src: blue"), []byte("top: true"), 1)
	if e = g.compileStyles(&p); e != nil {
		t.Fatal(e)
	}
	g.project = p
	plan, e := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
	if e != nil {
		t.Fatal(e)
	}
	f := plan.frame(binding.Snapshot{CSS: map[string]string{"--play": "true"}}, []string{"*"})
	if f.Values[1] != true || f.Values[2] != int32(1250) {
		t.Fatal(f)
	}
	for i, v := range []string{"play", "pause", "stop", "restart", "toggle", "seek"} {
		op, h, _, err := uiTarget(p, object{"action": "animation", "target": "one", "operation": v, "time_ms": 135})
		if err != nil || op&255 != uint32(i+8) || h != 1 || i == 5 && op>>8 != 135 {
			t.Fatal(v, op, h, err)
		}
	}
}
