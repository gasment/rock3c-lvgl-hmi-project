package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type rollerChoice struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Index int    `json:"index"`
	Value any    `json:"value"`
	Key   any    `json:"key"`
	Item  any    `json:"item"`
}
type rollerTrigger struct {
	rollerChoice
	From   rollerChoice `json:"from"`
	To     rollerChoice `json:"to"`
	Source string       `json:"source"`
}
type rollerEvent struct {
	Revision      uint32
	From, To      rollerChoice
	Source, Event string
}

// Native packets carry the visible IDs/text, never JS or the source payload.
func decodeRoller(phase uint32, b []byte) (rollerEvent, bool) {
	return decodeOptionEvent(phase, b, false)
}

func decodeOptionEvent(phase uint32, b []byte, dropdown bool) (rollerEvent, bool) {
	var r rollerEvent
	if (!dropdown && phase > 3) || (dropdown && (phase == 3 || phase > 8)) || len(b) < 15 || !utf8.Valid(b[12:]) {
		return r, false
	}
	r.Event = [...]string{"tap", "hold", "change", "change", "open", "close", "close", "close", "close"}[phase]
	r.Source = [...]string{"tap", "tap", "tap", "drag", "tap", "tap", "select", "outside", "auto"}[phase]
	r.Revision = binary.LittleEndian.Uint32(b)
	r.From.Index = int(int32(binary.LittleEndian.Uint32(b[4:])))
	r.To.Index = int(int32(binary.LittleEndian.Uint32(b[8:])))
	fields := strings.SplitN(string(b[12:]), "\x00", 5)
	if len(fields) != 4 {
		return r, false
	}
	r.From.ID, r.From.Text, r.To.ID, r.To.Text = fields[0], fields[1], fields[2], fields[3]
	return r, true
}
func (p project) rollerContext(id string, e rollerEvent) (automationTrigger, error) {
	var t automationTrigger
	s := p.Actions[id].Roller
	bad := errors.New("选项或事件无效")
	if s == nil || (e.Event == "change") != (e.From.ID != e.To.ID) || (e.Event == "change") != (e.From.Index != e.To.Index) {
		return t, bad
	}
	dropdown := s.Dropdown != nil
	valid := false
	switch e.Event {
	case "tap", "hold":
		valid = e.Source == "tap"
	case "change":
		valid = e.Source == "tap" || (!dropdown && e.Source == "drag")
	case "open":
		valid = dropdown && e.Source == "tap"
	case "close":
		valid = dropdown && (e.Source == "tap" || e.Source == "select" || e.Source == "outside" || e.Source == "auto")
	}
	if !valid {
		return t, bad
	}
	for _, row := range []*rollerChoice{&e.From, &e.To} {
		if dropdown && row.Index == -1 && row.ID == "" && row.Text == "" && (row == &e.From || e.Event != "change") {
			*row = rollerChoice{Index: -1}
			continue
		}
		if s.Dynamic && e.Revision == 0 {
			return t, bad
		}
		if row.Index < 0 || row.Index >= s.Count || row.ID == "" || len(row.ID) > 128 || len(row.Text) > 512 || strings.ContainsAny(row.ID+row.Text, "\x00\r\n") {
			return t, bad
		}
		if !s.Dynamic && (row.Index >= len(s.IDs) || row.ID != s.IDs[row.Index]) {
			return t, bad
		}
		row.Value, row.Key, row.Item = row.ID, nil, nil
		if s.Numeric {
			v, err := strconv.ParseFloat(row.ID, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return t, bad
			}
			row.Value = v
		}
		if s.Dynamic {
			key, item, err := p.lists.lookup(id, e.Revision, row.Index)
			if err != nil {
				return t, err
			}
			if key == nil {
				return t, bad
			}
			row.Key, row.Item = key, item
		}
	}
	t = automationTrigger{Kind: e.Event, Widget: &widgetTrigger{ID: id}, Value: e.To.Value, From: e.From.Value, To: e.To.Value}
	data := &rollerTrigger{rollerChoice: e.To, From: e.From, To: e.To, Source: e.Source}
	if dropdown {
		t.Dropdown = data
	} else {
		t.Roller = data
	}
	return t, nil
}
func (g *gateway) triggerRollerLocked(rt *automationRuntime, p project, id string, seq uint32, e rollerEvent, device context.Context, done func(error)) error {
	w := p.Actions[id]
	t, err := p.rollerContext(id, e)
	if err != nil {
		return err
	}
	prog := w.ValueChanged
	if e.Event == "tap" {
		prog = w.Tap
	} else if e.Event == "hold" {
		prog = w.Hold
	} else if e.Event == "open" || e.Event == "close" {
		prog = w.Events[e.Event]
	}
	if prog == nil {
		return errors.New("未配置选项动作")
	}
	t.sequence, t.device = seq, device
	return g.submitGestureLocked(rt, prog, t, fmt.Sprintf("widget:%d:%s:%s", rt.sessionID, id, e.Event), done)
}
