package deviceassistant

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/deviceassistant/encoder"
)

type match struct {
	device, route    *entry
	intent, method   string
	exact, preferred bool
	score, semantic  float64
}

func similarity(a, b []float32) float64 {
	sum := 0.
	for i, v := range a {
		sum += float64(v) * float64(b[i])
	}
	return max(-1, min(1, sum))
}

func (e *entry) best(v []float32) float64 {
	score := -1.
	for _, x := range e.vectors {
		score = max(score, similarity(v, x))
	}
	return score
}

func (e *entry) fits(loc Location) bool {
	return (loc.Floor == "" || loc.Floor == e.location.Floor || e.location.Floor == "" && e.has(loc.Floor)) &&
		(loc.Room == "" || loc.Room == e.location.Room || e.location.Room == "" && e.has(loc.Room))
}

func (k deviceKind) accepts(other deviceKind) bool {
	return k.group == "" || k.group == other.group && (k.sub == "" || k.sub == other.sub)
}

func (m match) candidate() Candidate {
	d := m.device
	detail := m.method
	if m.semantic > 0 {
		detail += fmt.Sprintf(" · 语义 %.3f", m.semantic)
	}
	if d.location != (Location{}) {
		detail += " · " + d.location.Floor + d.location.Room
	}
	if d.kind.group != "" {
		detail += " · " + d.kind.String()
	}
	if d.feedback != nil {
		detail += " · 控制 " + d.id + " / 反馈 " + d.feedback.id
	}
	if m.preferred {
		detail += " · 同类默认"
	}
	return Candidate{ID: m.route.id, Name: m.route.name, Score: m.score, Detail: detail}
}

func (idx *Index) Resolve(text string, model Embedder) (Result, error) {
	if r, handled := idx.resolveOption(text); handled {
		return r, nil
	}
	q, why := parse(text)
	if why != "" {
		return Result{Reason: why}, nil
	}
	if len(idx.entries) == 0 {
		return Result{Reason: "请先添加可查询或控制的设备"}, nil
	}
	a := idx.describe(q.target)
	bareTimer := q.timer && q.target == a.Floor+a.Room
	if bareTimer {
		a.simple = true
	}
	loc := idx.Location.normalized()
	if q.all {
		loc = Location{}
	}
	r := Result{Detail: "目标 " + q.target}
	if q.timer {
		r.Detail += " · 定时器"
	}
	if a.kind.group != "" {
		r.Detail += " · 类别 " + a.kind.String()
	}
	if loc != (Location{}) {
		r.Detail += " · 面板 " + loc.Floor + loc.Room
	}
	if q.action == "query" && strings.Contains(q.target, "有电") && a.kind.group == "插座" {
		r.Reason = "插座开关状态不能确认是否有电，请查询具体插座的开关状态"
		return r, nil
	}
	var hits []match
	// Exact mentions of a read-only or unsupported entity must never redirect
	// a write to its closest controllable neighbour.
	exactFound := false
	reject := ""
	for i := range idx.entries {
		e := &idx.entries[i]
		direct := slices.Contains(e.keys, q.target)
		// Legacy timer aliases are queryable by exact name. Generic appliance
		// requests must never pick a similarly named timer or vice versa.
		if e.paired || q.timer && e.domain != "timer" || !q.timer && e.domain == "timer" && !(q.action == "query" && direct && !a.simple) {
			continue
		}
		if bareTimer {
			direct = false
		}
		if q.timer && !bareTimer && !direct {
			// An omitted floor or room is matched separately using the entity location.
			name := withoutLocation(q.target, a.Location)
			direct = slices.ContainsFunc(e.keys, func(k string) bool { return name != "" && withoutLocation(timerLabels.Replace(k), e.location) == name })
		}
		input := e.feedback != nil && slices.Contains(e.feedback.keys, q.target)
		exact := direct || input
		if !e.fits(a.Location) {
			continue
		}
		if exact {
			exactFound = true
		}
		if !exact && !a.kind.accepts(e.kind) {
			continue
		}
		route := e
		if q.action == "query" && e.feedback != nil && (!direct || !strings.HasSuffix(q.target, "控制")) {
			route = e.feedback
		}
		intent, reason := e.check(q, text)
		if q.action != "query" && (e.readonly || input && !direct || strings.HasSuffix(q.target, "反馈") && !direct) {
			intent, reason = "", "该设备仅允许查询"
		}
		if intent == "" {
			reject = reason
		}
		// Keep read-only matches until after location resolution. Otherwise
		// "开灯" on a query-only floor could operate another floor's light.
		hits = append(hits, match{device: e, route: route, intent: intent, exact: exact})
	}
	// A bare category is not a unique name. A light called "灯" must not
	// obscure other lights in the same room, even if the name is an exact hit.
	generic := a.simple && a.kind.sub == ""
	if exactFound && (!generic || !slices.ContainsFunc(hits, func(m match) bool { return m.exact && m.device.kind.group == a.kind.group })) {
		hits = slices.DeleteFunc(hits, func(m match) bool { return !m.exact })
	} else if generic {
		hits = slices.DeleteFunc(hits, func(m match) bool { return !a.kind.accepts(m.device.kind) })
	}
	if len(hits) == 0 && q.timer {
		r.Reason = "未找到对应的定时器，请核对名称和 timer 实体授权"
		return r, nil
	}
	if len(hits) == 0 {
		r.Reason = "未找到符合区域、设备类型和操作权限的目标，请核对设备名称或授权"
		return r, nil
	}
	structured := a.simple || exactFound
	if q.all && !structured {
		r.Reason = "请说明要查询的设备类别和区域"
		return r, nil
	}
	// Panel context fills missing dimensions only. Explicitly naming a
	// different floor does not imply the same room on that floor.
	preferFloor, preferRoom := "", ""
	if a.Floor == "" {
		preferFloor = loc.Floor
	}
	if a.Room == "" && (a.Floor == "" || a.Floor == loc.Floor) {
		preferRoom = loc.Room
	}
	prefer := func(value string, room bool) {
		if value == "" {
			return
		}
		same := func(m match) bool {
			if room {
				return m.device.location.Room == value
			}
			return m.device.location.Floor == value
		}
		if slices.ContainsFunc(hits, same) {
			hits = slices.DeleteFunc(hits, func(m match) bool { return !same(m) })
		}
	}
	if structured {
		prefer(preferFloor, false)
		prefer(preferRoom, true)
	}
	before := len(hits)
	hits = slices.DeleteFunc(hits, func(m match) bool { return m.intent == "" })
	r.Detail += fmt.Sprintf(" · 区域及类别匹配 %d 个，权限及能力通过 %d 个", before, len(hits))
	if len(hits) == 0 {
		r.Reason = reject
		return r, nil
	}
	if q.action != "query" && (len(floor.FindAllString(q.target, 2)) > 1 || len(room.FindAllString(q.target, 2)) > 1) {
		r.Reason = "请一次指定一个区域"
		return r, nil
	}
	// Open-ended descriptions need semantic retrieval. Exact names and
	// unambiguous category phrases are deterministic, including without NPU.
	if !structured {
		if q.hvac || q.timer && q.action != "query" || model == nil || idx.dimension == 0 || q.target == a.Floor+a.Room {
			r.Reason = "未匹配到设备，请使用完整名称或设置别名"
			return r, nil
		}
		raw, err := model.Encode(q.target)
		if errors.Is(err, encoder.ErrNoTokens) || errors.Is(err, encoder.ErrTooLong) {
			r.Reason = err.Error()
			return r, nil
		}
		if err != nil {
			return Result{}, err
		}
		v, err := normalize(raw, idx.dimension)
		if err != nil {
			return Result{}, err
		}
		r.Semantic = true
		for i := range hits {
			m := &hits[i]
			m.semantic = m.device.best(v)
			if q.action == "query" && m.device.feedback != nil {
				m.semantic = max(m.semantic, m.device.feedback.best(v))
			}
		}
	}
	sameArea := hits[0].device.location.Room != ""
	for _, m := range hits[1:] {
		sameArea = sameArea && m.device.location == hits[0].device.location
	}
	defaults := 0
	for i := range hits {
		m := &hits[i]
		d := m.device
		m.method = "类别匹配"
		if m.exact {
			m.method = "名称或别名命中"
		}
		if r.Semantic {
			m.method = "语义检索"
		}
		m.preferred = generic && !bareTimer && sameArea && q.action != "query" && d.preferred
		if m.preferred {
			defaults++
		}
		// Renormalize over available signals. Missing NPU or location data is
		// not negative evidence. Cosine confidence is also checked separately.
		sum, weight := 0., 0.
		add := func(w, value float64) { sum += w * value; weight += w }
		if m.exact && !generic {
			add(35, 1)
		} else if a.kind.group != "" || bareTimer {
			add(35, .9)
		}
		if r.Semantic {
			add(30, m.semantic)
		}
		if a.Room != "" || preferRoom != "" && d.location.Room == preferRoom {
			add(20, 1)
		}
		if a.Floor != "" || preferFloor != "" && d.location.Floor == preferFloor {
			add(10, 1)
		}
		if generic && !bareTimer && sameArea && q.action != "query" {
			if m.preferred {
				add(5, 1)
			} else {
				add(5, 0)
			}
		}
		m.score = sum / weight
	}
	slices.SortFunc(hits, func(a, b match) int {
		if a.preferred != b.preferred {
			if a.preferred {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.route.id, b.route.id)
	})
	for _, h := range hits[:min(len(hits), 5)] {
		r.Candidates = append(r.Candidates, h.candidate())
	}
	win := hits[0]
	if r.Semantic && (win.semantic < .65 || win.score < .65) {
		r.Reason = "未可靠匹配到设备，请补充名称或别名"
		return r, nil
	}
	if len(hits) > 1 {
		// A location boost cannot erase a close semantic runner-up.
		ambiguous := !r.Semantic || win.score-hits[1].score < .03 || slices.ContainsFunc(hits[1:], func(m match) bool { return win.semantic-m.semantic < .03 })
		switch {
		case q.action == "query" && a.simple:
			r.Intent = "query"
			for _, m := range hits {
				r.IDs = append(r.IDs, m.route.id)
			}
			r.Detail += fmt.Sprintf(" · 同类查询 %d 台", len(hits))
			return r, nil
		case defaults == 1:
			r.Detail += " · 已选择同区域唯一默认设备"
		case ambiguous:
			names := []string{}
			for _, h := range hits[:min(len(hits), 3)] {
				if slices.Contains(names, h.device.name) {
					r.Reason = "多个设备同名，请在控制助手中设置不同的别名后重试"
					return r, nil
				}
				names = append(names, h.device.name)
			}
			r.Reason = "请说明楼层、房间或具体设备名。候选有" + strings.Join(names, "、")
			return r, nil
		}
	}
	r.ID, r.Intent, r.Value = win.route.id, win.intent, q.value
	r.Mode = q.mode
	return r, nil
}

func withoutLocation(s string, l Location) string {
	return strings.Replace(strings.Replace(roomWords.Replace(s), l.Floor, "", 1), l.Room, "", 1)
}
