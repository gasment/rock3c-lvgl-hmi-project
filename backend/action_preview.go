package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"
)

// Only session overrides cross a preview rebuild. Never restore device grants,
// scheduled actions, input buffers or the resolved global stylesheet.
type previewResume struct {
	Page    string            `json:"page"`
	Popup   *string           `json:"popup"`
	Values  map[string]string `json:"values"`
	Initial []string          `json:"initial"`
	Epoch   uint64            `json:"epoch"`
}

type actionDraft struct {
	toast         toastQueue
	toastUpdate   *toastMessage
	deviceKey     string
	deviceContext context.Context
	stopDevice    context.CancelFunc
	lastError     string
	theme         string
	animation     []object
	disabled      map[string]bool
	id, owner     string
	project       project
	rt            *automationRuntime
	stream        *streamData
	wake          chan struct{}
	page, popup   string
	seed          previewResume
}

// Only gestures started in this grant's lifetime may issue service calls.
// Draft automations, CSS and UI commands remain isolated from the panel.
func (g *gateway) previewDevices(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Draft string
		Allow bool
	}
	if !decodeLimited(w, r, &req, 4096) {
		return
	}
	a := &g.automation
	a.mu.Lock()
	d := a.drafts[req.Draft]
	if d == nil || d.owner != cookie(r, adminCookie) {
		a.mu.Unlock()
		failure(w, 409, "预览已关闭")
		return
	}
	d.revokeDevices()
	if req.Allow {
		d.deviceContext, d.stopDevice = context.WithCancel(a.ctx)
		d.deviceKey = token()
	}
	key := d.deviceKey
	a.mu.Unlock()
	jsonResponse(w, 200, object{"deviceKey": key})
}

func (d *actionDraft) revokeDevices() {
	if d.stopDevice != nil {
		d.stopDevice()
	}
	d.stopDevice = nil
	d.deviceContext = nil
	d.deviceKey = ""
}

func (g *gateway) openActionDraft(r *http.Request, p project, s *streamData, wake chan struct{}) *actionDraft {
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.drafts == nil {
		a.drafts = map[string]*actionDraft{}
	}
	a.sessionSeq++
	rt := newAutomationRuntime(a.programs, "session", true)
	rt.sessionID = a.sessionSeq
	d := &actionDraft{id: token(), owner: cookie(r, adminCookie), project: p, rt: rt, stream: s, wake: wake}
	d.toast.send = func(ctx context.Context, m toastMessage) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.drafts[d.id] != d || ctx.Err() != nil {
			return context.Canceled
		}
		d.toastUpdate = &m
		signalUpdate(d.wake)
		return nil
	}
	rt.draft = d
	d.theme = s.themeOverride
	d.seed = s.resume
	for k, v := range d.seed.Values {
		if k != automationPage && validCSSVariable.MatchString(k) && len(v) <= 4096 {
			rt.values[k] = v
		}
	}
	if d.seed.Epoch == a.bindingEpoch {
		for _, id := range d.seed.Initial {
			for i, p := range rt.programs {
				if p.ID == id && p.TriggerOnInitialState {
					rt.programs[i].TriggerOnInitialState = false
				}
			}
		}
	}
	first := int(^uint(0) >> 1)
	for id, w := range p.Actions {
		if n := p.Scene.Handles[id]; w.Role == "page" && n < first {
			first = n
			d.page = id
		}
	}
	if id := d.seed.Page; id != "" && (p.Actions[id].Role == "page" || p.Scene.Views[id] != 0) {
		d.page = id
	} else {
		d.seed.Page = ""
	}
	if id := d.seed.Popup; id != nil && (*id == "" || p.Actions[*id].Role == "popup") {
		d.popup = *id
	} else {
		d.seed.Popup = nil
	}
	if d.page != "" {
		rt.values[automationPage] = d.page
	}
	s.overlay = maps.Clone(rt.values)
	a.drafts[d.id] = d
	return d
}

// Only this authenticated live draft sees the override.
func (g *gateway) previewTheme(w http.ResponseWriter, r *http.Request) {
	var req struct{ Draft, Theme string }
	if !decodeLimited(w, r, &req, 4096) {
		return
	}
	if req.Theme != "light" && req.Theme != "dark" {
		failure(w, 400, "预览主题仅支持 light 或 dark")
		return
	}
	a := &g.automation
	a.mu.Lock()
	d := a.drafts[req.Draft]
	if d == nil || d.owner != cookie(r, adminCookie) {
		a.mu.Unlock()
		failure(w, 409, "预览已关闭")
		return
	}
	d.theme = req.Theme
	g.mu.Lock()
	d.stream.themeOverride = req.Theme
	d.rt.notifyWaiters()
	g.mu.Unlock()
	signalUpdate(d.wake)
	a.mu.Unlock()
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) collectDraft(d *actionDraft) time.Time {
	if len(d.rt.programs) == 0 {
		return time.Time{}
	}
	snap := d.stream.snapshot
	entities := make(map[string]entity, len(d.rt.watched))
	for _, id := range d.rt.watched {
		if v, ok := snap.States[id]; ok {
			entities[id] = entity{State: v.State, Attributes: v.Attributes}
		}
	}
	g.collectAutomation(d.rt, time.Now(), entities, snap.CSS)
	var next time.Time
	for i, p := range d.rt.programs {
		due := d.rt.state[i].next
		if p.every > 0 && (next.IsZero() || due.Before(next)) {
			next = due
		}
	}
	return next
}

func (g *gateway) closeActionDraft(d *actionDraft) {
	defer d.toast.stop()
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.drafts, d.id)
	d.revokeDevices()
	g.invalidateActionsLocked(d.rt)
}

// Called with automation.mu held. Publish a copy so binding collection never
// has to hold the scheduler lock or share mutable maps.
func (g *gateway) publishSessionLocked(rt *automationRuntime) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rt.notifyWaiters()
	if rt.panel != nil {
		g.panelCSS = maps.Clone(rt.values)
		g.automationStyleEpoch++
		g.notify()
	} else if d := rt.draft; d != nil {
		d.stream.overlay = maps.Clone(rt.values)
		d.stream.styleEpoch = [3]uint64{^uint64(0)}
		signalUpdate(d.wake)
	}
}

func (d *actionDraft) ui(g *gateway, f object) error {
	if modelCameraAction(actionName(f["action"])) {
		_, id, cmd, err := cameraTarget(d.project, f)
		if err != nil {
			return err
		}
		d.animation = append(d.animation, object{
			"id": id, "op": actionModelView, "kind": cmd.Kind, "view": cmd.View,
			"yaw": float64(cmd.Yaw) / 100, "pitch": float64(cmd.Pitch) / 100,
			"ms": cmd.Duration, "easing": cmd.Easing,
		})
		g.publishSessionLocked(d.rt)
		return nil
	}
	op, _, id, err := uiTarget(d.project, f)
	if err != nil {
		return err
	}
	switch op {
	default:
		if op >= 8 {
			d.animation = append(d.animation, object{"id": id, "op": op & 255, "ms": op >> 8})
		}
	case actionDisableWidget, actionEnableWidget:
		if d.disabled == nil {
			d.disabled = make(map[string]bool)
		}
		d.disabled[id] = op == actionDisableWidget
	case actionNavigate, actionView:
		d.page = id
		d.rt.values[automationPage] = id
	case actionOpen:
		d.popup = id
	case actionClose:
		if id != "" && d.popup != id {
			if d.project.Actions[id].GlobalPopup {
				return nil
			}
			return errors.New("弹窗未打开")
		}
		d.popup = ""
	}
	g.publishSessionLocked(d.rt)
	return nil
}

func (g *gateway) previewAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Draft, Widget, Event, Text, DeviceKey string
		Item                                  uint32
		Gesture                               *matrixGesture
		Swipe                                 *swipeSample
		Roller, Dropdown                      *rollerEvent
		Slider                                *sliderEvent
	}
	if !decodeLimited(w, r, &req, 32<<10) {
		return
	}
	a := &g.automation
	a.mu.Lock()
	d := a.drafts[req.Draft]
	if d == nil || d.owner != cookie(r, adminCookie) {
		a.mu.Unlock()
		failure(w, 409, "预览已关闭")
		return
	}
	var device context.Context
	if req.DeviceKey != "" {
		if req.DeviceKey != d.deviceKey {
			a.mu.Unlock()
			failure(w, 409, "设备操作已关闭")
			return
		}
		device = d.deviceContext
	}
	if req.Event == "slider_bubble" {
		rt, widget := d.rt, d.project.Actions[req.Widget]
		a.mu.Unlock()
		if req.Slider == nil || widget.Bubble == nil {
			failure(w, 400, "未配置气泡模板")
			return
		}
		jsonResponse(w, 200, object{"text": g.sliderBubble(rt, widget, req.Widget, *req.Slider)})
		return
	}
	if req.Event == "success" || req.Event == "error" {
		a.mu.Unlock()
		failure(w, 403, "密码结果只能由后端生成")
		return
	}
	verified := false
	if req.Event == "verify" {
		pad := d.project.Actions[req.Widget]
		a.mu.Unlock()
		if pad.PIN == "" || pad.Input == nil || req.Item != 0 {
			failure(w, 400, "不是密码键盘")
			return
		}
		verified = g.verifyPIN(pad.PIN, req.Text, pad.Input.Limit)
		req.Text = ""
		req.Event = "error"
		if verified {
			req.Event = "success"
		}
		a.mu.Lock()
		if a.drafts[req.Draft] != d || device != nil && device != d.deviceContext {
			a.mu.Unlock()
			failure(w, 409, "预览已关闭")
			return
		}
		if pad.Events[req.Event] == nil {
			a.mu.Unlock()
			jsonResponse(w, 200, object{"verified": verified})
			return
		}
	}
	done := make(chan error, 1)
	var err error
	finish := func(err error) { done <- err }
	if req.Event == "swipe" {
		if req.Swipe == nil || req.Swipe.Page != d.page || req.Swipe.Popup != d.popup {
			err = errors.New("手势上下文已变化")
		} else {
			err = g.swipeLocked(d.rt, d.project, *req.Swipe, 0, device, finish)
		}
	} else if opt := d.project.Actions[req.Widget].Roller; opt != nil {
		ev := req.Roller
		if opt.Dropdown != nil {
			ev = req.Dropdown
		}
		if ev == nil || ev.Event != req.Event {
			err = errors.New("选项事件不匹配")
		} else {
			err = g.triggerRollerLocked(d.rt, d.project, req.Widget, 0, *ev, device, finish)
		}
	} else if d.project.Actions[req.Widget].Slider != nil {
		if req.Slider == nil || req.Slider.Phase > 3 || [...]string{"tap", "hold", "slide", "slide"}[req.Slider.Phase] != req.Event {
			a.mu.Unlock()
			failure(w, 400, "滑条事件不匹配")
			return
		}
		err = g.triggerSliderLocked(d.rt, d.project, req.Widget, 0, *req.Slider, device, finish)
	} else {
		err = g.triggerGestureLocked(d.rt, d.project, req.Widget, req.Event, req.Item, 0, req.Text, req.Gesture, device, finish)
	}
	a.mu.Unlock()
	if err != nil {
		failure(w, 409, err)
		return
	}
	select {
	case <-r.Context().Done():
		return
	case err = <-done:
	}
	if err != nil {
		failure(w, 400, err)
		return
	}
	a.mu.Lock()
	var log []string
	if device == nil {
		log = append(log, d.rt.log...)
	}
	a.mu.Unlock()
	jsonResponse(w, 200, object{"ok": true, "log": log, "verified": verified})
}
