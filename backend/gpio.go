package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const gpioSettingsFile = "gpio.json"

type gpioBias string

const (
	gpioBiasDefault  gpioBias = "default"
	gpioBiasUp       gpioBias = "pull_up"
	gpioBiasDown     gpioBias = "pull_down"
	gpioBiasDisabled gpioBias = "disabled"
)

type gpioEntry struct {
	Mode      string       `json:"mode,omitempty"`
	Pulse     *pulseConfig `json:"pulse,omitempty"`
	GPIO      int          `json:"gpio"`
	Name      string       `json:"name"`
	Bias      gpioBias     `json:"bias,omitempty"`
	Inverted  bool         `json:"inverted,omitempty"`
	Restore   bool         `json:"restore,omitempty"`
	LastLevel *bool        `json:"last_level,omitempty"`
}

func (e *gpioEntry) UnmarshalJSON(raw []byte) error {
	type plain gpioEntry
	var input struct {
		plain
		GPIO *int `json:"gpio"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	if input.GPIO == nil {
		return errors.New("请填写 GPIO 编号")
	}
	*e = gpioEntry(input.plain)
	e.GPIO = *input.GPIO
	return nil
}

type gpioSettings struct {
	Inputs  []gpioEntry `json:"inputs"`
	Outputs []gpioEntry `json:"outputs"`
}

func (s *gpioSettings) validate() error {
	used := make(map[int]bool)
	for direction, entries := range [][]gpioEntry{s.Inputs, s.Outputs} {
		for i := range entries {
			entry := &entries[i]
			if entry.GPIO < 0 || entry.GPIO > maxGPIO {
				return fmt.Errorf("GPIO 编号须在 0 到 %d 之间", maxGPIO)
			}
			if used[entry.GPIO] {
				return fmt.Errorf("GPIO %d 已配置，同一引脚只能使用一次", entry.GPIO)
			}
			used[entry.GPIO] = true
			if err := entry.validateMode(direction == 1, s.Inputs); err != nil {
				return fmt.Errorf("GPIO %d：%w", entry.GPIO, err)
			}
			if direction == 0 {
				switch entry.Bias {
				case "":
					entry.Bias = gpioBiasDefault
				case gpioBiasDefault, gpioBiasUp, gpioBiasDown, gpioBiasDisabled:
				default:
					return fmt.Errorf("GPIO %d 的内部上下拉配置无效", entry.GPIO)
				}
			} else if entry.Bias != "" {
				return fmt.Errorf("GPIO %d 仅输入模式支持内部上下拉", entry.GPIO)
			}
			entry.Name = strings.TrimSpace(entry.Name)
			if entry.Name == "" || utf8.RuneCountInString(entry.Name) > 80 {
				return fmt.Errorf("GPIO %d 的条目名称须为 1 到 80 个字符", entry.GPIO)
			}
		}
	}
	return nil
}

type gpioSpec struct {
	gpioEntry
	output bool
}

func (s gpioSettings) specs() []gpioSpec {
	all := make([]gpioSpec, 0, len(s.Inputs)+len(s.Outputs))
	for _, input := range s.Inputs {
		input.Restore, input.LastLevel = false, nil
		all = append(all, gpioSpec{input, false})
	}
	for _, output := range s.Outputs {
		all = append(all, gpioSpec{output, true})
	}
	return all
}

func (s gpioSpec) id() string {
	direction := "input"
	if s.output {
		direction = "output"
	}
	return "panel." + direction + "_gpio" + strconv.Itoa(s.GPIO)
}

type gpioLine struct {
	gpioSpec
	pulses     *pulseRuntime
	confirming int
	port       gpioPort
	high       bool
	err        string
	pending    bool // A timed-out input needs another stable window before publication.
}

// GPIO reads, restore values and rollback always use physical levels.
// Only the entity boundary and explicit on/off commands apply inversion.
func (l *gpioLine) entityState() any {
	if l.port == nil || l.err != "" {
		return "unavailable"
	}
	if l.pulses != nil {
		if l.pulses.feedback == nil {
			return "unknown"
		}
		active, ok := l.pulses.feedback.entityState().(bool)
		if !ok {
			return "unavailable"
		}
		if active {
			return "on"
		}
		return "off"
	}
	active := l.high != l.Inverted
	if !l.output {
		return active
	}
	if active {
		return "on"
	}
	return "off"
}

func (l *gpioLine) sample() bool {
	high, err := l.port.read()
	previousHigh, previousErr := l.high, l.err
	if err != nil {
		l.err = err.Error()
	} else {
		l.high, l.err = high, ""
	}
	return previousHigh != l.high || previousErr != l.err
}

const (
	gpioSettleDelay   = 20 * time.Millisecond
	gpioSampleGap     = 5 * time.Millisecond
	gpioStableCount   = 3
	gpioSettleTimeout = 200 * time.Millisecond
)

// All inputs share one deadline. Keep sampling even the early finishers:
// a slower neighbour must not leave a stale level in the initial snapshot.
func settleGPIOInputs(lines []*gpioLine, initial bool) bool {
	if len(lines) == 0 {
		return false
	}
	type reading struct {
		high  bool
		count int
		err   error
	}
	readings := make([]reading, len(lines))
	deadline := time.Now().Add(gpioSettleTimeout)
	if initial {
		time.Sleep(gpioSettleDelay)
	}
	for round := 0; !time.Now().After(deadline); round++ {
		ready := true
		for i, line := range lines {
			r := &readings[i]
			high, err := line.port.read()
			r.err = err
			switch {
			case err != nil:
				r.count = 0
			case r.count == 0 || high != r.high:
				r.high, r.count = high, 1
			default:
				r.count++
			}
			ready = ready && r.count >= gpioStableCount
		}
		// On recovery, try just one short burst per normal poll.
		if ready || (!initial && round+1 >= gpioStableCount) {
			break
		}
		remaining := time.Until(deadline)
		if remaining < gpioSampleGap {
			break
		}
		time.Sleep(gpioSampleGap)
	}
	changed := false
	for i, line := range lines {
		prevHigh, prevErr := line.high, line.err
		r := readings[i]
		line.pending = r.count < gpioStableCount
		switch {
		case !line.pending:
			line.high, line.err = r.high, ""
		case r.err != nil:
			line.err = r.err.Error()
		default:
			line.err = "GPIO 输入电平暂未稳定"
		}
		changed = changed || prevHigh != line.high || prevErr != line.err
	}
	return changed
}

func (l *gpioLine) release() {
	if l.port != nil {
		l.port.close()
		l.port = nil
	}
}

type gpioRuntime struct {
	closing      bool
	mu           sync.Mutex
	lines        []*gpioLine
	wake         chan struct{}
	open         func(int, bool, bool, gpioBias) (gpioPort, error)
	store        *gpioFDStore
	exchangeBias func(int, gpioBias) (gpioBias, error)
}

func (g *gateway) loadGPIO() error {
	g.gpio.wake = make(chan struct{}, 1)
	g.gpio.open = openGPIO
	g.gpio.exchangeBias = exchangeGPIOBias
	var settings gpioSettings
	if err := optionalJSON(filepath.Join(g.data, gpioSettingsFile), &settings); err != nil {
		return err
	}
	if err := settings.validate(); err != nil {
		return err
	}
	if g.gpio.store != nil {
		g.gpio.store.discardUnused(settings.specs())
	}
	return g.applyGPIO(settings, false)
}

// applyGPIO is called during startup or with the GPIO lock held.
func (g *gateway) applyGPIO(settings gpioSettings, save bool) (err error) {
	if g.gpio.closing {
		return errors.New("GPIO 服务正在关闭")
	}
	old := make(map[int]*gpioLine, len(g.gpio.lines))
	for _, line := range g.gpio.lines {
		if line.pulses != nil && line.pulses.done != nil {
			return fmt.Errorf("GPIO %d 正在执行脉冲，请稍后保存", line.GPIO)
		}
		old[line.GPIO] = line
	}
	var acquired, changed []*gpioLine
	// Undo physical changes while the input requests are still held. In
	// particular, requesting "default" again cannot restore a previous pull.
	var priorBias []gpioEntry
	defer func() {
		if err == nil {
			return
		}
		var restoredInputs []*gpioLine
		restoreFailed := false
		for _, entry := range priorBias {
			if _, restoreErr := g.gpio.exchangeBias(entry.GPIO, entry.Bias); restoreErr != nil {
				msg := fmt.Sprintf("恢复 GPIO %d 内部上下拉失败：%v", entry.GPIO, restoreErr)
				err = errors.Join(err, errors.New(msg))
				if prev := old[entry.GPIO]; prev != nil && !prev.output {
					prev.release()
					prev.err = msg
					restoreFailed = true
				}
			}
		}
		for _, line := range changed {
			if line.port == nil {
				continue
			}
			if restoreErr := line.port.configure(line.output, line.high, line.Bias); restoreErr != nil {
				line.release()
				line.err = fmt.Sprintf("恢复 GPIO %d 原设置失败：%v", line.GPIO, restoreErr)
				err = errors.Join(err, errors.New(line.err))
				restoreFailed = true
			} else if !line.output {
				restoredInputs = append(restoredInputs, line)
			}
		}
		settleGPIOInputs(restoredInputs, true)
		for _, line := range acquired {
			line.release()
		}
		g.gpio.store.sync(g.gpio.lines)
		if restoreFailed || len(restoredInputs) > 0 {
			g.publishGPIO()
		}
	}()

	var next []*gpioLine
	for _, spec := range settings.specs() {
		previous := old[spec.GPIO]
		if !spec.Restore || save {
			spec.LastLevel = nil
		}
		if save && spec.output && spec.Restore && previous != nil && previous.output && previous.Restore {
			spec.LastLevel = previous.LastLevel
		}
		line := &gpioLine{gpioSpec: spec}
		if previous != nil && previous.port != nil {
			line.port, line.high, line.err, line.pending = previous.port, previous.high, previous.err, previous.pending
		} else {
			high := spec.Restore && spec.LastLevel != nil && *spec.LastLevel
			if spec.Pulse != nil {
				high = spec.Pulse.Idle == "high"
			}
			port := g.gpio.store.take(spec.GPIO)
			var openErr error
			if port == nil {
				port, openErr = g.gpio.open(spec.GPIO, spec.output, high, spec.Bias)
			}
			if openErr != nil {
				if save {
					return openErr
				}
				line.err = openErr.Error()
			} else {
				line.port = port
				if line.output {
					line.sample()
				}
				acquired = append(acquired, line)
				if save && line.err != "" {
					return fmt.Errorf("读取 GPIO %d：%s", line.GPIO, line.err)
				}
			}
		}
		next = append(next, line)
	}
	for _, line := range next {
		previous := old[line.GPIO]
		idleHigh := line.Pulse != nil && line.Pulse.Idle == "high"
		changeIdle := line.Pulse != nil && (previous == nil || previous.Pulse == nil || previous.Pulse.Idle != line.Pulse.Idle || line.err != "" || line.high != idleHigh)
		if previous == nil || previous.port == nil || (!changeIdle && previous.output == line.output && previous.Bias == line.Bias) {
			continue
		}
		// A held output request must never be handed to the next process after
		// its direction has changed. A failed edit registers the old output again.
		if err := g.gpio.store.remove(line.GPIO); err != nil {
			return err
		}
		if previous.pulses != nil {
			// A direction/level change can break continuity even on rollback.
			previous.pulses.idleFrom = time.Time{}
		}
		if err := line.port.configure(line.output, idleHigh, line.Bias); err != nil {
			return fmt.Errorf("设置 GPIO %d 方向或内部上下拉：%w", line.GPIO, err)
		}
		changed = append(changed, previous)
		if line.output {
			line.pending = false
			line.sample()
			if line.err != "" {
				return fmt.Errorf("读取 GPIO %d：%s", line.GPIO, line.err)
			}
		}
	}
	var settling []*gpioLine
	for _, line := range next {
		if line.output || line.port == nil {
			continue
		}
		if prev := old[line.GPIO]; prev != nil && prev.port != nil && !prev.output && prev.Bias == line.Bias {
			continue
		}
		if line.Bias != "" && line.Bias != gpioBiasDefault {
			prior, applyErr := g.gpio.exchangeBias(line.GPIO, line.Bias)
			if applyErr != nil {
				problem := fmt.Errorf("GPIO %d 内部上下拉未生效：%w", line.GPIO, applyErr)
				if save {
					return problem
				}
				line.release()
				line.err = problem.Error()
				continue
			}
			if prior != line.Bias {
				priorBias = append(priorBias, gpioEntry{GPIO: line.GPIO, Bias: prior})
			}
		}
		settling = append(settling, line)
	}
	settleGPIOInputs(settling, true)
	for _, line := range next {
		if line.Pulse != nil {
			line.initPulse(next, old[line.GPIO])
		}
	}
	if save {
		for _, line := range next {
			if line.output && line.Restore && line.port != nil && line.err == "" {
				level := line.high
				line.LastLevel = &level
			}
		}
		if err := g.persistGPIO(next); err != nil {
			return err
		}
	}
	for _, line := range next {
		delete(old, line.GPIO)
	}
	g.gpio.store.sync(next)
	for _, removed := range old {
		removed.release()
	}
	g.gpio.lines = next
	g.publishGPIO()
	signalUpdate(g.gpio.wake)
	return nil
}

func (g *gateway) persistGPIO(lines []*gpioLine) error {
	settings := gpioSettings{Inputs: []gpioEntry{}, Outputs: []gpioEntry{}}
	for _, line := range lines {
		if line.output {
			settings.Outputs = append(settings.Outputs, line.gpioEntry)
		} else {
			settings.Inputs = append(settings.Inputs, line.gpioEntry)
		}
	}
	if err := writeJSON(filepath.Join(g.data, gpioSettingsFile), settings); err != nil {
		return fmt.Errorf("无法保存 GPIO 设置：%w", err)
	}
	return nil
}

// publishGPIO is called with the GPIO lock held after startup.
func (g *gateway) publishGPIO() {
	values := make(map[string]entity, len(g.gpio.lines))
	for _, line := range g.gpio.lines {
		status := object{"friendly_name": line.Name, "gpio": line.GPIO, "inverted": line.Inverted}
		if !line.output {
			status["bias"] = string(line.Bias)
		} else if line.pulses != nil {
			delete(status, "inverted")
			status["mode"] = "pulse"
			line.pulses.attributes(status)
		} else {
			status["mode"] = "continuous"
		}
		if line.err != "" {
			status["error"] = line.err
		}
		if line.port != nil && line.err == "" {
			status["level"] = line.high
		}
		values[line.id()] = entity{line.entityState(), status}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for id := range g.gpioEntities {
		if _, ok := values[id]; !ok {
			g.history.forget(id)
			g.assistant.refresh()
		}
	}
	for id, v := range values {
		if g.gpioEntities[id].Attributes["friendly_name"] != v.Attributes["friendly_name"] || g.gpioEntities[id].Attributes["feedback_entity"] != v.Attributes["feedback_entity"] {
			g.assistant.refresh()
			break
		}
	}
	g.gpioEntities = values
	g.publishLocalLocked(values)
}

func (g *gateway) sampleGPIO(_ context.Context, _ time.Time) time.Duration {
	g.gpio.mu.Lock()
	defer g.gpio.mu.Unlock()
	inputs, changed := false, false
	var retry []*gpioLine
	for _, line := range g.gpio.lines {
		if line.output || line.port == nil {
			continue
		}
		inputs = true
		if line.confirming > 0 {
			continue
		}
		if line.pending {
			retry = append(retry, line)
			continue
		}
		if line.sample() {
			line.pending = line.err != ""
			changed = true
		}
	}
	if settleGPIOInputs(retry, false) || changed {
		g.publishGPIO()
	}
	if inputs {
		return 100 * time.Millisecond
	}
	return 0
}

func (g *gateway) closeGPIO() {
	g.gpio.mu.Lock()
	defer g.gpio.mu.Unlock()
	g.gpio.closing = true
	for _, line := range g.gpio.lines {
		if line.pulses != nil && line.pulses.done != nil {
			done := line.pulses.done
			g.gpio.mu.Unlock()
			<-done
			g.gpio.mu.Lock()
		}
	}
	for _, line := range g.gpio.lines {
		line.release()
	}
}

type gpioEntryView struct {
	gpioEntry
	*pulseStatus
	ID    string `json:"id"`
	Level *bool  `json:"level"`
	State any    `json:"state"`
	Error string `json:"error,omitempty"`
}

func (g *gateway) gpioSettingsAPI(w http.ResponseWriter, r *http.Request) {
	var next gpioSettings
	if r.Method == http.MethodPut {
		if !decode(w, r, &next) {
			return
		}
		if next.Inputs == nil || next.Outputs == nil {
			failure(w, 400, "请提交完整的 GPIO 输入和输出清单")
			return
		}
		if err := next.validate(); err != nil {
			failure(w, 400, err)
			return
		}
	}
	g.gpio.mu.Lock()
	defer g.gpio.mu.Unlock()
	if r.Method == http.MethodPut {
		if err := g.applyGPIO(next, true); err != nil {
			failure(w, 409, err)
			return
		}
		g.native.refreshEntityExposure()
	}
	inputs, outputs := []gpioEntryView{}, []gpioEntryView{}
	for _, line := range g.gpio.lines {
		view := gpioEntryView{gpioEntry: line.gpioEntry, ID: line.id(), State: line.entityState(), Error: line.err}
		if line.pulses != nil {
			view.pulseStatus = &line.pulses.pulseStatus
		}
		if line.port != nil && line.err == "" {
			high := line.high
			view.Level = &high
		}
		if line.output {
			outputs = append(outputs, view)
		} else {
			inputs = append(inputs, view)
		}
	}
	jsonResponse(w, 200, object{"inputs": inputs, "outputs": outputs})
}

func (g *gateway) gpioCommand(id, action string) error {
	return g.runGPIO(context.Background(), id, action, "")
}

func (g *gateway) runGPIO(ctx context.Context, id, action, command string) error {
	g.gpio.mu.Lock()
	defer g.gpio.mu.Unlock()
	if g.gpio.closing {
		return errors.New("GPIO 服务正在关闭")
	}
	for _, line := range g.gpio.lines {
		if !line.output || line.id() != id {
			continue
		}
		if line.port == nil {
			return errors.New("GPIO 输出未就绪")
		}
		if line.pulses != nil {
			return g.runPulse(ctx, line, action, command)
		}
		var next, toggle bool
		switch action {
		case "switch.toggle", "toggle":
			toggle = true
		case "switch.turn_on", "switch.turn_off":
			next = (action == "switch.turn_on") != line.Inverted
		case "gpio.set_high", "gpio.set_low":
			// The admin page asks for an explicit physical level.
			next = action == "gpio.set_high"
		default:
			return errors.New("不支持的 GPIO 输出操作")
		}
		previous := line.high
		if toggle || line.Restore {
			var err error
			if previous, err = line.port.read(); err != nil {
				return fmt.Errorf("读取 GPIO %d：%w", line.GPIO, err)
			}
		}
		if toggle {
			next = !previous
		}
		if err := line.port.write(next); err != nil {
			line.err = err.Error()
			g.publishGPIO()
			return fmt.Errorf("写入 GPIO %d：%w", line.GPIO, err)
		}
		line.sample()
		if line.err != "" {
			g.publishGPIO()
			return fmt.Errorf("回读 GPIO %d：%s", line.GPIO, line.err)
		}
		if line.Restore && (line.LastLevel == nil || *line.LastLevel != line.high) {
			last, level := line.LastLevel, line.high
			line.LastLevel = &level
			if err := g.persistGPIO(g.gpio.lines); err != nil {
				line.LastLevel = last
				if rollback := line.port.write(previous); rollback != nil {
					line.err = fmt.Sprintf("恢复 GPIO %d 原电平：%v", line.GPIO, rollback)
					err = errors.Join(err, errors.New(line.err))
				} else {
					line.sample()
				}
				g.publishGPIO()
				return err
			}
		}
		g.publishGPIO()
		return nil
	}
	return errors.New("GPIO 输出尚未配置")
}
