package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/scene"
)

// Single triangle, one view, a lamp, one anchor and a flow. Standalone
// fixture keeps the tests independent of the user's model files.
func tinyHMI3D(version int) []byte {
	b := make([]byte, 44+20+40+60+12)
	u := func(off int, x uint32) { binary.LittleEndian.PutUint32(b[off:], x) }
	f := func(off int, x float32) { u(off, math.Float32bits(x)) }
	copy(b, "HMI3D001")
	u(8, 3)
	u(12, 3)
	u(16, 1)
	u(20, 1)
	f(36, 2)
	u(48, 3)
	copy(b[64:], "default")
	f(100, 45)
	f(124, 1)
	f(148, 1)
	for _, v := range []int{104, 124, 144} {
		b[v+14] = 127
		b[v+16] = 255
	}
	u(168, 1)
	u(172, 2)
	if version == 1 {
		return b
	}
	b[7] = '2'
	b = append(b, make([]byte, 4+44+28+44+92)...)
	u(176, 1)
	copy(b[180:], "test")
	u(212, 1)
	u(216, 1)
	u(220, 1)
	f(236, 1)
	f(248, 1)
	copy(b[252:], "main")
	copy(b[296:], "outlet")
	f(340, 1)
	f(352, 2)
	f(368, 1)
	f(376, 1)
	f(380, 1)
	u(384, 5)
	b = append(b, make([]byte, 16+9)...)
	copy(b[388:], "VISIB001")
	u(396, 3)
	u(400, 3)
	return b
}

func TestResourceModelFormat(t *testing.T) {
	for _, version := range []int{1, 2} {
		b := tinyHMI3D(version)
		m, e := inspectModel(b)
		if e != nil || m.Initial != "default" || len(m.Devices) != version-1 {
			t.Fatal(version, m, e)
		}
		for i := 0; i < len(b); i++ {
			if i == 388 { // Visibility table is optional.
				if _, e := inspectModel(b[:i]); e != nil {
					t.Fatal(e)
				}
			} else if _, e := inspectModel(b[:i]); e == nil {
				t.Fatalf("accepted length %d of %d", i, len(b))
			}
		}
		if _, e := inspectModel(append(b, 1)); e == nil {
			t.Fatal("trailing bytes")
		}
	}
	for off, x := range map[int]uint32{0: 1, 8: ^uint32(0), 12: 2, 16: 0, 20: 0, 24: 0x7f800000, 36: 0, 40: 1, 44: 1, 48: 6, 52: 1, 64: 0, 96: 0xff800000, 100: math.Float32bits(91), 104: 0x7fc00000, 116: 0, 120: 0x04000000, 140: 0x01000000, 172: 3, 176: 9, 180: 0, 212: 5, 216: 5, 220: 2, 224: 0xff800000, 236: math.Float32bits(2), 248: math.Float32bits(-1), 252: 0, 284: 0x7fc00000, 296: 0, 368: 0, 380: 0, 384: 65, 388: 0, 396: 0, 400: 0} {
		b := tinyHMI3D(2)
		binary.LittleEndian.PutUint32(b[off:], x)
		if _, err := inspectModel(b); err == nil {
			t.Fatalf("accepted malformed field at byte %d", off)
		}
	}
}

func TestResourceModelCacheAndPreview(t *testing.T) {
	g, root := resourceTestGateway(t)
	const src = "resources: {room: {path: test.hmi3d}}"
	path := filepath.Join(root, "test.hmi3d")
	write := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() scene.Asset {
		t.Helper()
		all, err := g.importResources(src)
		if err != nil {
			t.Fatal(err)
		}
		return all["room"]
	}
	raw := tinyHMI3D(2)
	write(raw)
	a := load()
	expect := &scene.ModelAsset{Bytes: len(raw), Vertices: 3, Initial: "default", Views: []string{"default"}, Devices: []scene.ModelDevice{{ID: "test", Anchors: []string{"main"}, Lights: 1, Flows: 1}}}
	if a.Kind != "model_3d" || !versionName.MatchString(a.Hash) || !reflect.DeepEqual(a.Model, expect) {
		t.Fatalf("unexpected model asset: %+v", a)
	}
	if !reflect.DeepEqual(a, load()) {
		t.Fatal("metadata missing on warm hit")
	}
	b, _ := json.Marshal(a)
	var restored scene.Asset
	if json.Unmarshal(b, &restored) != nil || !reflect.DeepEqual(restored, a) || bytes.Contains(b, []byte("hmi3d")) {
		t.Fatalf("metadata persistence: %s", b)
	}
	cached := filepath.Join(g.resourceDir(), a.Hash)
	if err := os.WriteFile(cached, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, load()) {
		t.Fatal("cache repair")
	}
	if data, err := os.ReadFile(cached); err != nil || !bytes.Equal(raw, data) {
		t.Fatal("cache bytes", err)
	}
	g.resourceIndex = nil
	if !reflect.DeepEqual(a, load()) {
		t.Fatal("metadata missing on cold hit")
	}
	for _, bad := range []string{"face_index: 2", "fallback: [a]", "type: sprite", "fps: 1"} {
		if _, err := g.importResources("resources: {room: {path: test.hmi3d, " + bad + "}}"); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []string{"src: room", "font: room"} {
		p := makeResourceProject(strings.Replace(src, "room", "blue", 1), strings.Replace(bad, "room", "blue", 1))
		if err := g.compileStyles(&p); err == nil {
			t.Fatal(bad)
		}
	}
	write([]byte("invalid"))
	if _, err := g.importResources(src); err == nil {
		t.Fatal("invalid source accepted")
	}
	write(tinyHMI3D(1))
	if newer := load(); newer.Hash == a.Hash || len(newer.Model.Devices) != 0 {
		t.Fatal("source update not observed")
	}
	srv := httptest.NewServer(g.routes())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := http.Client{Jar: jar}
	url := srv.URL + "/api/editor/resources/" + a.Hash
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("unauthenticated preview %d", resp.StatusCode)
	}
	login, err := c.Post(srv.URL+"/api/login", "application/json", strings.NewReader("{\"username\":\"admin\",\"password\":\"integration-password\"}"))
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	if login.StatusCode != 200 {
		t.Fatalf("login %d", login.StatusCode)
	}
	resp, err = c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/octet-stream" || resp.Header.Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(raw, got) {
		t.Fatalf("pinned preview: %d %s size=%d %v", resp.StatusCode, resp.Header.Get("Content-Type"), len(got), err)
	}
}

func TestResourceModelBedroom(t *testing.T) {
	for _, file := range []string{"testdata/private/Bedroom.lod.hmi3d", "testdata/private/Bedroom.live.hmi3d"} {
		b, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			t.Skip("bedroom report unavailable")
		}
		if err != nil {
			t.Fatal(err)
		}
		m, err := inspectModel(b)
		if err != nil {
			t.Fatal(file, err)
		}
		if m.Initial != "reverse" || len(m.Views) != 3 {
			t.Fatal(file, m)
		}
		if strings.Contains(file, "live") && (len(m.Devices) != 3 || m.Devices[0].Lights != 2 || m.Devices[1].Lights != 1 || m.Devices[2].Flows != 1) {
			t.Fatal(file, m)
		}
	}
}
