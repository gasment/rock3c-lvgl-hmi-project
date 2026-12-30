package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEditorWorkspace(t *testing.T) {
	g := testGateway(t)
	if !isEditor(g.project.Layout) || g.project.Scene == nil {
		t.Fatal("missing blank scene")
	}
	p := project{Layout: json.RawMessage(`{"version":4,"css":":root { --accent: #123456; }","children":[{"type":"blank","id":"front","uid":"a","yaml":"top: true\nlayoutMode: grid\nlayout: {columns: 2}\nstyle: {background-color: var(--accent), box-shadow: '10px 10px 5px #888888', border-radius: 32px 0 20px 4px}\nenterEffect: fade\nshow_container: {entity: panel.theme_current, equals: dark}","children":[{"type":"blank","id":"nested","uid":"b","yaml":"width: calc(100% - 4px)\nheight: 50%"}]}]}`)}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.EditorBindings) != 1 || string(p.Scene.Blob[:4]) != "SCN3" {
		t.Fatal("missing binding or scene")
	}
	if out := os.Getenv("E2_SCENE"); out != "" {
		if err := os.WriteFile(out, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestPanelRuntime(t *testing.T) {
	g := testGateway(t)
	check := func(active bool, minSec int) {
		t.Helper()
		state := g.snapshotFor([]string{panelRuntimeEntity})["entities"].(map[string]entity)[panelRuntimeEntity]
		seconds := g.panelStatus()["runtime_seconds"]
		if state.Attributes["unit_of_measurement"] != "s" {
			t.Fatal(state)
		}
		if !active {
			if seconds != nil || state.State != "unavailable" {
				t.Fatal(seconds, state)
			}
			return
		}
		if seconds.(int) < minSec || seconds.(int) > minSec+1 || state.State.(int) < minSec || state.State.(int) > minSec+1 {
			t.Fatal(seconds, state)
		}
	}
	check(false, 0)
	g.panel = panelRuntime{change: make(chan struct{}, 1), task: 3, started: time.Now().Add(-time.Hour)}
	g.panelProcess(time.Now().Add(-12 * time.Second))
	g.panelRenderer(3, "LVGL=9.6.0 draw=NanoVG software_draw=disabled")
	g.panelRenderer(2, "LVGL=old draw=stale")
	p := g.panelStatus()
	if p["lvgl_version"] != "9.6.0" || p["renderer"] != "NanoVG" {
		t.Fatal(p)
	}
	check(true, 12)
	g.panelProcess(time.Time{})
	check(false, 0)
	g.panelProcess(time.Now())
	check(true, 0)
}

func TestPanelControls(t *testing.T) {
	g := testGateway(t)
	call := func(action string, want int) {
		req := httptest.NewRequest("POST", "/api/panel", strings.NewReader(`{"action":"`+action+`"}`))
		res := httptest.NewRecorder()
		g.managePanel(res, req)
		if res.Code != want {
			t.Fatalf("%s %d %s", action, res.Code, res.Body)
		}
	}
	call("start", 409)
	g.panel = panelRuntime{change: make(chan struct{}, 1), timeout: time.Minute, phase: "ready"}
	call("stop", 200)
	g.beginPanelLocked("save")
	if !g.panel.paused || g.panel.task != 1 || g.panel.protected(time.Now()) {
		t.Fatal("stop/save")
	}
	call("start", 200)
	call("start", 200)
	if g.panel.paused || g.panel.task != 2 || !g.panel.protected(time.Now()) {
		t.Fatal("start")
	}
	call("restart", 200)
	if g.panelPhase(2, "ready") || !g.panelPhase(3, "ready") {
		t.Fatal("stale callback")
	}
	call("unknown", 400)
}

func TestEditorBrowser(t *testing.T) {
	script := os.Getenv("E2_BROWSER")
	if script == "" {
		t.Skip("set E2_BROWSER to browser test script")
	}
	g, dir := resourceTestGateway(t)
	if strings.HasSuffix(script, "model3d.mjs") {
		data, err := os.ReadFile("testdata/private/Bedroom.live.hmi3d")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/bedroom.hmi3d", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("HMI_RESOURCE_IMPORT") != "" {
		for _, font := range []string{"mdi.ttf", "HarmonyOS_Sans_SC_Regular.ttf", "HarmonyOS_Sans_SC_Bold.ttf"} {
			data, err := os.ReadFile("testdata/private/font/" + font)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(dir+"/"+font, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		writeMovieMixAssets(t, dir)
		for name, data := range map[string]string{"spin.svg": animatedSVG, "hot.svg": mixedSVG("red"), "cold.svg": mixedSVG("blue"), "still.svg": stillKeySVG, "red.svg": strings.Replace(stillKeySVG, "blue", "red", 1)} {
			if err := os.WriteFile(dir+"/"+name, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	g.wifi.networks = []wifiNetwork{{"Lobby", 80}, {"Guest", 51}}
	g.remote = map[string]entity{"sensor.offline_count": {State: "2", Attributes: object{"offline_device": map[string]any{
		"设备10": object{"hostname": "Room", "ip": "192.0.2.10"},
		"设备2":  object{"hostname": "Rack", "ip": "192.0.2.2"},
	}}}}
	g.remote["timer.test"] = entity{State: "active", Attributes: object{
		"finishes_at": time.Now().Add(90 * time.Minute).Format(time.RFC3339Nano),
	}}
	server := httptest.NewServer(g.routes())
	defer server.Close()
	cmd := exec.Command("node", script, server.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestUnstyledPreview(t *testing.T) {
	g := testGateway(t)
	for count, children := range []string{`[]`, `[{"uid":"u","id":"tile","type":"blank","yaml":"show_container: true"}]`} {
		raw := `{"layout":{"version":4,"css":"","children":` + children + `}}`
		w := httptest.NewRecorder()
		g.previewStyles(w, httptest.NewRequest("POST", "/api/styles/preview", strings.NewReader(raw)))
		var frame struct {
			Nodes   []json.RawMessage
			Visible map[string]any
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &frame) != nil || frame.Nodes == nil || len(frame.Nodes) != count ||
			count == 1 && frame.Visible["tile"] == nil {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestLabelWeight(t *testing.T) {
	g := testGateway(t)
	for _, weight := range []string{"normal", "bold", "650", "var(--w, 500)", "0", "1001", "wrong"} {
		y := "styles: {text: {font-weight: " + strconv.Quote(weight) + "}, container: {padding: 2px}}"
		n := editor.Element{UID: "a", ID: "a", Type: "label", YAML: y}
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{n}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		bad := weight == "0" || weight == "1001" || weight == "wrong"
		if (err != nil) != bad || !bad && !bytes.Contains(p.Scene.Blob, []byte("font_weight")) {
			t.Fatal(weight, err)
		}
	}
}

func TestLabelScene(t *testing.T) {
	g := testGateway(t)
	d := editor.Document{Version: 4, Children: []editor.Element{}}
	for i, mode := range []string{"wrap", "dots", "scroll", "scroll_circular", "clip"} {
		id := "l" + strconv.Itoa(i)
		y := "width: 96\nheight: 28\nstyle: {text: {text-align: center}, container: {padding: 0px}}\nlong_mode: " + mode + "\n"
		if i == 0 {
			y += "fitHeight: true\ntext: {entity: panel.sample, path: entity.attributes.reading}\n"
		} else {
			y += "text: abcdefghijklmnopqrstuvwxyz0123456789\n"
		}
		d.Children = append(d.Children, editor.Element{UID: id, ID: id, Type: "label", YAML: y})
	}
	raw, _ := json.Marshal(d)
	p := project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.Handles) != 5 || len(p.Scene.IDs) != 1 {
		t.Fatal(p.Scene.Handles, p.Scene.IDs)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"root"}, Native: true})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for _, v := range []any{23.5, false, "ready", strings.Repeat("word ", 12)} {
		f := plan.frame(binding.Snapshot{States: map[string]binding.Entity{"panel.sample": {Available: true, Attributes: map[string]any{"reading": v}}}}, []string{"panel.sample"})
		if f == nil || f.Values[p.Scene.IDs[0]] != fmt.Sprint(v) {
			t.Fatal(v, f)
		}
		text := f.Values[p.Scene.IDs[0]].(string)
		binary.Write(&out, binary.LittleEndian, []uint32{0, uint32(len(text) + 1)})
		out.WriteString(text)
	}
	if file := os.Getenv("LABEL_SCENE"); file != "" {
		if err := os.WriteFile(file, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBadLabel(t *testing.T) {
	g := testGateway(t)
	for _, y := range []string{"long_mode: slide", "long_mode: 1", "style: {text-align: justify}", "style: {text: {padding: 3px}}", "style: {container: {color: red}}", "style: {text: {font-family: /tmp/abc.ttf}}", "font: /tmp/abc.ttf", "font: unknown", "text: {entity: panel.a, path: bogus}", "text: [a,b]", "text: '[[[ return 4'", "text: " + strings.Repeat("a", 4097)} {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "a", ID: "a", Type: "label", YAML: y}}})
		if err := g.compileStyles(&project{Layout: raw}); err == nil {
			t.Errorf("accepted %.70s", y)
		}
	}
}
