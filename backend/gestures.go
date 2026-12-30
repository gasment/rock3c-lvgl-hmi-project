package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

// Only geometry and handles are forwarded to the renderer. Actions and
// conditions are compiled once per save and stay in the gateway.
type swipeLimits struct {
	Min   int     `json:"min_distance"`
	Max   int     `json:"max_duration"`
	Width int     `json:"edge_width"`
	Ratio float64 `json:"direction_ratio"`
	Dead  int     `json:"dead_zone"`
}

func (l swipeLimits) valid() bool {
	return l.Min >= 13 && l.Min <= 1280 && l.Max >= 1 && l.Max <= 10000 && l.Width >= 1 && l.Width <= 400 && l.Ratio >= 1 && l.Ratio <= 10 && l.Dead >= 0 && l.Dead < l.Min
}

type swipeFilter struct {
	swipeLimits
	ID               string   `json:"id"`
	Gesture          string   `json:"gesture"`
	Edge             string   `json:"edge"`
	Target           string   `json:"target,omitempty"`
	Within           string   `json:"within,omitempty"`
	RequireEndInside bool     `json:"require_end_inside,omitempty"`
	Page             string   `json:"page,omitempty"`
	Popup            string   `json:"popup,omitempty"`
	Exclude          []string `json:"exclude,omitempty"`
	Priority         int      `json:"priority,omitempty"`
}
type swipeRule struct {
	swipeFilter
	program automationProgram
	check   *actionCondition
	flow    actionFlow
}
type swipeDocument struct {
	Tabs []editor.Tab `json:"tabs"`
}
type swipeConfig struct {
	swipeDocument
	Epoch uint32
	Rules []swipeRule
}

func (c swipeConfig) view() object { return object{"epoch": c.Epoch, "rules": c.Rules} }

var directions = []string{"", "swipe_left", "swipe_right", "swipe_up", "swipe_down"}
var edges = []string{"any", "left", "right", "top", "bottom"}

func swipeDecode(v any, out any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}
func compileSwipes(doc swipeDocument) (swipeConfig, error) {
	c := swipeConfig{swipeDocument: doc, Rules: []swipeRule{}}
	if len(doc.Tabs) == 0 {
		return c, errors.New("至少保留一个手势标签")
	}
	names, ids := map[string]bool{}, map[string]bool{}
	size := 0
	for _, tab := range doc.Tabs {
		name := strings.TrimSpace(tab.Name)
		size += len(tab.Text)
		if name == "" || len(name) > 192 || names[name] || size > 128<<10 {
			return c, errors.New("手势标签名称为空、重复、过长或脚本超过 128 KiB")
		}
		names[name] = true
		if strings.TrimSpace(tab.Text) == "" {
			continue
		}
		y := yaml.NewDecoder(strings.NewReader(tab.Text))
		var v map[string]any
		if err := y.Decode(&v); err == io.EOF {
			continue
		} else if err != nil {
			return c, fmt.Errorf("%s · %w", name, err)
		}
		if v == nil || y.Decode(new(any)) != io.EOF {
			return c, fmt.Errorf("%s 需要单份 YAML 映射", name)
		}
		limits := swipeLimits{60, 600, 32, 1.5, 12}
		for k, val := range v {
			switch k {
			case "defaults":
				if err := swipeDecode(val, &limits); err != nil {
					return c, fmt.Errorf("%s · defaults · %w", name, err)
				}
				if val == nil || !limits.valid() {
					return c, fmt.Errorf("%s · defaults 手势阈值无效", name)
				}
			case "gestures":
				if _, ok := val.([]any); !ok {
					return c, fmt.Errorf("%s · gestures 需要列表", name)
				}
			default:
				return c, fmt.Errorf("%s · 不支持 %s", name, k)
			}
		}
		rows, _ := v["gestures"].([]any)
		for i, row := range rows {
			loc := fmt.Sprintf("%s · gestures[%d]", name, i)
			if fields, ok := row.(map[string]any); ok {
				if v, set := fields["require_end_inside"]; set {
					if _, ok := v.(bool); !ok {
						return c, fmt.Errorf("%s · require_end_inside 需要布尔值 true 或 false", loc)
					}
				}
			}
			var raw struct {
				swipeFilter
				Mode      string `json:"action_mode"`
				Condition any    `json:"condition"`
				Action    any    `json:"action"`
				Entity    string `json:"entity"`
				Variables object `json:"variables"`
				Enabled   *bool  `json:"enabled"`
			}
			raw.swipeLimits = limits
			raw.Edge = "any"
			raw.Mode = "latest"
			if err := swipeDecode(row, &raw); err != nil {
				return c, fmt.Errorf("%s · %w", loc, err)
			}
			if !automationID.MatchString(raw.ID) || ids[raw.ID] || len(ids) >= 64 {
				return c, fmt.Errorf("%s · id 无效或重复，最多 64 条", loc)
			}
			ids[raw.ID] = true
			if raw.RequireEndInside && raw.Within == "" {
				return c, fmt.Errorf("%s · require_end_inside: true 需要指定 within 容器", loc)
			}
			if !raw.valid() || slices.Index(directions, raw.Gesture) <= 0 || !slices.Contains(edges, raw.Edge) || len(raw.Exclude) > 16 {
				return c, fmt.Errorf("%s · 方向、边缘或阈值无效，exclude 最多 16 项", loc)
			}
			for _, id := range append([]string{raw.Page, raw.Within, raw.Target}, raw.Exclude...) {
				if id != "" && !nodeID.MatchString(id) {
					return c, fmt.Errorf("%s · 控件 ID 无效", loc)
				}
			}
			if slices.Contains(raw.Exclude, "") || raw.Popup != "" && raw.Popup != "*" && !nodeID.MatchString(raw.Popup) || raw.Entity != "" && !serviceID.MatchString(raw.Entity) {
				return c, fmt.Errorf("%s · 范围或实体无效", loc)
			}
			raw.Ratio = math.Round(raw.Ratio*1000) / 1000
			r := swipeRule{swipeFilter: raw.swipeFilter, program: automationProgram{widget: true, automationRule: automationRule{ID: raw.ID, Mode: raw.Mode, Entity: raw.Entity, Scope: "device", Variables: raw.Variables}}}
			if err := compileActionList(&r.program, raw.Action); err != nil {
				return c, fmt.Errorf("%s · %w", loc, err)
			}
			if raw.Condition != nil {
				cond, err := compileCondition(raw.Condition, 0)
				if err != nil {
					return c, fmt.Errorf("%s · condition · %w", loc, err)
				}
				r.check = cond
				r.flow.inputs(cond)
			}
			if raw.Enabled == nil || *raw.Enabled {
				c.Rules = append(c.Rules, r)
			}
		}
	}
	slices.SortStableFunc(c.Rules, func(a, b swipeRule) int {
		if a.Priority > b.Priority {
			return -1
		}
		if a.Priority < b.Priority {
			return 1
		}
		return 0
	})
	return c, nil
}

func (g *gateway) loadSwipes() error {
	doc := swipeDocument{Tabs: []editor.Tab{{Name: "基础手势", Text: "gestures: []\n"}}}
	if err := optionalJSON(filepath.Join(g.data, "gestures.json"), &doc); err != nil {
		return err
	}
	c, err := compileSwipes(doc)
	if err != nil {
		return err
	}
	c.Epoch = 1
	g.automation.swipes = c
	return nil
}
func (g *gateway) gestureConfig(w http.ResponseWriter, r *http.Request) {
	a := &g.automation
	if r.Method == "GET" {
		a.mu.Lock()
		doc := a.swipes.swipeDocument
		a.mu.Unlock()
		jsonResponse(w, 200, doc)
		return
	}
	var doc swipeDocument
	if !decodeLimited(w, r, &doc, 1<<20) {
		return
	}
	c, err := compileSwipes(doc)
	if err != nil {
		failure(w, 400, err)
		return
	}
	if r.Method == "PUT" {
		a.mu.Lock()
		c.Epoch = a.swipes.Epoch + 1
		path := filepath.Join(g.data, "gestures.json")
		if err = writeJSON(path, doc); err == nil {
			if a.panel != nil {
				err = a.panel.sendSwipeRules(c)
				if err != nil {
					err = errors.Join(err, writeJSON(path, a.swipes.swipeDocument))
				}
			}
			if err == nil {
				a.swipes = c
				for _, d := range a.drafts {
					signalUpdate(d.wake)
				}
			}
		}
		a.mu.Unlock()
		if err != nil {
			failure(w, 500, err)
			return
		}
	}
	jsonResponse(w, 200, object{"count": len(c.Rules)})
}

func indexSwipeNodes(nodes []scene.Node) map[string]widgetTrigger {
	out := map[string]widgetTrigger{}
	var visit func([]scene.Node, []string)
	visit = func(nodes []scene.Node, parents []string) {
		for _, n := range nodes {
			kind := n.Type
			if kind == "" {
				kind = n.Attrs["data-widget"]
			}
			out[n.ID] = widgetTrigger{ID: n.ID, Type: kind, Ancestors: parents, policy: n.Attrs["data-gesture"]}
			if len(n.Children) > 0 {
				visit(n.Children, append([]string{n.ID}, parents...))
			}
		}
	}
	visit(nodes, nil)
	return out
}
func (b *panelActions) sendSwipeRules(c swipeConfig) error {
	// 28 words per filter. 0 = no filter, UINT_MAX = unresolved ID.
	handle := func(id string) uint32 {
		if id == "" {
			return 0
		}
		if id == "*" {
			return ^uint32(1)
		}
		if h := b.project.Scene.Handles[id]; h > 0 {
			return uint32(h)
		}
		return ^uint32(0)
	}
	data := []uint32{30, c.Epoch, uint32(len(c.Rules)), 0}
	for _, r := range c.Rules {
		row := [28]uint32{uint32(slices.Index(directions, r.Gesture)), uint32(slices.Index(edges, r.Edge)), uint32(r.Min), uint32(r.Max), uint32(r.Width), uint32(math.Round(r.Ratio * 1000)), uint32(r.Dead), handle(r.Page), handle(r.Popup), handle(r.Target), handle(r.Within), uint32(len(r.Exclude))}
		if r.RequireEndInside {
			row[0] |= 1 << 31
		}
		for i, id := range r.Exclude {
			row[12+i] = handle(id)
		}
		data = append(data, row[:]...)
	}
	buf, err := binary.Append(nil, binary.LittleEndian, data)
	if err != nil {
		return err
	}
	return b.writePacket(buf)
}

// One sample per completed stroke, positions in logical panel pixels.
type swipeSample struct {
	Epoch                      uint32
	X, Y, EndX, EndY, Duration int
	Page, Popup, Widget        string
	Item, Revision             uint32
	Hit                        string
	// One bit per priority-sorted rule in this epoch. Only the renderer
	// knows the current bounds after layout, scrolling and transforms.
	EndInside [2]uint32 `json:"endInside"`
}
type swipeMotion struct {
	X        int     `json:"start_x"`
	Y        int     `json:"start_y"`
	EndX     int     `json:"end_x"`
	EndY     int     `json:"end_y"`
	DX       int     `json:"dx"`
	DY       int     `json:"dy"`
	Distance int     `json:"distance"`
	Duration int     `json:"duration"`
	Velocity float64 `json:"velocity"`
}
type swipeTrigger struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Direction string `json:"direction"`
	Edge      string `json:"edge"`
}

func (g *gateway) panelSwipe(b *panelActions, data []byte) {
	var w [13]uint32
	if _, err := binary.Decode(data, binary.LittleEndian, &w); err != nil {
		return
	}
	for _, h := range []uint32{w[1], w[9], w[10]} {
		if h != 0 && b.byHandle[h] == "" {
			return
		}
	}
	s := swipeSample{Epoch: w[3], X: int(w[4]), Y: int(w[5]), EndX: int(w[6]), EndY: int(w[7]), Duration: int(w[8]),
		Page: b.byHandle[w[9]], Popup: b.byHandle[w[10]], Widget: b.byHandle[w[1]], Item: w[11], Revision: w[12]}
	if len(data) >= 56 {
		hit := binary.LittleEndian.Uint32(data[52:])
		s.Hit = b.byHandle[hit]
		if s.Hit == "" && (hit != 0 || len(data) == 56) {
			return
		}
	}
	if len(data) == 64 {
		s.EndInside[0] = binary.LittleEndian.Uint32(data[56:])
		s.EndInside[1] = binary.LittleEndian.Uint32(data[60:])
	}
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	g.mu.Lock()
	valid := a.panel == b && g.panel.task == b.task && g.project.Revision == b.project.Revision
	g.mu.Unlock()
	if valid {
		_ = g.swipeLocked(b.runtime, b.project, s, w[2], nil, nil)
	}
}
func (s swipeSample) match(r swipeFilter, widget widgetTrigger, m *swipeMotion) *swipeTrigger {
	contains := func(id string) bool { return id == s.Widget || slices.Contains(widget.Ancestors, id) }
	if r.Page != "" && r.Page != s.Page || r.Popup != s.Popup && !(s.Popup != "" && r.Popup == "*") || r.Target != "" && r.Target != s.Widget || r.Within != "" && !contains(r.Within) || slices.ContainsFunc(r.Exclude, contains) {
		return nil
	}
	x, y := math.Abs(float64(m.DX)), math.Abs(float64(m.DY))
	if m.Distance < r.Min || m.Duration > r.Max || x == y || max(x, y)*1000 < min(x, y)*math.Round(r.Ratio*1000) {
		return nil
	}
	dir := "right"
	if m.DX < 0 {
		dir = "left"
	}
	if y > x {
		dir = "down"
		if m.DY < 0 {
			dir = "up"
		}
	}
	if "swipe_"+dir != r.Gesture {
		return nil
	}
	edge := "none"
	for i, v := range []int{s.X, 1279 - s.X, s.Y, 799 - s.Y} {
		if v < r.Width && (r.Edge == "any" || r.Edge == edges[i+1]) {
			edge = edges[i+1]
			break
		}
	}
	if r.Edge != "any" && edge == "none" {
		return nil
	}
	return &swipeTrigger{r.ID, r.Gesture, dir, edge}
}

// Called with automation.mu held. Conditions may run JS, so dispatch them on
// the same bounded scheduler. Never block the IPC reader or a UI ack on JS.
func (g *gateway) swipeLocked(rt *automationRuntime, p project, s swipeSample, seq uint32, device context.Context, done func(error)) error {
	c := g.automation.swipes
	widget, ok := p.swipeNodes[s.Widget]
	if c.Epoch != s.Epoch || s.Widget != "" && !ok || s.Duration < 0 || s.Duration > 10000 || min(s.X, s.EndX, s.Y, s.EndY) < 0 || max(s.X, s.EndX) >= 1280 || max(s.Y, s.EndY) >= 800 {
		return errors.New("手势已过期或坐标无效")
	}
	m := &swipeMotion{X: s.X, Y: s.Y, EndX: s.EndX, EndY: s.EndY, DX: s.EndX - s.X, DY: s.EndY - s.Y, Duration: s.Duration}
	m.Distance = int(max(math.Abs(float64(m.DX)), math.Abs(float64(m.DY))))
	m.Velocity = float64(m.Distance) * 1000 / float64(max(1, m.Duration))
	t := automationTrigger{Kind: "swipe", Page: s.Page, Popup: s.Popup, Touch: m, sequence: seq, device: device}
	if ok {
		for node := widget; ; {
			if node.policy == "block" {
				return errors.New("控件已阻止全局手势")
			}
			if node.policy == "allow" || len(node.Ancestors) == 0 {
				break
			}
			node = p.swipeNodes[node.Ancestors[0]]
		}
		t.Widget = &widget
	}
	if s.Item != 0 {
		keys := p.Actions[s.Widget].Buttons
		if s.Item > uint32(len(keys)) {
			return errors.New("手势按键无效")
		}
		key := *keys[s.Item-1].Button
		var err error
		key.Key, key.Item, err = p.lists.lookup(s.Widget, s.Revision, key.Index)
		if err != nil {
			return err
		}
		t.Button = &key
	}
	type candidate struct {
		rule    *swipeRule
		trigger automationTrigger
	}
	var candidates []candidate
	// A disabled child can yield to an ancestor, but an exclude on the
	// original hit still applies even if a lower priority rule also matched.
	hit := widget
	if s.Hit != "" {
		h, found := p.swipeNodes[s.Hit]
		if !found || s.Item != 0 || (s.Widget != "" && !slices.Contains(h.Ancestors, s.Widget)) {
			return errors.New("手势起点与接收控件不匹配")
		}
		hit = h
	}
	for i := range c.Rules {
		r := &c.Rules[i]
		// Filter before the unconditional-rule shortcut. An out-of-bounds
		// child must neither run its condition nor mask a parent candidate.
		if r.RequireEndInside && s.EndInside[i/32]&(1<<uint(i%32)) == 0 {
			continue
		}
		if s.Hit != "" && slices.ContainsFunc(r.Exclude, func(id string) bool {
			return id == s.Hit || slices.Contains(hit.Ancestors, id)
		}) {
			continue
		}
		t.Gesture = s.match(r.swipeFilter, widget, m)
		if t.Gesture != nil {
			candidates = append(candidates, candidate{r, t})
			if r.check == nil {
				break
			}
		}
	}
	submit := func(k candidate) error {
		return g.submitGestureLocked(rt, &k.rule.program, k.trigger, fmt.Sprintf("gesture:%d:%s", rt.sessionID, k.rule.ID), done)
	}
	if len(candidates) == 0 {
		if done != nil {
			done(nil)
		}
		return nil
	}
	if candidates[0].rule.check == nil {
		return submit(candidates[0])
	}
	gen := rt.generation
	var pick *candidate
	j := &actionJob{actionRecord: actionRecord{Event: "swipe", Source: fmt.Sprintf("gesture-select:%d", rt.sessionID)}, owner: rt, mode: "queued", interactive: true, parent: device}
	j.run = func(ctx context.Context, j *actionJob) error {
		for i, k := range candidates {
			if k.rule.check != nil {
				x := &actionExecution{g: g, ctx: ctx, job: j, rt: rt, generation: gen, p: k.rule.program, trigger: k.trigger}
				yes, err := x.matches(k.rule.check, x.observeFlow(&k.rule.flow))
				if err != nil {
					return err
				}
				if !yes {
					continue
				}
			}
			pick = &candidates[i]
			break
		}
		return nil
	}
	j.done = func(err error) {
		if err == nil && pick != nil && gen == rt.generation && c.Epoch == g.automation.swipes.Epoch {
			err = submit(*pick)
			if err == nil {
				return
			}
		}
		if done != nil {
			done(err)
		}
	}
	return g.submitActionLocked(j)
}
