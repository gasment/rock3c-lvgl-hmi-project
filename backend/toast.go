package main

import (
	"context"
	"errors"
	"fmt"
	"rock3c_lvgl_hmi/backend/editor"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const toastOp = 27
const toastLimit = 16

type toastMessage struct {
	Message  string `json:"message"`
	Icon     string `json:"icon"`
	Kind     int    `json:"kind"`
	Position int    `json:"position"`
	Offset   int    `json:"offset"`
	OffsetX  int    `json:"offset_x"`
	OffsetY  int    `json:"offset_y"`
	duration int
}

func validateToast(f object, templates bool) error {
	close := actionName(f["action"]) == "toast-close"
	for k, v := range f {
		if k == "action" {
			continue
		}
		if close {
			if k != "clear" {
				return fmt.Errorf("toast_close 不支持 %s", k)
			}
			if _, ok := v.(bool); !ok && !(templates && actionTemplate(v)) {
				return errors.New("clear 需要布尔值")
			}
			continue
		}
		if !slices.Contains([]string{"message", "icon", "type", "position", "mode", "duration", "offset_x", "offset_y"}, k) {
			return fmt.Errorf("toast 不支持 %s", k)
		}
		if templates && actionTemplate(v) {
			continue
		}
		s, _ := v.(string)
		switch k {
		case "message":
			if strings.TrimSpace(s) == "" || len(s) > 1024 || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				return errors.New("Toast 需要非空消息，最多 1024 字节")
			}
		case "icon":
			if !nodeID.MatchString(s) || len(s) > 96 {
				return errors.New("Toast icon 需要资源 ID 或 none")
			}
		case "type":
			if !slices.Contains(editor.ToastTypes, s) {
				return errors.New("Toast type 需要 info/success/warning/error")
			}
		case "position":
			if !slices.Contains(editor.ToastPositions, s) {
				return errors.New("Toast position 需要 top/center/bottom")
			}
		case "mode":
			if s != "queue" && s != "replace" {
				return errors.New("Toast mode 需要 queue/replace")
			}
		case "offset_x", "offset_y":
			if _, _, err := editor.ToastOffsets(object{k: v}, 0, 0); err != nil {
				return err
			}
		case "duration":
			d, err := actionTime(v)
			if err != nil || d < 0 || d > 600*time.Second || d%time.Millisecond != 0 {
				return errors.New("Toast duration 需要 0–600000 毫秒")
			}
		}
	}
	if !close && f["message"] == nil {
		return errors.New("toast 需要 message")
	}
	return nil
}

// One bounded queue per renderer or live draft. Only delivery waits for ACK.
// The timer does not occupy an Action worker or sleep on the UI thread.
type toastQueue struct {
	mu      sync.Mutex
	send    func(context.Context, toastMessage) error
	current toastMessage
	pending []toastMessage
	timer   *time.Timer
	epoch   uint64
	closed  bool
	cfg     *editor.ToastConfig
}

func (q *toastQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.arm(0, nil)
	q.pending = nil
}
func (q *toastQueue) arm(ms int, fn func()) {
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	q.epoch++
	if fn == nil {
		return
	}
	epoch := q.epoch
	q.timer = time.AfterFunc(time.Duration(ms)*time.Millisecond, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if !q.closed && q.epoch == epoch {
			fn()
		}
	})
}
func (q *toastQueue) show(ctx context.Context, m toastMessage) error {
	if err := q.send(ctx, m); err != nil {
		return err
	}
	q.current = m
	q.expire(q.cfg.Enter)
	return nil
}
func (q *toastQueue) expire(lead int) {
	if q.current.duration == 0 {
		q.arm(0, nil)
		return
	}
	q.arm(lead+q.current.duration, func() {
		if err := q.dismiss(context.Background(), false); err != nil {
			q.pending = nil
			q.current = toastMessage{}
			q.arm(0, nil)
		}
	})
}
func (q *toastQueue) dismiss(ctx context.Context, clearAll bool) error {
	if q.current.Message != "" {
		if err := q.send(ctx, toastMessage{}); err != nil {
			return err
		}
		q.current = toastMessage{}
	} else if !clearAll {
		return nil
	}
	if clearAll {
		q.pending = nil
	}
	if len(q.pending) == 0 {
		q.arm(0, nil)
		return nil
	}
	q.arm(q.cfg.Exit, func() {
		for len(q.pending) > 0 {
			m := q.pending[0]
			q.pending = q.pending[1:]
			if err := q.show(context.Background(), m); err == nil {
				return
			}
		}
	})
	return nil
}
func (q *toastQueue) push(ctx context.Context, p project, f object) error {
	if err := validateToast(f, false); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.send == nil || p.toast == nil {
		return errors.New("当前场景未接入 Toast")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	q.cfg = p.toast
	if actionName(f["action"]) == "toast-close" {
		clearAll, _ := f["clear"].(bool)
		return q.dismiss(ctx, clearAll)
	}
	field := func(k, def string) string {
		if v, ok := f[k].(string); ok {
			return v
		}
		return def
	}
	kind := slices.Index(editor.ToastTypes, field("type", "info"))
	m := toastMessage{Message: field("message", ""), Icon: field("icon", q.cfg.Icons[kind]), Kind: kind, Position: slices.Index(editor.ToastPositions, field("position", q.cfg.Position)), Offset: q.cfg.Offset, duration: q.cfg.Duration}
	m.OffsetX, m.OffsetY, _ = editor.ToastOffsets(f, q.cfg.OffsetX, q.cfg.OffsetY) // validated above
	if m.Icon == "none" {
		m.Icon = ""
	}
	if m.Icon != "" && (p.Scene == nil || p.Scene.Resources[m.Icon].Kind != "image") {
		return fmt.Errorf("Toast 图标 %s 未注册或不是图像", m.Icon)
	}
	if raw, ok := f["duration"]; ok {
		d, _ := actionTime(raw)
		m.duration = int(d.Milliseconds())
	}
	replace := field("mode", q.cfg.Mode) == "replace"
	same := func(a toastMessage) bool { a.duration = m.duration; return a == m }
	if same(q.current) {
		if replace {
			q.pending = nil
		}
		q.current = m
		q.expire(0)
		return nil
	}
	if replace || q.current.Message == "" && len(q.pending) == 0 {
		if err := q.show(ctx, m); err != nil {
			return err
		}
		q.pending = nil
		return nil
	}
	for i, v := range q.pending {
		if same(v) {
			q.pending[i] = m
			return nil
		}
	}
	if len(q.pending) >= toastLimit {
		return errors.New("Toast 队列已满")
	}
	q.pending = append(q.pending, m)
	return nil
}

func (b *panelActions) sendToast(ctx context.Context, m toastMessage) error {
	if m.Message == "" {
		return b.request(ctx, toastOp, 0, 0)
	}
	// Metadata in the handle word. The payload is ID NUL UTF-8 text.
	meta := uint32(1 | m.Kind<<1 | m.Position<<3 | m.Offset<<5)
	// Toast uses the fourth word as two signed pixel deltas (low X, high Y).
	xy := uint32(uint16(m.OffsetX)) | uint32(uint16(m.OffsetY))<<16
	return b.requestPayload(ctx, toastOp, meta, xy, []byte(m.Icon+"\x00"+m.Message))
}
