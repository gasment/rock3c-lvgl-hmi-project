package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Renderer values are fixed point. Templates always receive user units.
type sliderEvent struct {
	Phase       uint32
	From, Value int32
}
type sliderTrigger struct {
	Value   float64 `json:"value"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Step    float64 `json:"step"`
	Percent float64 `json:"percent"`
	Phase   string  `json:"phase"`
}

func (g *gateway) triggerSliderLocked(rt *automationRuntime, p project, id string, seq uint32, event sliderEvent, device context.Context, done func(error)) error {
	w := p.Actions[id]
	s := w.Slider
	if s == nil || event.Phase > 3 || event.Phase >= 2 && !s.Writable || event.Phase == 2 && !s.Realtime {
		return errors.New("滑条事件无效")
	}
	phase := [...]string{"tap", "hold", "drag", "release"}[event.Phase]
	kind, prog := phase, w.Tap
	if phase == "hold" {
		prog = w.Hold
	}
	if event.Phase >= 2 {
		kind, prog = "slide", w.Slide
	}
	if prog == nil {
		return errors.New("未配置此动作")
	}
	trigger, err := sliderContext(id, w, event, phase, kind)
	if err != nil {
		return err
	}
	trigger.sequence, trigger.device = seq, device
	return g.submitGestureLocked(rt, prog, trigger, fmt.Sprintf("widget:%d:%s:%s", rt.sessionID, id, kind), done)
}
func sliderContext(id string, w widgetActions, event sliderEvent, phase, kind string) (automationTrigger, error) {
	s := w.Slider
	for _, x := range []int{int(event.From), int(event.Value)} {
		if x < s.Min || x > s.Max || x != s.Max && (x-s.Min)%s.Step != 0 {
			return automationTrigger{}, errors.New("滑条数值无效")
		}
	}
	scale := float64(s.Scale)
	v := float64(event.Value) / scale
	data := &sliderTrigger{Value: v, Min: float64(s.Min) / scale, Max: float64(s.Max) / scale, Step: float64(s.Step) / scale, Percent: 100 * float64(int(event.Value)-s.Min) / float64(s.Max-s.Min), Phase: phase}
	trigger := automationTrigger{Kind: kind, Widget: &widgetTrigger{ID: id}, Value: &v, Slider: data, From: float64(event.From) / scale, To: v}
	return trigger, nil
}

// Use the action template environment in read-only mode, outside the action queue.
func (g *gateway) sliderBubble(rt *automationRuntime, w widgetActions, id string, event sliderEvent) string {
	if w.Bubble == nil || !w.Slider.Bubble || event.Phase != 2 {
		return ""
	}
	trigger, err := sliderContext(id, w, event, "drag", "slide")
	if err != nil {
		return ""
	}
	x := actionExecution{g: g, rt: rt, p: rt.widgetProgram(*w.Bubble), trigger: trigger}
	x.checking = x.observe(w.Bubble.bubbleReads)
	x.checking.entities = map[string]bool{}
	x.checking.css = map[string]bool{}
	v, err := x.evalJS(x.p.codes["bubble"], false)
	if err != nil {
		return ""
	}
	switch n := v.(type) {
	case string, int64, bool:
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return ""
		}
	default:
		return ""
	}
	text := fmt.Sprint(v)
	if len(text) > 1024 || strings.ContainsRune(text, 0) {
		return ""
	}
	return text
}

type bubbleRequest struct {
	handle, seq uint32
	event       sliderEvent
}

// The panel has one active drag. Keep only the newest waiting value.
func (g *gateway) serveBubbles(b *panelActions, requests <-chan bubbleRequest) {
	for req := range requests {
		id := b.byHandle[req.handle]
		g.automation.mu.Lock()
		rt := b.runtime
		current := g.automation.panel == b
		g.automation.mu.Unlock()
		if !current {
			return
		}
		text := g.sliderBubble(rt, b.project.Actions[id], id, req.event)
		if len(requests) > 0 {
			continue
		}
		var header [16]byte
		for i, v := range (actionPacket{actionBubble, req.handle, req.seq, uint32(req.event.Value)}) {
			binary.LittleEndian.PutUint32(header[4*i:], v)
		}
		if err := b.writePacket(append(header[:], text...)); err != nil {
			return
		}
	}
}
