package main

import (
	"bufio"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

func (g *gateway) performanceAPI(w http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	from, _ := strconv.Atoi(query.Get("from"))
	g.mu.Lock()
	p := &g.performance
	result := object{"seconds": p.seconds, "ready": p.conn != nil && g.panel.phase == "ready", "state": "idle"}
	if r := p.run; r != nil {
		elapsed := r.elapsed
		if p.running() {
			elapsed = min(time.Since(r.start), time.Duration(r.seconds)*time.Second)
		}
		if from < 0 || from > len(r.frames) || query.Get("session") != strconv.FormatUint(r.startUS, 10) {
			from = 0
		}
		result["session"] = strconv.FormatUint(r.startUS, 10)
		result["state"] = r.state
		result["metrics"] = r.metrics(elapsed)
		result["elapsed_ms"] = elapsed.Milliseconds()
		result["from"] = from
		result["stopping"] = !r.stop.IsZero() && p.running()
		// Frames are immutable after append, so a snapshot can be encoded outside g.mu.
		result["frames"] = r.frames[from:]
	}
	g.mu.Unlock()
	jsonResponse(w, 200, result)
}

func (g *gateway) stopPerformance(w http.ResponseWriter, req *http.Request) {
	var cmd struct{ Session string }
	if !decode(w, req, &cmd) {
		return
	}
	g.mu.Lock()
	p := &g.performance
	if !p.running() || cmd.Session != strconv.FormatUint(p.run.startUS, 10) {
		g.mu.Unlock()
		failure(w, 409, "采集已结束或已切换，请刷新状态")
		return
	}
	if p.run.stop.IsZero() {
		p.run.stop = time.Now()
		if !p.send(perfStop) {
			g.endCapture("error", "无法通知面板停止采集")
			g.mu.Unlock()
			failure(w, 503, "渲染采集通道异常")
			return
		}
	}
	g.mu.Unlock()
	jsonResponse(w, 202, object{"ok": true})
}

func (g *gateway) exportPerformance(w http.ResponseWriter, req *http.Request) {
	g.mu.Lock()
	r := g.performance.run
	if r == nil || g.performance.running() || req.URL.Query().Get("session") != strconv.FormatUint(r.startUS, 10) {
		g.mu.Unlock()
		failure(w, 409, "请在本次采集结束后导出")
		return
	}
	prefix := g.deviceInfo.DeviceID
	if prefix != "" {
		prefix += "-"
	}
	g.mu.Unlock()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%sperformance-%s.csv", prefix, r.start.Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	out := bufio.NewWriter(w)
	defer out.Flush()
	fmt.Fprintln(out, "elapsed_us,vblank_seq,render_us,interval_us,continuous_next,active_interval,missed_vblank,gap_before,budget_ns,dropped_total,drag,pose_changed,model_redraw,drag_start,touch_moves,touch_age_us")
	for _, f := range r.frames {
		if _, err := fmt.Fprintf(out, "%d,%d,%d,%d,%t,%t,%d,%t,%d,%d,%t,%t,%t,%t,%d,%d\n",
			f.Time, f.Seq, f.Render, f.Interval, f.Demand, f.Active, f.Missed, f.Gap, r.period, r.lost,
			f.Drag, f.PoseChanged, f.ModelRedraw, f.DragStart, f.TouchMoves, f.TouchAgeUS); err != nil {
			return
		}
	}
}
