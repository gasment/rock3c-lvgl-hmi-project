package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func perfPacket(words ...uint32) []byte {
	b := make([]byte, 4*len(words))
	for i, n := range words {
		binary.LittleEndian.PutUint32(b[i*4:], n)
	}
	return b
}

func TestPerformanceIntervals(t *testing.T) {
	r := perfRun{seconds: 60, state: "collecting"}
	if !r.batch(perfPacket(1, 0, 16645000, 0,
		1000, 1, 12000, 1, 17645, 2, 8000, 1, 50935, 4, 19000, 0, 2000000, 121, 11000, 1)) ||
		!r.batch(perfPacket(1, 0, 16645000, 3, 2100000, 127, 7000, 1, 2116645, 128, 13000, 0)) {
		t.Fatal("bad packet")
	}
	m := r.metrics(2200 * time.Millisecond)
	if r.missed != 1 || r.intervals != 3 || !r.frames[4].Gap || r.frames[4].Active || r.lost != 3 ||
		r.percentile(50) != 11000 || r.percentile(95) != 19000 || r.fps100 != 6008 || m["miss_rate"] != float64(25) {
		t.Fatal(r.frames, m)
	}
	if r.batch(perfPacket(1, 0, 16645000, 3, 60000000, 129, 10000, 1)) {
		t.Fatal("accepted expired frame")
	}
}

func TestPerformanceDrag(t *testing.T) {
	r := perfRun{seconds: 10, state: "collecting", startUS: 123}
	const (
		drag    = 2
		start   = drag | 16
		changed = drag | 4 | 8
		one     = 1 << 8
	)
	batch := func(lost uint32, frames ...uint32) {
		t.Helper()
		if !r.batch(perfPacket(append([]uint32{1, 0, 20000000, lost}, frames...)...)) {
			t.Fatal("invalid batch")
		}
	}
	batch(0, 20000, 1, 5000, 0, 40000, 2, 5000, start|one|9000<<16)
	if m := r.metrics(40 * time.Millisecond); m["pose_fps"] != nil || m["pose_avg_fps"] != nil {
		t.Fatal("first pose is only a baseline", m)
	}
	batch(0, 60000, 3, 5000, changed|one|30000<<16,
		80000, 4, 5000, drag|8|2*one|40000<<16, // redraw without a change of view
		100000, 5, 5000, changed|50000<<16, // predicted pose, no new input
		120000, 6, 5000, drag|one|65535<<16)
	m := r.metrics(120 * time.Millisecond)
	if m["drag_fps"] != 50.0 || m["pose_fps"] != 25.0 || m["touch_hz"] != 50.0 ||
		m["drag_intervals"] != uint64(4) || m["pose_repeat_pct"] != 50.0 ||
		m["touch_age_avg_ms"] != 35.0 || r.intervals != 0 || r.missed != 0 || r.latest().Demand {
		t.Fatal(m)
	}
	if m := r.metrics(620 * time.Millisecond); m["drag_fps"] != nil || m["touch_hz"] != nil {
		t.Fatal("stale drag", m)
	}
	batch(0, 200000, 10, 5000, start, 300000, 15, 5000, changed|one) // keep the long render interval
	if m := r.metrics(300 * time.Millisecond); m["drag_intervals"] != uint64(5) ||
		m["drag_fps"] != 10.0 || m["pose_fps"] != 10.0 || m["pose_repeat_pct"] != 40.0 || r.missed != 0 {
		t.Fatal("new drag or long frame", m)
	}
	batch(1, 340000, 17, 5000, changed|one)
	if m := r.metrics(340 * time.Millisecond); m["pose_fps"] != nil || m["drag_intervals"] != uint64(5) {
		t.Fatal("gap bridged", m)
	}
	batch(1, 360000, 18, 5000, drag|one)
	if m := r.metrics(360 * time.Millisecond); m["pose_fps"] != 0.0 || m["pose_avg_fps"] != 15.0 ||
		m["drag_avg_fps"] != 30.0 || m["touch_age_avg_ms"] != 35.0 {
		t.Fatal("repeated pose", m)
	}
	batch(1, 380000, 19, 5000, 1, 400000, 20, 5000, 0)
	if m := r.metrics(400 * time.Millisecond); m["drag_intervals"] != uint64(6) ||
		m["drag_fps"] != nil || m["pose_fps"] != nil || m["touch_hz"] != nil || r.intervals != 1 {
		t.Fatal("drag to conventional demand", m)
	}
	r.state = "completed"
	g := &gateway{}
	g.performance.run = &r
	w := httptest.NewRecorder()
	g.performanceAPI(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Body.String(), `"drag":true,"pose_changed":false,"model_redraw":true,"drag_start":false,"touch_moves":2,"touch_age_us":40000`) {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	g.exportPerformance(w, httptest.NewRequest("GET", "/export?session=123", nil))
	if !strings.Contains(w.Body.String(), "dropped_total,drag,pose_changed,model_redraw,drag_start,touch_moves,touch_age_us\n") ||
		!strings.Contains(w.Body.String(), "80000,4,5000,20000,false,false,0,false,20000000,1,true,false,true,false,2,40000\n") {
		t.Fatal(w.Body.String())
	}
}

func TestPerformanceDragWindow(t *testing.T) {
	r := perfRun{seconds: 10, state: "collecting"}
	for i := uint32(1); i <= 100; i++ {
		flags := uint32(2 | 8 | 1<<8)
		if i <= 50 {
			flags |= 4
		}
		if !r.batch(perfPacket(1, 0, 20000000, 0, i*20000, i, 5000, flags)) {
			t.Fatal("invalid frame")
		}
	}
	if m := r.metrics(2 * time.Second); m["pose_fps"] != 0.0 || m["drag_fps"] != 50.0 ||
		m["drag_intervals"] != uint64(99) || m["touch_age_avg_ms"] != nil {
		t.Fatal(m)
	}
	r.state = "completed"
	if m := r.metrics(2 * time.Second); m["pose_fps"] != nil || m["pose_avg_fps"] == nil {
		t.Fatal("completed capture", m)
	}
}

func TestPerformanceLongCapture(t *testing.T) {
	r := perfRun{seconds: 600}
	for batch := uint32(0); batch < 2400; batch++ {
		words := []uint32{1, 0, 16645000, 0}
		for i := uint32(0); i < 15; i++ {
			j := batch*15 + i
			words = append(words, 1000+j*16645, j+1, 1000+j%100, 1)
		}
		if !r.batch(perfPacket(words...)) {
			t.Fatal(batch)
		}
	}
	if len(r.frames) != 36000 || r.percentile(95) != 1094 || r.percentile(99) != 1098 || r.missed != 0 || r.fps100 != 6008 {
		t.Fatal(r.metrics(600 * time.Second))
	}
	r = perfRun{seconds: 2}
	if !r.batch(perfPacket(1, 0, 16645000, 0, 1000, 1, 9000, 0, 34290, 3, 9000, 0, 67580, 5, 9000, 0)) ||
		r.fps100 != 6008 || r.latest().Interval != 33290 || r.missed != 0 || r.intervals != 0 {
		t.Fatal(r.metrics(time.Second))
	}
}

func TestPerformanceLiveDemand(t *testing.T) {
	r := perfRun{seconds: 60, state: "collecting"}
	check := func(ms int, fps, interval float64, idle, stalled, missing bool) {
		t.Helper()
		m := r.metrics(time.Duration(ms) * time.Millisecond)
		if m["fps"] != fps || m["frame_interval"] != interval || m["idle"] != idle ||
			m["stalled"] != stalled || m["missing"] != missing {
			t.Fatalf("at %d ms: %v", ms, m)
		}
	}
	batch := func(lost uint32, frames ...uint32) {
		t.Helper()
		if !r.batch(perfPacket(append([]uint32{1, 0, 20000000, lost}, frames...)...)) {
			t.Fatal("invalid batch")
		}
	}
	check(0, 0, 0, false, false, true)
	batch(0)
	check(800, 50, 20, true, false, false)
	if len(r.frames) != 0 || r.percentile(95) != 0 {
		t.Fatal("synthetic data in raw samples")
	}
	batch(0, 1000000, 50, 3000, 0, 1400000, 70, 5000, 1)
	check(1400, 50, 20, false, false, false)
	check(2000, 0, 600, false, true, false)
	batch(0, 2020000, 101, 6000, 0)
	check(2020, 1.61, 620, false, false, false)
	check(2600, 50, 20, true, false, false)
	if r.missed != 30 || r.intervals != 1 || r.latest().Interval != 620000 || r.percentile(95) != 6000 {
		t.Fatal("stall or raw statistics lost")
	}
	batch(1)
	check(2700, 0, 0, false, false, true)
	batch(1, 2800000, 140, 3000, 0)
	check(2800, 0, 0, false, false, true)
	batch(1, 3000000, 150, 3000, 0)
	check(3000, 50, 20, false, false, false)
	r.start = time.Now()
	r.heartbeat = r.start.Add(3 * time.Second)
	check(3900, 0, 0, false, false, true)
	r.state = "error"
	check(4000, 0, 0, false, false, true)
}

func TestPerformanceControls(t *testing.T) {
	g := testGateway(t)
	press := func() error { return g.scheduleCommand(t.Context(), captureEntity, "button.press", nil, nil) }
	seconds := func(n any) error {
		return g.scheduleCommand(t.Context(), durationEntity, "number.set_value", object{"value": n}, nil)
	}
	if g.nativeStates()[durationEntity].State != 60 || g.nativeStates()[captureStatusEntity].State != "idle" || press() == nil {
		t.Fatal("offline")
	}
	for _, n := range []any{0, 601, -1, 1.5, "NaN", nil} {
		if seconds(n) == nil {
			t.Fatal(n)
		}
	}
	if seconds(600) != nil || g.localCommand(captureStatusEntity, "text.set_value", nil) == nil {
		t.Fatal("commands")
	}
	g2 := gateway{data: g.data}
	if err := g2.loadPerformance(); err != nil || g2.performance.seconds != 600 {
		t.Fatal("persistence", err)
	}
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	g.panelPhase(0, "ready")
	g.attachPerformance(host)
	defer g.detachPerformance(host)
	if err := press(); err != nil {
		t.Fatal(err)
	}
	if err := seconds(1); err != nil {
		t.Fatal(err)
	}
	if err := press(); err != nil {
		t.Fatal(err)
	}
	state := g.nativeStates()[captureStatusEntity]
	if state.State != "collecting" || state.Attributes["duration"] != 600 {
		t.Fatal(state)
	}
	var msg [36]byte
	if n, err := child.Read(msg[:]); err != nil || n != 36 || binary.LittleEndian.Uint32(msg[16:]) != 600 ||
		binary.LittleEndian.Uint32(msg[20:]) != 0x54443401 {
		t.Fatal(n, err, msg)
	}
	id := binary.LittleEndian.Uint32(msg[:])
	child.Write(perfPacket(id+1, 1, 16645000, 0))
	child.Write(perfPacket(id, 1, 16645000, 0, 20000, 30, 11000, 1, 36645, 31, 9000, 0))
	eventually(t, func() bool { return g.nativeStates()[captureStatusEntity].State == "completed" })
	if g.nativeStates()[captureStatusEntity].Attributes["frames"] != 2 {
		t.Fatal("incorrect frame count")
	}
	if err := press(); err != nil {
		t.Fatal(err)
	}
	child.Close()
	eventually(t, func() bool { return g.nativeStates()[captureStatusEntity].State == "error" })
}

func TestPerformanceWatchdog(t *testing.T) {
	g := testGateway(t)
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	g.panelPhase(0, "ready")
	g.attachPerformance(host)
	defer g.detachPerformance(host)
	if err := g.localCommand(captureEntity, "button.press", nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return g.nativeStates()[captureStatusEntity].State == "error" })
}

func TestPerformanceNative(t *testing.T) {
	bin := os.Getenv("PERF_NATIVE")
	if bin == "" {
		t.Skip("set PERF_NATIVE to tests/performance.c binary")
	}
	g := testGateway(t)
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bin)
	cmd.ExtraFiles = []*os.File{child}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child.Close()
	g.panelPhase(0, "ready")
	g.attachPerformance(host)
	defer func() {
		g.detachPerformance(host)
		if err := cmd.Wait(); err != nil {
			t.Error(err, out.String())
		}
	}()
	if script := os.Getenv("PERF_WEB"); script != "" {
		server := httptest.NewServer(g.routes())
		defer server.Close()
		c := exec.CommandContext(t.Context(), "node", script, server.URL)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		} else {
			t.Log(string(b))
		}
		return
	}
	routes := g.routes()
	g.mu.Lock()
	g.sessions["diagnostic"] = time.Now().Add(time.Hour)
	g.mu.Unlock()
	call := func(method, path, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/system/performance"+path, strings.NewReader(body))
		if code != 401 {
			req.AddCookie(&http.Cookie{Name: adminCookie, Value: "diagnostic"})
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s = %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("GET", "", "", 401)
	var last string
	for i := 0; i < 3; i++ {
		if err := g.localCommand(durationEntity, "number.set_value", object{"value": []int{1, 1, 60}[i]}); err != nil {
			t.Fatal(err)
		}
		if err := g.localCommand(captureEntity, "button.press", nil); err != nil {
			t.Fatal(err)
		}
		var view struct {
			Session string
			Frames  []perfFrame
			From    int
		}
		get := func(query string) {
			t.Helper()
			if err := json.Unmarshal([]byte(call("GET", query, "", 200)), &view); err != nil {
				t.Fatal(err)
			}
		}
		get("")
		if view.Session == "" || view.Session == last {
			t.Fatal("session")
		}
		last = view.Session
		want := "completed"
		if i == 2 {
			call("POST", "/stop", `{"session":"old"}`, 409)
			time.Sleep(130 * time.Millisecond)
			call("POST", "/stop", `{"session":"`+last+`"}`, 202)
			want = "stopped"
		}
		eventually(t, func() bool { return g.nativeStates()[captureStatusEntity].State != "collecting" })
		state := g.nativeStates()[captureStatusEntity]
		if state.State != want || state.Attributes["remaining"] != 0 {
			t.Fatal(state)
		}
		get("")
		n := len(view.Frames)
		if (i == 0 && (n < 45 || state.Attributes["active_fps"].(float64) < 60)) || (i == 1 && n != 0) || (i == 2 && n == 0) {
			t.Fatal(i, n, state)
		}
		if n > 0 {
			get("?from=1&session=" + last)
			if view.From != 1 || len(view.Frames) != n-1 {
				t.Fatal("incremental")
			}
		}
		csv := call("GET", "/export?session="+last, "", 200)
		if strings.Count(csv, "\n") != n+1 {
			t.Fatal(csv)
		}
	}
}
