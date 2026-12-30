package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

// One sequenced-packet socket per renderer lifetime. Its identity pins the
// revision and process generation. No executable action data crosses it.
const (
	actionTap uint32 = 1 + iota
	actionHold
	actionNavigate
	actionOpen
	actionClose
	actionView
	actionAck
	actionValueChanged  uint32 = 14
	actionMaskClose     uint32 = 15
	actionShowKeyboard  uint32 = 16
	actionHideKeyboard  uint32 = 17
	actionFocus         uint32 = 18
	actionSubmit        uint32 = 21
	actionPIN           uint32 = 22
	actionPINResult     uint32 = 23
	actionDisableWidget uint32 = 25
	actionEnableWidget  uint32 = 26
	actionRoller        uint32 = 32
	actionRollerTick    uint32 = 33
	actionModelView     uint32 = 34
	actionSlider        uint32 = 28
	actionBubble        uint32 = 29
)

type actionPacket [4]uint32 // opcode, target handle, sequence, argument
var errActionOffline = errors.New("面板动作通道已关闭")

type panelActions struct {
	toast    toastQueue
	conn     net.Conn
	project  project
	task     uint64
	runtime  *automationRuntime
	byHandle map[uint32]string
	mu       sync.Mutex
	pending  map[uint32]chan bool
	seq      uint32
	closed   bool
}

func actionSocket() (net.Conn, *os.File, error) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	host, child := os.NewFile(uintptr(pair[0]), "gateway"), os.NewFile(uintptr(pair[1]), "renderer")
	conn, err := net.FileConn(host)
	host.Close()
	if err != nil {
		child.Close()
		return nil, nil, err
	}
	return conn, child, nil
}

func (g *gateway) attachActions(conn net.Conn, task uint64) (*panelActions, error) {
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.project
	if p.Scene == nil || g.panel.task != task || a.panel != nil {
		return nil, errActionOffline
	}
	b := &panelActions{conn: conn, project: p, task: task, byHandle: map[uint32]string{}, pending: map[uint32]chan bool{}}
	for id := range p.Scene.Handles {
		if h := p.Scene.Handles[id]; h > 0 {
			b.byHandle[uint32(h)] = id
		}
	}
	if len(a.swipes.Rules) > 0 {
		if err := b.sendSwipeRules(a.swipes); err != nil {
			return nil, err
		}
	}
	b.toast.send = b.sendToast
	a.panel = b
	b.resetLocked(a)
	g.panelCSS = maps.Clone(b.runtime.values)
	g.automationStyleEpoch++
	g.notify()
	return b, nil
}

func (b *panelActions) resetLocked(a *automationEngine) {
	rt := newAutomationRuntime(a.programs, "session", false)
	a.sessionSeq++
	rt.sessionID = a.sessionSeq
	rt.panel = b
	rt.values[automationPage] = b.project.Scene.Page
	first := int(^uint(0) >> 1)
	for id, w := range b.project.Actions {
		if h := b.project.Scene.Handles[id]; w.Role == "page" && h < first {
			first = h
			rt.values[automationPage] = id
		}
	}
	b.runtime = rt
}

func (g *gateway) detachActions(b *panelActions) {
	if b == nil {
		return
	}
	b.conn.Close()
	defer b.toast.stop()
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.panel != b {
		return
	}
	a.panel = nil
	g.invalidateActionsLocked(b.runtime)
	g.mu.Lock()
	g.panelCSS = nil
	g.automationStyleEpoch++
	g.notify()
	g.mu.Unlock()
	b.mu.Lock()
	b.closed = true
	for seq, ch := range b.pending {
		delete(b.pending, seq)
		close(ch)
	}
	b.mu.Unlock()
}

func (g *gateway) serveActions(b *panelActions) {
	defer g.detachActions(b)
	var bubbles chan bubbleRequest
	type tick struct {
		at   time.Time
		mode uint8
	}
	var ticks chan tick
	defer func() {
		if ticks != nil {
			close(ticks)
		}
		if bubbles != nil {
			close(bubbles)
		}
	}()
	// Packet header, BM snapshot header, two text/image sets and separators.
	// The extra byte distinguishes a full valid packet from truncation.
	const maxMatrixSnapshot = 13 + 2*(scene.MatrixTextCount*(1024+1)+96) - 1
	var buf [16 + maxMatrixSnapshot + 1]byte
	var last uint32
	for {
		n, err := b.conn.Read(buf[:])
		if err != nil || n < 16 || n == len(buf) {
			return
		}
		var msg actionPacket
		for i := range msg {
			msg[i] = binary.LittleEndian.Uint32(buf[i*4:])
		}
		op, handle, seq := msg[0], msg[1], msg[2]
		if op == actionRollerTick {
			s := b.project.Actions[b.byHandle[handle]].Roller
			if n != 16 || int32(seq-last) <= 0 || s == nil || s.TickSound == 0 || msg[3] >= uint32(s.Count) {
				continue
			}
			last = seq
			// Never wait for ALSA device discovery or enqueue a backlog of clicks.
			if ticks == nil {
				ticks = make(chan tick, 1)
				go func(in <-chan tick) {
					for t := range in {
						a := &g.automation
						a.mu.Lock()
						g.mu.Lock()
						current := a.panel == b && g.panel.task == b.task && g.project.Revision == b.project.Revision
						g.mu.Unlock()
						a.mu.Unlock()
						if current && time.Since(t.at) < feedbackLifetime {
							g.audio.playFeedback(t.at, t.mode == 2)
						}
					}
				}(ticks)
			}
			select {
			case ticks <- tick{time.Now(), s.TickSound}:
			default:
			}
			continue
		}
		if op == actionRoller {
			id := b.byHandle[handle]
			if id == "" || int32(seq-last) <= 0 {
				continue
			}
			spec := b.project.Actions[id].Roller
			if spec == nil {
				continue
			}
			ev, ok := decodeOptionEvent(msg[3], buf[16:n], spec.Dropdown != nil)
			if !ok {
				continue
			}
			last = seq
			a := &g.automation
			a.mu.Lock()
			g.mu.Lock()
			current := a.panel == b && g.panel.task == b.task && g.project.Revision == b.project.Revision
			g.mu.Unlock()
			if current {
				_ = g.triggerRollerLocked(b.runtime, b.project, id, seq, ev, nil, nil)
			}
			a.mu.Unlock()
			continue
		}
		if op == 31 {
			if (n == 52 || n == 56 || n == 64) && int32(seq-last) > 0 {
				last = seq
				g.panelSwipe(b, buf[:n])
			}
			continue
		}
		label := string(buf[16:n])
		if op >= actionFocus && op <= actionPIN {
			clear(buf[16:n])
			if len(label) > 1024 || int32(seq-last) <= 0 || !utf8.ValidString(label) || strings.ContainsRune(label, 0) {
				continue
			}
			last = seq
			if id := b.byHandle[handle]; id != "" {
				if op == actionPIN {
					g.panelPIN(b, id, handle, seq, label)
				} else {
					event := []string{"focus", "blur", "change", "submit"}[op-actionFocus]
					g.panelInput(b, id, event, seq, label)
				}
			}
			continue
		}
		var slide sliderEvent
		if op == actionSlider || op == actionBubble {
			if n != 24 || msg[3] > 3 {
				continue
			}
			slide = sliderEvent{Phase: msg[3], From: int32(binary.LittleEndian.Uint32(buf[16:])), Value: int32(binary.LittleEndian.Uint32(buf[20:]))}
			label = ""
			if op == actionBubble {
				if slide.Phase != 2 || b.project.Actions[b.byHandle[handle]].Bubble == nil {
					continue
				}
				if bubbles == nil {
					bubbles = make(chan bubbleRequest, 1)
					go g.serveBubbles(b, bubbles)
				}
				select {
				case <-bubbles:
				default:
				}
				bubbles <- bubbleRequest{handle, seq, slide}
				continue
			}
		}
		var gesture *matrixGesture
		if msg[3] != 0 && (op == actionTap || op == actionHold || op == actionValueChanged) && strings.HasPrefix(label, "\x00BM") {
			gesture, err = parseMatrixGesture(label)
			if err != nil {
				continue
			}
			label = ""
		}
		if label != "" && (msg[3] == 0 || (op != actionTap && op != actionHold && op != actionValueChanged) || !utf8.ValidString(label) || strings.ContainsRune(label, 0)) {
			continue
		}
		if op == actionAck {
			b.mu.Lock()
			if ch := b.pending[seq]; ch != nil {
				delete(b.pending, seq)
				ch <- msg[3] == 1
			}
			b.mu.Unlock()
			continue
		}
		if (op != actionTap && op != actionHold && op != actionValueChanged && op != actionMaskClose && op != actionSlider) || int32(seq-last) <= 0 {
			continue
		}
		last = seq
		id := b.byHandle[handle]
		if id == "" {
			continue
		}
		a := &g.automation
		a.mu.Lock()
		g.mu.Lock()
		current := a.panel == b && g.panel.task == b.task && g.project.Revision == b.project.Revision
		g.mu.Unlock()
		if current && op == actionSlider {
			_ = g.triggerSliderLocked(b.runtime, b.project, id, seq, slide, nil, nil)
		} else if current {
			event := "tap"
			if op == actionMaskClose {
				event = "mask_close"
			}
			if op == actionHold {
				event = "hold"
			}
			if op == actionValueChanged {
				event = "value_changed"
			}
			_ = g.triggerGestureLocked(b.runtime, b.project, id, event, msg[3], seq, label, gesture, nil, nil)
		}
		a.mu.Unlock()
	}
}

func (g *gateway) triggerWidgetLocked(rt *automationRuntime, p project, id, event string, seq uint32, done func(error)) error {
	return g.triggerIndexedLocked(rt, p, id, event, 0, seq, done)
}

func (g *gateway) triggerIndexedLocked(rt *automationRuntime, p project, id, event string, item, seq uint32, done func(error)) error {
	return g.triggerButtonLocked(rt, p, id, event, item, seq, "", done)
}

func (g *gateway) triggerButtonLocked(rt *automationRuntime, p project, id, event string, item, seq uint32, label string, done func(error)) error {
	return g.triggerGestureLocked(rt, p, id, event, item, seq, label, nil, nil, done)
}

func (g *gateway) triggerGestureLocked(rt *automationRuntime, p project, id, event string, item, seq uint32, label string, gesture *matrixGesture, device context.Context, done func(error)) error {
	w := p.Actions[id]
	if w.Roller != nil {
		return errors.New("选项控件需要选择快照")
	}
	source := fmt.Sprintf("widget:%d:%s", rt.sessionID, id)
	if item != 0 || len(w.Buttons) > 0 {
		if item == 0 || item > uint32(len(w.Buttons)) {
			return errors.New("按键编号无效")
		}
		w = w.Buttons[item-1]
		if gesture == nil {
			gesture = &matrixGesture{Current: buttonView{Text: label}}
		}
		var err error
		w.Button, err = p.matrixEvent(id, item, gesture)
		if err != nil {
			return err
		}
		source += ":" + w.Button.ID + ":" + event
	}
	prog := w.Tap
	if w.Input != nil && item == 0 && event != "tap" && event != "hold" {
		prog = w.Events[event]
	} else if event == "mask_close" && item == 0 && w.Role == "popup" {
		prog = w.MaskClose
		source += ":mask"
	} else if event == "hold" {
		prog = w.Hold
	} else if event == "value_changed" && item != 0 {
		prog = w.ValueChanged
	} else if event != "tap" {
		return errors.New("无效手势")
	}
	if prog == nil {
		return errors.New("未配置此动作")
	}
	trigger := automationTrigger{Kind: event, sequence: seq, Button: w.Button, Widget: &widgetTrigger{ID: id}, device: device}
	if w.Input != nil && w.PIN == "" && event != "tap" && event != "hold" {
		exposed := w.Input.Flags&scene.InputExposePassword != 0 && (event == "change" || event == "submit")
		if w.Input.Flags&1 == 0 || exposed {
			trigger.Text = &label
		}
	}
	return g.submitGestureLocked(rt, prog, trigger, source, done)
}

func (g *gateway) submitGestureLocked(rt *automationRuntime, prog *automationProgram, trigger automationTrigger, source string, done func(error)) error {
	if binding.IsDynamicEntity(prog.Entity) {
		resolved := rt.widgetProgram(*prog)
		resolved.unresolvedEntity = resolved.Entity == ""
		prog = &resolved
	}
	if prog.Entity != "" {
		entities, _ := g.automationInputs([]string{prog.Entity})
		if e, ok := entities[prog.Entity]; ok {
			if rt.draft != nil && rt.draft.theme != "" && prog.Entity == themeCurrentEntity {
				e.State = rt.draft.theme
			}
			trigger.Bound = &e
		}
	}
	return g.submitProgramLocked(rt, *prog, trigger, source, true, done)
}

func animationCommand(f object) (uint32, string, error) {
	id, _ := f["target"].(string)
	verb, _ := f["operation"].(string)
	op := map[string]uint32{"play": 8, "pause": 9, "stop": 10, "restart": 11, "toggle": 12, "seek": 13}[verb]
	if id == "" || op == 0 {
		return 0, id, errors.New("animation 需要控件 target 和有效 operation")
	}
	if op == 13 {
		ms, e := strconv.ParseUint(fmt.Sprint(f["time_ms"]), 10, 24)
		if e != nil {
			return 0, id, errors.New("seek 需要非负整数 time_ms，最大 16777215")
		}
		op |= uint32(ms) << 8
	}
	return op, id, nil
}
func uiTarget(p project, f object) (uint32, uint32, string, error) {
	name := actionName(f["action"])
	if name == "widget-disabled" {
		id, _ := f["target"].(string)
		if p.Scene == nil || p.Scene.Handles[id] == 0 || id == "__hmi_keyboard" {
			return 0, 0, id, fmt.Errorf("未找到可操作的控件 %s", id)
		}
		disabled, ok := f["value"].(bool)
		if !ok {
			return 0, 0, id, errors.New("widget_disabled 的 value 必须为布尔值")
		}
		op := actionEnableWidget
		if disabled {
			op = actionDisableWidget
		}
		return op, uint32(p.Scene.Handles[id]), id, nil
	}
	if name == "hide-keyboard" {
		return actionHideKeyboard, 0, "", nil
	}
	if name == "show-keyboard" {
		id, _ := f["target"].(string)
		w := p.Actions[id]
		if p.Scene == nil || p.Scene.Handles[id] == 0 || w.Input == nil || w.PIN != "" || w.Input.Flags&4 == 0 {
			return 0, 0, id, fmt.Errorf("找不到启用键盘的输入框 %s", id)
		}
		return actionShowKeyboard, uint32(p.Scene.Handles[id]), id, nil
	}
	if name == "animation" {
		op, id, e := animationCommand(f)
		if e != nil {
			return 0, 0, id, e
		}
		if p.Scene == nil || p.Scene.Handles[id] == 0 {
			return 0, 0, id, fmt.Errorf("未找到动画控件 %s", id)
		}
		return op, uint32(p.Scene.Handles[id]), id, nil
	}
	id, _ := f["popup"].(string)
	if id == "" {
		id, _ = f["popup_id"].(string)
	}
	op := uint32(actionOpen)
	role := "popup"
	if name == "navigate" {
		path, _ := f["navigation_path"].(string)
		path, _, _ = strings.Cut(path, "?")
		path, _, _ = strings.Cut(path, "#")
		parts := strings.Split(strings.Trim(path, "/"), "/")
		id = parts[len(parts)-1]
		if view := p.Scene.Views[id]; view != 0 {
			return actionView, uint32(view), id, nil
		}
		op, role = actionNavigate, "page"
	} else if name == "close-popup" {
		op = actionClose
		if id == "" {
			return op, 0, "", nil
		}
	}
	h := p.Scene.Handles[id]
	if h == 0 || p.Actions[id].Role != role {
		return 0, 0, "", fmt.Errorf("未找到 %s %s", role, id)
	}
	return op, uint32(h), id, nil
}

func (b *panelActions) writePacket(buf []byte) error {
	b.conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, err := b.conn.Write(buf)
	return err
}

func (b *panelActions) request(ctx context.Context, op, handle, trigger uint32) error {
	return b.requestPayload(ctx, op, handle, trigger, nil)
}
func (b *panelActions) requestPayload(ctx context.Context, op, handle, trigger uint32, payload []byte) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errActionOffline
	}
	b.seq++
	seq := b.seq
	ch := make(chan bool, 1)
	b.pending[seq] = ch
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.pending, seq); b.mu.Unlock() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	var buf [16]byte
	for i, v := range (actionPacket{op, handle, seq, trigger}) {
		binary.LittleEndian.PutUint32(buf[i*4:], v)
	}
	if err := b.writePacket(append(buf[:], payload...)); err != nil {
		return err
	}
	select {
	case ok, open := <-ch:
		if !open {
			return errActionOffline
		}
		if !ok {
			return errors.New("面板拒绝该界面动作")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return context.DeadlineExceeded
	}
}
