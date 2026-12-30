package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"

	"strings"
	"testing"
	"time"
)

func resourceTestGateway(t *testing.T) (*gateway, string) {
	t.Helper()
	g := testGateway(t)
	dir := t.TempDir()
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	g.assetRoot = root
	t.Cleanup(func() { root.Close() })
	return g, dir
}
func TestResourcePathDiagnostics(t *testing.T) {
	g, dir := resourceTestGateway(t)
	if err := os.MkdirAll(filepath.Join(dir, "icon/setting_item"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int64{"icon/setting_item/network.svg": 2675, "empty.svg": 0, "big.png": 64<<20 + 1} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, size); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"assets/icon/setting_item/network.svg": "请改用 \"icon/setting_item/network.svg\"",
		"missing.svg":                          "文件不存在", "empty.svg": "空文件", "big.png": "超过 64 MiB",
	} {
		if _, err := g.importResources("resources: {network: {path: " + path + "}}"); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if err := g.resourceFileError("file.svg", nil, os.ErrPermission); !strings.Contains(err.Error(), "无权读取") {
		t.Fatal(err)
	}
}

func TestResourceGuard(t *testing.T) {
	g, dir := resourceTestGateway(t)
	os.Symlink(filepath.Join(g.data, "display-key"), filepath.Join(dir, "link.png"))
	for _, src := range []string{"a: {path: ../a.png}", "a: {path: /tmp/a.png}", "a: {path: link.png}", "a: {path: 'http://x'}", "a: {path: x.png, bad: 1}", "a: {}\n  a: {}", "a: {path: x.gif}"} {
		if _, err := g.importResources("resources:\n  " + src); err == nil {
			t.Fatal(src)
		}
	}
	for _, yaml := range []string{"src: /a.png", "src: missing", "font: unknown", "style: {background-image: 'url(file.png)'}"} {
		p := makeResourceProject("", yaml)
		var doc map[string]any
		json.Unmarshal(p.Layout, &doc)
		doc["children"] = doc["children"].([]any)[:1]
		p.Layout, _ = json.Marshal(doc)
		if g.compileStyles(&p) == nil {
			t.Fatal(yaml)
		}
	}
}
func makeResourceProject(reg, y string) project {
	doc := object{"version": 4, "resources": reg, "css": ":root{--pic:resource(blue)}", "children": []object{
		{"id": "one", "uid": "u", "type": "blank", "yaml": "width: 32\nheight: 24\n" + y},
		{"id": "two", "uid": "v", "type": "blank", "yaml": "width: 32\nheight: 24\nsrc: blue"}}}
	layout, _ := json.Marshal(doc)
	return project{Layout: layout, Revision: 1}
}
func TestResourcePipeline(t *testing.T) {
	if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
		t.Skip("set HMI_RESOURCE_IMPORT")
	}
	g, dir := resourceTestGateway(t)
	write := func(name string, b []byte) {
		if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	for i := range 3 {
		for j := range 3 {
			img.Set(i, j, color.NRGBA{B: 255, A: 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	write("blue.png", b.Bytes())
	b.Reset()
	jpeg.Encode(&b, img, nil)
	write("sky.jpg", b.Bytes())
	write("red.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"><rect width="4" height="4" fill="red"/></svg>`))
	write("moving.svg", []byte(`<svg><animateTransform/></svg>`))
	if _, err := g.importResources("resources: {icon: {path: moving.svg}}"); err == nil {
		t.Fatal("accepted animation")
	}
	reg := "resources:\n  blue: {path: blue.png}\n  red: {path: red.svg}\n  photo: {path: sky.jpg}\n"
	yaml := "src: var(--pic)\nfit: contain\nposition_image: center"
	if fontPath := os.Getenv("HMI_RESOURCE_FONT"); fontPath != "" {
		data, e := os.ReadFile(fontPath)
		if e != nil {
			t.Fatal(e)
		}
		write("main.ttf", data)
		reg += "  main: {path: main.ttf}\n"
		yaml += "\nfont: main\nfont_size: 24"
		layout, _ := json.Marshal(editor.Document{Version: 4, Resources: reg, Children: []editor.Element{{ID: "caption", UID: "caption", Type: "label", YAML: "font: main\nfont_size: 24\ntext: Hello"}}})
		q := project{Layout: layout}
		if err := g.compileStyles(&q); err != nil {
			t.Fatal(err)
		}
		if q.Scene.Resources["main"].Kind != "font" || bytes.Contains(q.Scene.Blob, []byte("main.ttf")) {
			t.Fatal("label font must be referenced by ID")
		}
	}
	if webpPath := os.Getenv("HMI_RESOURCE_WEBP"); webpPath != "" {
		data, e := os.ReadFile(webpPath)
		if e != nil {
			t.Fatal(e)
		}
		write("a.webp", data)
		reg += "  webp: {path: a.webp}\n"
	}
	p := makeResourceProject(reg, yaml)
	if e := g.compileStyles(&p); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(p.Scene.Blob, []byte("blue.png")) {
		t.Fatal("paths in scene")
	}
	hash := p.Scene.Resources["blue"].Hash
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("version", hash)
	g.resourcePreview(w, r)
	if _, e := png.Decode(w.Body); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"font: blue", "src: red.svg", "src: other", "font: photo"} {
		q := makeResourceProject(reg, s)
		if e := g.compileStyles(&q); e == nil {
			t.Fatal(s)
		}
	}
	check := func(p project) {
		g.project = p
		plan, e := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
		if e != nil {
			t.Fatal(e)
		}
		snap := binding.Snapshot{CSS: map[string]string{"--pic": "resource(blue)"}, States: map[string]binding.Entity{"panel.a": {State: "blue"}}}
		f := plan.frame(snap, []string{"*"})
		id := p.Scene.IDs[0]
		if f.Values[id] != "blue" {
			t.Fatal(f)
		}
		snap.CSS["--pic"] = "red"
		snap.States["panel.a"] = binding.Entity{State: "red"}
		f = plan.frame(snap, []string{"css:--pic", "panel.a"})
		if f == nil || f.Values[id] != "red" {
			t.Fatal(f)
		}
		snap.CSS["--pic"] = "unknown"
		snap.States["panel.a"] = binding.Entity{State: "../photo.jpg"}
		f = plan.frame(snap, []string{"css:--pic", "panel.a"})
		if f == nil || f.Errors[id] == "" || f.Values[id] != nil {
			t.Fatal(f)
		}
	}
	check(p)
	if card := os.Getenv("HMI_RESOURCE_DRM"); card != "" {
		resourceDisplay(t, g, card, reg)
	}
	q := makeResourceProject(reg, "entity: panel.a\nsrc: |\n  [[[ return entity.state; ]]]")
	if e := g.compileStyles(&q); e != nil {
		t.Fatal(e)
	}
	check(q)
	// A resource template supersedes a global CSS rule for the same anchor.
	var layout map[string]any
	json.Unmarshal(q.Layout, &layout)
	layout["css"] = ":root{--pic:resource(blue)} #one{background-image:resource(photo)}"
	q.Layout, _ = json.Marshal(layout)
	if e := g.compileStyles(&q); e != nil {
		t.Fatal(e)
	}
	check(q)
	var imageDoc editor.Document
	if err := json.Unmarshal(q.Layout, &imageDoc); err != nil {
		t.Fatal(err)
	}
	imageDoc.Children[0].Type = "image"
	imageDoc.Children[0].YAML = "src: {entity: panel.a}\nfit: cover"
	q.Layout, _ = json.Marshal(imageDoc)
	if err := g.compileStyles(&q); err != nil {
		t.Fatal(err)
	}
	check(q)
	if native := os.Getenv("HMI_RESOURCE_NATIVE"); native != "" {
		cmd := exec.Command(native)
		cmd.Env = append(os.Environ(), "HMI_RESOURCE_CACHE="+g.resourceDir())
		var pipe bytes.Buffer
		pipe.Write(p.Scene.Blob)
		for _, id := range []string{"blue", "red", "blue", "red"} {
			binary.Write(&pipe, binary.LittleEndian, []uint32{0, uint32(len(id) + 1)})
			pipe.WriteString(id)
		}
		cmd.Stdin = &pipe
		out, e := cmd.CombinedOutput()
		t.Log(string(out))
		if e != nil || !strings.Contains(string(out), "resource native OK") {
			t.Fatal(e)
		}
	}
	if script := os.Getenv("RESOURCE_BROWSER"); script != "" {
		write("multi.svg", []byte(animatedSVG))
		write("fade.svg", []byte(fadeSVG))
		g.project = blankWorkspace()
		server := httptest.NewServer(g.routes())
		defer server.Close()
		cmd := exec.Command("node", script, server.URL)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if e := cmd.Run(); e != nil {
			t.Fatal(e)
		}
	}
	// Changed files build a new version without invalidating the running scene.
	img.Set(1, 1, color.NRGBA{G: 255, A: 255})
	b.Reset()
	png.Encode(&b, img)
	write("blue.png", b.Bytes())
	if e := g.compileStyles(&p); e != nil || p.Scene.Resources["blue"].Hash == hash {
		t.Fatal("version unchanged", e)
	}
	write("blue.png", []byte("bad"))
	if e := g.compileStyles(&p); e == nil {
		t.Fatal("bad file accepted")
	}
	if _, e := os.Stat(filepath.Join(g.resourceDir(), hash)); e != nil {
		t.Fatal(e)
	}
}

// Exercise the production editor label with the registered font.
func resourceDisplay(t *testing.T, g *gateway, card, reg string) {
	t.Helper()
	p := makeResourceProject(reg, "src: var(--pic)")
	var d editor.Document
	json.Unmarshal(p.Layout, &d)
	d.Children[0].YAML = "x: 340\ny: 200\nwidth: 600\nheight: 400\nsrc: var(--pic)"
	d.Children[1].Type = "label"
	d.Children[1].YAML = "text: ROCK 3C   ·   静态资源切换验证\nx: 340\ny: 100\nwidth: 650\nheight: 80\nfont: main\nfont_size: 38\nstyle: {color: '#ffffff'}"
	p.Layout, _ = json.Marshal(d)
	if e := g.compileStyles(&p); e != nil {
		t.Fatal(e)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Getenv("HMI_RESOURCE_RENDERER"), "--drm", card, "7")
	cmd.Env = append(os.Environ(), "HMI_NATIVE_SCENE=1", "HMI_BINDING_PIPE=1", "LVGL_TEST_GPU_ROTATE=270", "LVGL_TEST_NVG_ANTIALIAS=1", "LVGL_TEST_STATUS_LIVE=1", "HMI_RESOURCE_CACHE="+g.resourceDir())
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stdout = &log
	cmd.Stderr = &log
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err = in.Write(p.Scene.Blob); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"blue", "red", "photo", "webp", "red", "blue", "photo", "webp"} {
		f := plan.frame(binding.Snapshot{CSS: map[string]string{"--pic": name}}, []string{"css:--pic"})
		if f == nil || f.Values[p.Scene.IDs[0]] != name {
			t.Fatal(f)
		}
		var pkt bytes.Buffer
		binary.Write(&pkt, binary.LittleEndian, uint32(1))
		binary.Write(&pkt, binary.LittleEndian, []int64{time.Now().UnixMicro(), int64(f.Eval)})
		binary.Write(&pkt, binary.LittleEndian, []uint32{0, uint32(len(name) + 1)})
		pkt.WriteString(name)
		if _, err = in.Write(pkt.Bytes()); err != nil {
			break
		}
		time.Sleep(720 * time.Millisecond)
	}
	err = cmd.Wait()
	t.Log(log.String())
	if err != nil || strings.Count(log.String(), "RESOURCE_READY") != 4 || !strings.Contains(log.String(), "DRM_RESULT PASS") || !strings.Contains(log.String(), "BINDING_SUMMARY commits=8 ") {
		t.Fatal("display smoke", err)
	}
}
