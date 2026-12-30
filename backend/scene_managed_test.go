package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Hardware-only exercise of the installed gateway and supervisor. Requires
// exclusive display access. Never opens the production layout for writing.
func TestSceneManaged(t *testing.T) {
	if os.Getenv("HMI_MANAGED_TEST") != "1" {
		t.Skip("manual board integration")
	}
	dir := t.TempDir()
	pass, salt := token(), hex.EncodeToString([]byte(token()))
	hash, e := passwordHash(pass, salt)
	if e != nil {
		t.Fatal(e)
	}
	if e = writeJSON(filepath.Join(dir, "account.json"), account{"admin", salt, hash}); e != nil {
		t.Fatal(e)
	}
	jar, _ := cookiejar.New(nil)
	client := http.Client{Jar: jar, Timeout: 10 * time.Second}
	api := func(method, path string, data any, dst any) {
		t.Helper()
		body, _ := json.Marshal(data)
		r, _ := http.NewRequest(method, "http://127.0.0.1:18766/api/"+path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			var msg object
			json.NewDecoder(resp.Body).Decode(&msg)
			t.Fatal(path, resp.Status, msg["error"])
		}
		if dst != nil {
			if e := json.NewDecoder(resp.Body).Decode(dst); e != nil {
				t.Fatal(e)
			}
		}
	}
	wait := func(rev int) {
		t.Helper()
		for i := 0; i < 90; i++ {
			var v object
			api("GET", "panel", nil, &v)
			if v["state"] == "ready" && v["revision"] == float64(rev) {
				t.Logf("revision=%d ready", rev)
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("panel timeout")
	}
	run := func(first bool) {
		cmd := exec.Command(panelDir+"hmi-gateway", "serve", "-data", dir, "-port", "18766", "-native-port", "16056", "-native-bind", "127.0.0.1")
		cmd.Env = append(os.Environ(), "HMI_PANEL=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			// A manual test has no systemd control group to reap panel-link.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			_ = cmd.Wait()
		}()
		time.Sleep(1200 * time.Millisecond)
		api("POST", "login", object{"username": "admin", "password": pass}, nil)
		if !first {
			wait(2)
			return
		}
		wait(0)
		p := emptyProject()
		var doc object
		json.Unmarshal(p.Layout, &doc)
		doc["scene_page"] = "home"
		doc["css"] = `:root{--ink:#2684ff} #base{background:#101820;width:1280px;height:800px} #read{color:var(--ink);font-size:32px;left:120px;top:80px} #load{left:120px;top:150px;width:500px}`
		doc["html"] = `<div id="base"><span id="read">CPU</span><progress id="load"></progress></div>`
		doc["bindings"] = []object{
			{"id": 1, "mode": "template", "entity": cpuUsageEntity, "type": "string", "source": "[[[return 'CPU '+helpers.number(entity?.state).toFixed(1)+'%']]]", "target": object{"page": "home", "widget": "read", "property": "text"}},
			{"id": 2, "mode": "template", "entity": cpuUsageEntity, "type": "int", "source": "[[[return Math.round(helpers.number(entity?.state))]]]", "target": object{"page": "home", "widget": "load", "property": "value"}},
		}
		p.Layout, _ = json.Marshal(doc)
		api("PUT", "layout", p, nil)
		wait(1)
		api("POST", "css-variables", object{"name": "--ink", "value": "#ff9822"}, nil)
		time.Sleep(time.Second)
		read := func(name string) string {
			v, e := os.ReadFile(name)
			if e != nil {
				t.Fatal(e)
			}
			return string(v)
		}
		doc["scene_page"] = "status"
		doc["html"] = read("status-0.html")
		doc["css"] = read("status.css")
		doc["bindings"] = statusBindings(nil)
		p.Layout, _ = json.Marshal(doc)
		p.Revision = 1
		api("PUT", "layout", p, nil)
		wait(2)
	}
	run(true)
	run(false)
}
