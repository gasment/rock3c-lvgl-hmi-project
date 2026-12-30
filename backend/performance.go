package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/sys/unix"
)

const (
	captureEntity       = "panel.performance_capture"
	durationEntity      = "panel.performance_duration"
	captureStatusEntity = "panel.performance_status"
	maxCaptureSeconds   = 600
	performanceFile     = "performance.json"
	perfStart           = 1
	perfUpdate          = 2
	perfStop            = 3
	// Sent in the otherwise unused FPS word on START. Legacy renderers
	// ignore it and return only the demand bit in the fourth frame word.
	perfDragV1 = 0x54443401
)

// The clock and session number belong to one renderer socket. Samples never
// enter the action queue. Only the published snapshot is visible to bindings.
type performanceCapture struct {
	conn      net.Conn
	seconds   int
	serial    uint32
	run       *perfRun
	published entity
}

type perfFrame struct {
	Time        uint32 `json:"us"`
	Seq         uint32 `json:"seq"`
	Render      uint32 `json:"render_us"`
	Interval    uint32 `json:"interval_us"`
	Demand      bool   `json:"demand"`
	Active      bool   `json:"active"`
	Missed      uint32 `json:"missed"`
	Gap         bool   `json:"gap"`
	Drag        bool   `json:"drag"`
	PoseChanged bool   `json:"pose_changed"`
	ModelRedraw bool   `json:"model_redraw"`
	DragStart   bool   `json:"drag_start"`
	TouchMoves  uint8  `json:"touch_moves"`
	TouchAgeUS  uint16 `json:"touch_age_us"`
}

// The renderer starts a new segment on a new contact or a pause in raw
// movement. A long flip interval alone can be a stall and must not be cut.
func (f perfFrame) dragInterval(prev perfFrame) bool {
	return prev.Drag && f.Drag && !f.DragStart && !f.Gap && f.Interval > 0
}

type dragStats struct {
	intervals, span, changes, moves uint64
	ageUS, ages                     uint64
}

func (d *dragStats) add(f perfFrame) {
	d.intervals++
	d.span += uint64(f.Interval)
	d.moves += uint64(f.TouchMoves)
	if f.PoseChanged {
		d.changes++
	}
	// Count the newest report once per changed input, excluding unknown
	// and saturated ages. Keep both sentinel values in the raw export.
	if f.TouchMoves != 0 && f.TouchAgeUS != 0 && f.TouchAgeUS != math.MaxUint16 {
		d.ageUS += uint64(f.TouchAgeUS)
		d.ages++
	}
}

func (d dragStats) rate(n uint64) float64 {
	return float64(n) * 1e6 / float64(d.span)
}

type perfRun struct {
	id                           uint32
	state, reason                string
	start                        time.Time
	startUS                      uint64
	seconds                      int
	elapsed                      time.Duration
	heartbeat                    time.Time
	stop                         time.Time
	period, lost                 uint32
	gap                          bool
	frames                       []perfFrame
	sorted, scratch              []uint32
	sum, span, missed, intervals uint64
	fps100                       uint32
	drag                         dragStats
	done                         chan struct{}
}

func (g *gateway) loadPerformance() error {
	p := &g.performance
	p.seconds = 60
	if err := optionalJSON(filepath.Join(g.data, performanceFile), &p.seconds); err != nil {
		return err
	}
	if p.seconds < 1 || p.seconds > maxCaptureSeconds {
		p.seconds = 60
	}
	return nil
}

func (p *performanceCapture) addEntities(out map[string]entity) {
	out[captureEntity] = entity{Attributes: object{"type": "button"}}
	out[durationEntity] = entity{p.seconds, object{"type": "number", "min": 1, "max": maxCaptureSeconds, "step": 1, "unit_of_measurement": "s"}}
	out[captureStatusEntity] = p.published
	if p.run == nil {
		out[captureStatusEntity] = entity{"idle", object{"duration": p.seconds, "frames": 0, "elapsed": 0, "remaining": 0}}
	}
}

func (p *performanceCapture) running() bool { return p.run != nil && p.run.state == "collecting" }

func (g *gateway) performanceCommand(id, action string, data object) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := &g.performance
	switch id {
	case durationEntity:
		n, ok := sensorNumber(data["value"])
		if action != "number.set_value" || !ok || !finite(n) || n < 1 || n > maxCaptureSeconds || n != math.Trunc(n) {
			return errors.New("采集时长须为 1–600 的整数秒")
		}
		if p.seconds == int(n) {
			return nil
		}
		if err := writeJSON(filepath.Join(g.data, performanceFile), int(n)); err != nil {
			return fmt.Errorf("保存采集时长失败 %w", err)
		}
		p.seconds = int(n)
		g.publishLocalLocked(nil, durationEntity)
		return nil
	case captureEntity:
		if action != "button.press" {
			return errors.New("开始性能采集需要 button.press")
		}
	default:
		return errors.New("性能采集状态只读")
	}
	if p.running() {
		return nil
	}
	if p.conn == nil || g.panel.phase != "ready" {
		return errors.New("LVGL 面板尚未就绪")
	}
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return err
	}
	p.serial++
	if p.serial == 0 {
		p.serial++
	}
	now := time.Now()
	r := &perfRun{id: p.serial, state: "collecting", start: now, startUS: uint64(ts.Nano() / 1000), seconds: p.seconds,
		heartbeat: now, done: make(chan struct{}), frames: make([]perfFrame, 0, p.seconds*61)}
	p.run = r
	if !p.send(perfStart) {
		g.endCapture("error", "无法启动渲染采集")
		return errors.New(r.reason)
	}
	g.publishCapture()
	go g.watchPerformance(r)
	return nil
}

// Small fixed commands, with a bounded write deadline even if the child hangs.
// Word 4 is duration (s) for START and display interval (us) for UPDATE.
func (p *performanceCapture) send(op uint32) bool {
	r := p.run
	packet := [9]uint32{r.id, op, uint32(r.startUS), uint32(r.startUS >> 32), uint32(r.seconds), r.fps100, r.percentile(95), uint32(r.missed), r.latest().Render}
	if op == perfStart {
		packet[5] = perfDragV1
	}
	if op == perfUpdate {
		packet[4] = uint32(r.displayInterval()*1000 + 0.5)
	}
	var buf [36]byte
	for i, v := range packet {
		binary.LittleEndian.PutUint32(buf[i*4:], v)
	}
	if p.conn == nil || p.conn.SetWriteDeadline(time.Now().Add(5*time.Millisecond)) != nil {
		return false
	}
	n, err := p.conn.Write(buf[:])
	return err == nil && n == len(buf)
}

func (g *gateway) attachPerformance(conn net.Conn) {
	g.mu.Lock()
	g.performance.conn = conn
	g.mu.Unlock()
	go g.readPerformance(conn)
}

func (g *gateway) detachPerformance(conn net.Conn) {
	conn.Close()
	g.mu.Lock()
	defer g.mu.Unlock()
	p := &g.performance
	if p.conn != conn {
		return
	}
	p.conn = nil
	if p.running() {
		g.endCapture("error", "LVGL 面板采集连接中断")
	}
}

func (g *gateway) watchPerformance(r *perfRun) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-tick.C:
			g.mu.Lock()
			if g.performance.run != r || !g.performance.running() {
				g.mu.Unlock()
				return
			}
			now := time.Now()
			elapsed := now.Sub(r.start)
			// The renderer flushes its tail at the deadline. Allow a bounded ACK
			// window only, never accept frames after the requested duration.
			if elapsed > time.Duration(r.seconds)*time.Second+500*time.Millisecond ||
				(!r.stop.IsZero() && now.Sub(r.stop) > time.Second) || now.Sub(r.heartbeat) > 1500*time.Millisecond {
				g.performance.send(perfStop)
				g.endCapture("error", "渲染采集响应超时")
			} else if elapsed/time.Second > r.elapsed/time.Second && elapsed < time.Duration(r.seconds)*time.Second {
				r.elapsed = elapsed
				g.publishCapture()
			}
			g.mu.Unlock()
		}
	}
}

func (g *gateway) publishCapture() {
	p := &g.performance
	p.published = entity{p.run.state, p.run.metrics(p.run.elapsed)}
	g.publishLocalLocked(nil, captureStatusEntity)
}

func (g *gateway) endCapture(state, reason string) {
	r := g.performance.run
	r.state, r.reason = state, reason
	r.elapsed = min(time.Since(r.start), time.Duration(r.seconds)*time.Second)
	if state == "completed" {
		r.elapsed = time.Duration(r.seconds) * time.Second
	}
	close(r.done)
	g.publishCapture()
}

func (g *gateway) readPerformance(conn net.Conn) {
	defer g.detachPerformance(conn)
	var buf [16 + 32*16 + 1]byte
	for {
		n, err := conn.Read(buf[:])
		if err != nil || n < 16 || n%16 != 0 {
			return
		}
		g.mu.Lock()
		p := &g.performance
		if p.conn == conn && p.running() && binary.LittleEndian.Uint32(buf[:]) == p.run.id {
			r := p.run
			terminal := binary.LittleEndian.Uint32(buf[4:])
			r.heartbeat = time.Now()
			if terminal > 2 || !r.batch(buf[:n]) {
				p.send(perfStop)
				g.endCapture("error", "渲染采样数据无效")
			} else if terminal == 1 {
				g.endCapture("completed", "")
			} else if terminal == 2 {
				g.endCapture("stopped", "")
			} else if n > 16 && r.stop.IsZero() {
				p.send(perfUpdate)
			}
		}
		g.mu.Unlock()
	}
}

// Demand on the preceding frame includes the last transition interval.
// Never infer dropped frames from a timestamp gap on an idle screen.
func (r *perfRun) batch(b []byte) bool {
	u := binary.LittleEndian.Uint32
	r.period = u(b[8:])
	if r.period < 1000000 || r.period > 100000000 || u(b[12:]) < r.lost {
		return false
	}
	if dropped := u(b[12:]); dropped != r.lost {
		r.gap = true
		r.lost = dropped
	}
	var costs [32]uint32
	count := 0
	for b = b[16:]; len(b) > 0; b = b[16:] {
		prev := r.latest()
		flags := u(b[12:])
		f := perfFrame{
			Time: u(b), Seq: u(b[4:]), Render: u(b[8:]), Demand: flags&1 != 0, Gap: r.gap,
			Drag: flags&2 != 0, PoseChanged: flags&4 != 0, ModelRedraw: flags&8 != 0,
			DragStart: flags&16 != 0, TouchMoves: uint8(flags >> 8), TouchAgeUS: uint16(flags >> 16),
		}
		if int(f.Time) >= r.seconds*1000000 || len(r.frames) >= r.seconds*120 || f.Render == 0 ||
			(len(r.frames) > 0 && f.Time <= prev.Time) {
			return false
		}
		if len(r.frames) > 0 && !f.Gap {
			f.Interval = f.Time - prev.Time
			delta := f.Seq - prev.Seq
			if delta == 0 || delta > 100000 {
				return false
			}
			if f.dragInterval(prev) {
				r.drag.add(f)
			}
			if prev.Demand {
				f.Active = true
				f.Missed = delta - 1
				r.missed += uint64(f.Missed)
				r.intervals++
				r.span += uint64(f.Interval)
			}
		}
		r.gap = false
		r.sum += uint64(f.Render)
		costs[count] = f.Render
		count++
		r.frames = append(r.frames, f)
	}
	if r.gap {
		r.fps100 = 0
	} else if len(r.frames) == 0 {
		r.fps100 = r.targetFPS100()
	}
	if count == 0 {
		return true
	}
	// Merge a small sorted batch into reusable buffers. No sorting on API reads.
	slices.Sort(costs[:count])
	dst := r.scratch[:0]
	old := r.sorted
	for _, v := range costs[:count] {
		i, _ := slices.BinarySearch(old, v)
		dst = append(dst, old[:i]...)
		dst = append(dst, v)
		old = old[i:]
	}
	r.scratch, r.sorted = r.sorted, append(dst, old...)
	// Only continuous demand can miss a refresh. An on-demand interval
	// (including a deliberately paced movie) has no outstanding refresh.
	// Keep the observed intervals unchanged for CSV and active_fps.
	var span, n uint64
	last := r.latest().Time
	for i := len(r.frames) - 1; i >= 0 && last-r.frames[i].Time < 1000000; i-- {
		f := r.frames[i]
		if f.Gap || f.Interval == 0 || (!f.Active && f.Interval >= 500000) {
			break
		}
		if f.Active {
			span += uint64(f.Interval)
			n++
		}
	}
	r.fps100 = r.targetFPS100()
	if r.latest().Gap {
		r.fps100 = 0
	} else if span > 0 && r.latest().Active {
		r.fps100 = min(r.fps100, uint32((100000000*n+span/2)/span))
	}
	return true
}

func (r *perfRun) targetFPS100() uint32 {
	if r.period == 0 {
		return 0
	}
	return uint32((100000000000 + uint64(r.period)/2) / uint64(r.period))
}

func (r *perfRun) displayInterval() float64 {
	if r.fps100 == 0 {
		return 0
	}
	if f := r.latest(); f.Active {
		return float64(f.Interval) / 1000
	}
	return float64(r.period) / 1e6
}

func (r *perfRun) latest() perfFrame {
	if len(r.frames) == 0 {
		return perfFrame{}
	}
	return r.frames[len(r.frames)-1]
}

func (r *perfRun) percentile(q int) uint32 {
	if len(r.sorted) == 0 {
		return 0
	}
	return r.sorted[(len(r.sorted)*q-1)/100]
}

func (r *perfRun) metrics(elapsed time.Duration) object {
	f := r.latest()
	sec := min(int(elapsed/time.Second), r.seconds)
	left := 0
	if r.state == "collecting" {
		left = r.seconds - sec
	}
	fps := float64(r.fps100) / 100
	interval := r.displayInterval()
	age := elapsed.Microseconds() - int64(f.Time)
	// Two 250 ms batch periods allow for in-flight samples. Never turn
	// missing telemetry or a pending continuous refresh into idle credit.
	missing := r.state == "error" || r.period == 0 || r.gap || f.Gap ||
		(r.state == "collecting" && !r.heartbeat.IsZero() && r.start.Add(elapsed).Sub(r.heartbeat) >= 750*time.Millisecond)
	idle := !missing && !f.Demand && (len(r.frames) == 0 || age >= 500000)
	stalled := !missing && f.Demand && age >= 500000
	switch {
	case missing:
		fps, interval = 0, 0
	case stalled:
		fps, interval = 0, float64(age)/1000
	case idle:
		fps, interval = float64(r.targetFPS100())/100, float64(r.period)/1e6
	}
	m := object{"duration": r.seconds, "elapsed": sec, "remaining": left, "frames": len(r.frames),
		"missing": missing, "stalled": stalled,
		"fps": fps, "idle": idle, "active_fps": float64(r.intervals) * 1e6 / float64(max(r.span, 1)),
		"intervals": r.intervals, "frame_interval": interval, "raw_interval": float64(f.Interval) / 1000,
		"render": float64(f.Render) / 1000, "render_avg": float64(r.sum) / float64(max(1, len(r.frames))) / 1000,
		"render_p50": float64(r.percentile(50)) / 1000, "render_p95": float64(r.percentile(95)) / 1000,
		"render_p99": float64(r.percentile(99)) / 1000, "render_max": float64(r.percentile(100)) / 1000,
		"missed_vblank": r.missed, "miss_rate": 100 * float64(r.missed) / float64(max(1, r.missed+r.intervals)),
		"budget": float64(r.period) / 1e6, "dropped": r.lost, "error": r.reason,
		"drag_intervals": r.drag.intervals, "drag_avg_fps": nil, "pose_avg_fps": nil,
		"pose_repeat_pct": nil, "touch_age_avg_ms": nil,
		"drag_fps": nil, "pose_fps": nil, "touch_hz": nil}
	if d := r.drag; d.intervals > 0 {
		m["drag_avg_fps"] = d.rate(d.intervals)
		m["pose_avg_fps"] = d.rate(d.changes)
		m["pose_repeat_pct"] = 100 * float64(d.intervals-d.changes) / float64(d.intervals)
		if d.ages > 0 {
			m["touch_age_avg_ms"] = float64(d.ageUS) / float64(d.ages) / 1000
		}
	}
	// Only the latest continuous drag contributes to the live counters.
	// Leave them null between gestures, even if the panel reports idle FPS.
	if r.state == "collecting" && !missing && f.Drag && age < 500000 {
		var live dragStats
		for i := len(r.frames) - 1; i > 0; i-- {
			cur, prev := r.frames[i], r.frames[i-1]
			if f.Time-prev.Time > 1000000 || !cur.dragInterval(prev) {
				break
			}
			live.add(cur)
		}
		if live.intervals > 0 {
			m["drag_fps"] = live.rate(live.intervals)
			m["pose_fps"] = live.rate(live.changes)
			m["touch_hz"] = live.rate(live.moves)
		}
	}
	return m
}
