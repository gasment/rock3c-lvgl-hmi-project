package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const gpioOutputService = "gpio_output"

type pulseSymbol struct {
	Level    string `json:"level"`
	Duration int    `json:"duration_ms"`
	Min      int    `json:"min_ms,omitempty"`
	Max      int    `json:"max_ms,omitempty"`
}

type pulseFeedback struct {
	Precheck string          `json:"precheck,omitempty"`
	Entity   string          `json:"entity"`
	Samples  int             `json:"samples"`
	Interval int             `json:"interval_ms"`
	Timeout  int             `json:"timeout_ms"`
	Retries  int             `json:"retries"`
	Expect   map[string]bool `json:"expect,omitempty"`
}

type pulseConfig struct {
	BeforeMode string                 `json:"idle_before_mode,omitempty"`
	Idle       string                 `json:"idle"`
	Startup    int                    `json:"startup_guard_ms,omitempty"`
	Before     int                    `json:"idle_before_ms,omitempty"`
	After      int                    `json:"idle_after_ms,omitempty"`
	Symbols    map[string]pulseSymbol `json:"symbols"`
	Commands   map[string][]string    `json:"commands"`
	Feedback   *pulseFeedback         `json:"feedback,omitempty"`
}

// Typos in timing limits or in the retry policy must not silently disable them.
func (p *pulseConfig) UnmarshalJSON(raw []byte) error {
	type config pulseConfig
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode((*config)(p))
}

func pulseName(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (e *gpioEntry) validateMode(output bool, inputs []gpioEntry) error {
	if e.Mode == "" || output && e.Mode == "continuous" {
		if e.Pulse != nil {
			return errors.New("请先选择脉冲输出模式")
		}
		return nil
	}
	if !output || e.Mode != "pulse" || e.Pulse == nil {
		return errors.New("输出模式无效或缺少脉冲配置")
	}
	if e.Inverted || e.Restore || e.LastLevel != nil {
		return errors.New("脉冲输出不能反转或恢复上次电平")
	}
	p := e.Pulse
	const budget = int(actionServiceTimeout / time.Millisecond)
	inRange := func(v int) bool { return v >= 0 && v < budget }
	if (p.Idle != "high" && p.Idle != "low") || !inRange(p.Startup) || !inRange(p.Before) || !inRange(p.After) {
		return errors.New("请配置空闲电平 high/low 和有效的毫秒时长")
	}
	if p.BeforeMode != "" && p.BeforeMode != "fixed" && p.BeforeMode != "remaining" {
		return errors.New("idle_before_mode 必须为 fixed 或 remaining")
	}
	if len(p.Commands) == 0 {
		return errors.New("请至少配置一条命令")
	}
	for name, s := range p.Symbols {
		if !pulseName(name) || s.Level != "high" && s.Level != "low" || !inRange(s.Duration) || s.Duration == 0 ||
			s.Min < 0 || s.Min > s.Duration || !inRange(s.Max) || s.Max != 0 && s.Max < s.Duration {
			return fmt.Errorf("脉冲片段 %q 的名称、电平、时长或容差无效", name)
		}
	}
	var check, retries int
	if f := p.Feedback; f != nil {
		if f.Precheck != "" && f.Precheck != "always" && f.Precheck != "auto" {
			return errors.New("feedback.precheck 必须为 always 或 auto")
		}
		found := false
		for _, in := range inputs {
			if (gpioSpec{in, false}).id() == f.Entity {
				found = true
				break
			}
		}
		if !found {
			return errors.New("feedback.entity 必须引用已配置的 GPIO 输入")
		}
		if f.Samples == 0 {
			f.Samples = 5
		}
		if f.Interval == 0 {
			f.Interval = 5
		}
		if f.Timeout == 0 {
			f.Timeout = 300
		}
		if !inRange(f.Samples) || !inRange(f.Interval) || !inRange(f.Timeout) || (f.Samples-1)*f.Interval >= f.Timeout ||
			f.Retries < 0 || f.Retries > 10 {
			return errors.New("反馈采样窗口必须小于超时，retries 须在 0 到 10 之间")
		}
		for name := range f.Expect {
			if p.Commands[name] == nil || name == "turn_on" || name == "turn_off" || name == "toggle" {
				return fmt.Errorf("feedback.expect 只能指定已有的自定义命令，检查 %q", name)
			}
		}
		check, retries = f.Timeout, f.Retries
	}
	for name, seq := range p.Commands {
		if !pulseName(name) || len(seq) == 0 {
			return fmt.Errorf("命令 %q 名称或序列为空", name)
		}
		total := p.Before + p.After
		for _, k := range seq {
			s, ok := p.Symbols[k]
			if !ok {
				return fmt.Errorf("命令 %q 引用未知片段 %q", name, k)
			}
			total += s.Duration
			if total >= budget {
				break
			}
		}
		attempts := 1
		if _, known := p.expected(name, false); known {
			attempts += retries
		}
		if p.Startup+attempts*(total+2*check) >= budget {
			return fmt.Errorf("命令 %q 含反馈和重试的时间预算须小于 %d ms", name, budget)
		}
	}
	return nil
}

func (p *pulseConfig) expected(name string, before bool) (bool, bool) {
	switch name {
	case "turn_on":
		return true, true
	case "turn_off":
		return false, true
	case "toggle":
		return !before, true
	}
	if p.Feedback == nil {
		return false, false
	}
	v, ok := p.Feedback.Expect[name]
	return v, ok
}

type pulseStatus struct {
	Timing      object `json:"last_timing,omitempty"`
	Busy        bool   `json:"busy"`
	Command     string `json:"last_command,omitempty"`
	Result      string `json:"last_result,omitempty"`
	Error       string `json:"last_error,omitempty"`
	Attempts    int    `json:"attempts"`
	Duration    int64  `json:"last_duration_ms"`
	TimingError bool   `json:"timing_error"`
}

type pulseRuntime struct {
	pulseStatus
	// Earliest time that counts toward the next preamble. Written only
	// by the line owner, after reserving the mandatory post-frame gap.
	idleFrom  time.Time
	ready     time.Time
	done      chan struct{}
	feedback  *gpioLine
	sequences map[string][]pulseSymbol
}

func msPulse(n int) time.Duration { return time.Duration(n) * time.Millisecond }

func (l *gpioLine) initPulse(lines []*gpioLine, prev *gpioLine) {
	p := l.Pulse
	r := &pulseRuntime{ready: time.Now().Add(msPulse(p.Startup)), sequences: map[string][]pulseSymbol{}}
	if p.BeforeMode == "remaining" && l.port != nil && l.err == "" && l.high == (p.Idle == "high") {
		r.idleFrom = time.Now()
	}
	if prev != nil && prev.pulses != nil && prev.port != nil && prev.Pulse.Idle == p.Idle && prev.Pulse.Startup == p.Startup && prev.err == "" {
		r.ready = prev.pulses.ready
		if !r.idleFrom.IsZero() && !prev.pulses.idleFrom.IsZero() {
			r.idleFrom = prev.pulses.idleFrom
		}
		r.pulseStatus = prev.pulses.pulseStatus
	}
	for name, seq := range p.Commands {
		steps := make([]pulseSymbol, len(seq))
		for i, k := range seq {
			steps[i] = p.Symbols[k]
		}
		r.sequences[name] = steps
	}
	if p.Feedback != nil {
		for _, in := range lines {
			if !in.output && in.id() == p.Feedback.Entity {
				r.feedback = in
				break
			}
		}
	}
	l.pulses = r
}

func (r *pulseRuntime) attributes(a object) {
	if r.feedback != nil {
		a["feedback_entity"] = r.feedback.id()
	}
	a["busy"], a["last_command"], a["last_result"] = r.Busy, r.Command, r.Result
	a["attempts"], a["last_duration_ms"], a["timing_error"] = r.Attempts, r.Duration, r.TimingError
	if r.Timing != nil {
		a["last_timing"] = r.Timing
	}
	if r.Error != "" {
		a["last_error"] = r.Error
	}
}

func waitPulse(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// Accumulate times privately. Only the completed command is published, never
// individual edges. Retain the last frame (including a failing symbol).
type pulseTimings struct {
	guard, wait, saved, precheck, feedback time.Duration
	prechecks                              int
	sequence                               string
	widths                                 []time.Duration
}

func (d *pulseTimings) snapshot(p *pulseConfig) object {
	const limit = 64
	n := len(d.widths)
	parts := make([]object, 0, min(n, limit))
	for i, width := range d.widths {
		if i >= limit-1 && i != n-1 {
			continue
		}
		key := p.Commands[d.sequence][i]
		s := p.Symbols[key]
		parts = append(parts, object{"index": i + 1, "symbol": key, "level": s.Level,
			"target_ms": s.Duration, "min_ms": s.Min, "max_ms": s.Max, "actual_us": width.Microseconds(),
			"out_of_range": outsidePulse(s, width)})
	}
	return object{"guard_us": d.guard.Microseconds(), "idle_wait_us": d.wait.Microseconds(),
		"idle_saved_us": d.saved.Microseconds(), "precheck_us": d.precheck.Microseconds(),
		"prechecks": d.prechecks, "feedback_us": d.feedback.Microseconds(),
		"sequence": d.sequence, "count": n, "segments": parts}
}

func outsidePulse(s pulseSymbol, width time.Duration) bool {
	return width < msPulse(s.Min) || s.Max > 0 && width > msPulse(s.Max)
}

func (l *gpioLine) preparePulse(ctx context.Context, d *pulseTimings) error {
	p, r := l.Pulse, l.pulses
	idle := p.Idle == "high"
	from := r.idleFrom
	r.idleFrom = time.Time{}
	if p.BeforeMode == "remaining" && !from.IsZero() {
		if high, err := l.port.read(); err != nil || high != idle {
			from = time.Time{}
		}
	}
	if err := l.port.write(idle); err != nil {
		return err
	}
	start := time.Now()
	wait := msPulse(p.Before)
	if p.BeforeMode == "remaining" && !from.IsZero() {
		saved := min(wait, max(0, start.Sub(from)))
		d.saved += saved
		wait -= saved
	}
	err := waitPulse(ctx, wait)
	d.wait += time.Since(start)
	return err
}

// Once the first edge has been issued, cancellation must not truncate a symbol
// into another valid code. No allocation or event publication between edges.
// Measure conservatively from just before one write through the next write.
func (l *gpioLine) transmit(key string, d *pulseTimings) (timing bool, err error) {
	seq := l.pulses.sequences[key]
	d.sequence = key
	d.widths = make([]time.Duration, 0, len(seq))
	var start time.Time
	active := 0
	for i, s := range seq {
		next := time.Now()
		err = l.port.write(s.Level == "high")
		if i > 0 {
			width := time.Since(start)
			d.widths = append(d.widths, width)
			if outsidePulse(seq[i-1], width) {
				timing = true
				break
			}
		}
		if err != nil {
			break
		}
		start = next
		active = i + 1
		time.Sleep(msPulse(s.Duration))
		if outsidePulse(s, time.Since(start)) {
			timing = true
			break
		}
	}
	idleErr := l.port.write(l.Pulse.Idle == "high")
	end := time.Now()
	if active > len(d.widths) {
		width := end.Sub(start)
		d.widths = append(d.widths, width)
		timing = timing || outsidePulse(seq[active-1], width)
	}
	time.Sleep(msPulse(l.Pulse.After))
	if idleErr != nil {
		err = errors.Join(err, fmt.Errorf("恢复空闲电平失败：%w", idleErr))
	}
	if timing {
		err = errors.Join(err, fmt.Errorf("第 %d 段时长 %v 超出容差", len(d.widths), d.widths[len(d.widths)-1]))
	}
	if err == nil && l.Pulse.BeforeMode == "remaining" {
		l.pulses.idleFrom = end.Add(msPulse(l.Pulse.After))
	}
	return timing, err
}

// Read the held input directly. Publish only a stable level, including a
// stable mismatch at the deadline. Unstable/failed samples never authorize retries.
func (g *gateway) pulseRead(ctx context.Context, l *gpioLine, want *bool) (bool, error) {
	in, f := l.pulses.feedback, l.Pulse.Feedback
	deadline := time.Now().Add(msPulse(f.Timeout))
	var high bool
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		g.gpio.mu.Lock()
		v, err := in.port.read()
		if err != nil {
			in.err, in.pending = err.Error(), true
			g.publishGPIO()
			g.gpio.mu.Unlock()
			return false, fmt.Errorf("反馈读取失败：%w", err)
		}
		if v != high {
			high = v
			count = 0
		}
		count++
		active := high != in.Inverted
		remaining := time.Until(deadline)
		if count >= f.Samples && (want == nil || *want == active || remaining <= 0) {
			if in.high != high || in.err != "" || in.pending {
				in.high, in.err, in.pending = high, "", false
				g.publishGPIO()
			}
			g.gpio.mu.Unlock()
			return active, nil
		}
		if remaining <= 0 {
			in.err, in.pending = "脉冲反馈未稳定", true
			g.publishGPIO()
			g.gpio.mu.Unlock()
			return false, errors.New("脉冲反馈未稳定")
		}
		g.gpio.mu.Unlock()
		if err := waitPulse(ctx, min(remaining, msPulse(f.Interval))); err != nil {
			return false, err
		}
	}
}

func (g *gateway) sendPulse(ctx context.Context, l *gpioLine, name string, result *pulseStatus) error {
	p, r := l.Pulse, l.pulses
	var d pulseTimings
	defer func() { result.Timing = d.snapshot(p) }()
	start := time.Now()
	err := waitPulse(ctx, time.Until(r.ready))
	d.guard = time.Since(start)
	if err != nil {
		return err
	}
	target, known := p.expected(name, false)
	for {
		if err := l.preparePulse(ctx, &d); err != nil {
			return err
		}
		if f := p.Feedback; f != nil {
			check := f.Precheck != "auto" || name == "toggle" || result.Attempts > 0
			if !check {
				g.gpio.mu.Lock()
				check = r.feedback.pending || r.feedback.err != ""
				g.gpio.mu.Unlock()
			}
			if check {
				start = time.Now()
				before, err := g.pulseRead(ctx, l, nil)
				d.precheck += time.Since(start)
				d.prechecks++
				if err != nil {
					return err
				}
				if result.Attempts == 0 {
					target, known = p.expected(name, before)
				} else if before == target {
					return nil // late confirmation, never flip it back
				}
			}
		}
		key := name
		if key == "toggle" && known && (r.sequences[key] == nil ||
			result.Attempts > 0 && p.Feedback != nil && p.Feedback.Precheck == "auto") {
			key = "turn_off"
			if target {
				key = "turn_on"
			}
		}
		seq := r.sequences[key]
		if seq == nil {
			return fmt.Errorf("未配置脉冲命令 %q", key)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result.Attempts++
		timing, err := l.transmit(key, &d)
		result.TimingError = timing
		if err != nil {
			return err
		}
		if p.Feedback == nil {
			return ctx.Err()
		}
		var want *bool
		if known {
			want = &target
		}
		start = time.Now()
		actual, err := g.pulseRead(ctx, l, want)
		d.feedback += time.Since(start)
		if err != nil || !known {
			return err
		}
		if actual == target {
			return nil
		}
		if result.Attempts > p.Feedback.Retries {
			return fmt.Errorf("反馈超时，期望 %t，实际 %t，共发送 %d 次", target, actual, result.Attempts)
		}
	}
}

// All entry points (including native switch commands) reserve the same line.
// Called with gpio.mu held, releases it until the request finishes.
func (g *gateway) runPulse(ctx context.Context, l *gpioLine, action, name string) error {
	r := l.pulses
	switch action {
	case "switch.turn_on", "switch.turn_off":
		name = strings.TrimPrefix(action, "switch.")
	case "switch.toggle", "toggle":
		name = "toggle"
	case gpioOutputService:
	default:
		return errors.New("脉冲模式只能执行已配置的命令")
	}
	if r.sequences[name] == nil && !(name == "toggle" && r.feedback != nil && (r.sequences["turn_on"] != nil || r.sequences["turn_off"] != nil)) {
		return fmt.Errorf("未配置脉冲命令 %q", name)
	}
	for r.done != nil {
		done := r.done
		g.gpio.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-done:
		}
		g.gpio.mu.Lock()
		if g.gpio.closing || !g.gpio.containsLine(l) {
			return errors.New("GPIO 设置已变化，请重新执行")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.Pulse.Feedback != nil {
		if r.feedback == nil || r.feedback.port == nil {
			return errors.New("GPIO 反馈未就绪")
		}
		r.feedback.confirming++
	}
	r.done = make(chan struct{})
	result := pulseStatus{Command: name, Busy: true, Result: "running"}
	r.pulseStatus = result
	g.publishGPIO()
	g.gpio.mu.Unlock()

	start := time.Now()
	err := g.sendPulse(ctx, l, name, &result)
	high, readErr := l.port.read()
	if readErr == nil && high != (l.Pulse.Idle == "high") {
		readErr = errors.New("GPIO 输出未回到空闲电平")
	}
	err = errors.Join(err, readErr)
	if err != nil {
		r.idleFrom = time.Time{}
	}
	result.Busy = false
	result.Duration = time.Since(start).Milliseconds()
	result.Result = "success"
	if err != nil {
		result.Result = "failed"
		result.Error = err.Error()
	}

	g.gpio.mu.Lock()
	l.high, l.err = high, ""
	if readErr != nil {
		l.err = readErr.Error()
	}
	if r.feedback != nil {
		r.feedback.confirming--
	}
	r.pulseStatus = result
	close(r.done)
	r.done = nil
	g.publishGPIO()
	return err
}

func (r *gpioRuntime) containsLine(want *gpioLine) bool {
	for _, line := range r.lines {
		if line == want {
			return true
		}
	}
	return false
}
