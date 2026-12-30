// Package deviceassistant resolves local requests to a single, bounded intent.
// It never executes actions. The gateway must recheck permissions, availability
// and capability-specific ranges before offering or confirming any write.
package deviceassistant

import (
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/deviceassistant/encoder"
)

type Device struct {
	ID, Name, Area, Domain  string
	Aliases                 []string
	Parent                  string
	Options                 []string
	FeedbackID, DeviceClass string
	ReadOnly, Default       bool
}

type Candidate struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Score  float64 `json:"score"`
	Detail string  `json:"detail,omitempty"`
}

type Result struct {
	ID, Intent, Reason string
	Mode               string
	Semantic           bool
	Value              float64
	Candidates         []Candidate
	IDs                []string
	Detail             string
}

type Embedder interface {
	Encode(string) ([]float32, error)
}

type entry struct {
	id, name, domain    string
	location            Location
	kind                deviceKind
	readonly, preferred bool
	feedback            *entry
	paired              bool
	keys                []string
	parent              string
	options             []string
	vectors             [][]float32
}

type Index struct {
	Location  Location
	entries   []entry
	cache     map[string][]float32
	dimension int
}

func NewIndex() *Index { return &Index{} }

// Exclusions have no vectors, scores or candidates. An explicit excluded
// name must not fall through to a similarly named enabled device.
type Exclusions map[string]bool

func (x Exclusions) Add(area, name string) {
	if key := canonical(name); key != "" {
		x[key] = true
		x[canonical(area)+key] = true
	}
}

func (x Exclusions) Matches(text string) bool {
	if len(x) == 0 {
		return false
	}
	if target, _, _ := optionPhrase(text); target != "" && x[target] {
		return true
	}
	q, _ := parse(text)
	if q.timer {
		for _, suffix := range []string{"定时器", "倒计时", "计时器", "定时"} {
			if x[q.target+suffix] {
				return true
			}
		}
	}
	return x[q.target] || x[canonical(text)]
}

var timerLabels = strings.NewReplacer("定时器", "", "倒计时", "", "计时器", "", "定时", "")

var (
	floor      = regexp.MustCompile("([零一二三四五六七八九十两0-9]+)(楼|层|f)")
	room       = regexp.MustCompile("客厅|主卧|次卧|客卧|客房|卧室|餐厅|饭厅|厨房|阳台|卫生间|浴室|厕所|卫浴|书房|走廊|过道|玄关|大门|车库|楼梯|露台|花园|儿童房|储物间|衣帽间|洗手间|卧房|门厅|户外|庭院|院子|室外|机房|影音室|活动室|洗衣房")
	roomWords  = strings.NewReplacer("洗手间", "卫生间", "卧房", "卧室", "户外", "室外", "客房", "客卧", "饭厅", "餐厅", "浴室", "卫生间", "厕所", "卫生间", "卫浴", "卫生间", "过道", "走廊")
	separators = strings.NewReplacer("·", "", "-", "", "_", "", "，", "", ",", "", "。", "", "、", "", "的", "", "：", "", ":", "")
)

func canonical(text string) string {
	s := separators.Replace(clean(text))
	return floor.ReplaceAllStringFunc(s, func(label string) string {
		slots := floor.FindStringSubmatch(label)
		if n, ok := numeric(slots[1]); ok {
			return strconv.Itoa(int(n)) + "楼"
		}
		return label
	})
}

func normalize(x []float32, size int) ([]float32, error) {
	if len(x) == 0 || size != 0 && len(x) != size {
		return nil, errors.New("语义模型向量尺寸不一致")
	}
	norm := 0.
	for _, v := range x {
		norm += float64(v) * float64(v)
	}
	if norm <= 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
		return nil, errors.New("语义模型返回无效向量")
	}
	out := make([]float32, len(x))
	inv := 1 / math.Sqrt(norm)
	for j, v := range x {
		out[j] = float32(float64(v) * inv)
	}
	return out, nil
}

// Update is serialized with Resolve by the owner. Cached vectors are keyed by
// the complete input string, not device ID. A model replacement requires a new
// Index. A nil embedder builds a purely lexical and category index.
func (idx *Index) Update(ctx context.Context, devices []Device, model Embedder) error {
	local := idx.Location.normalized()
	next := Index{Location: idx.Location, cache: make(map[string][]float32)}
	seen := make(map[string]bool)
	for _, device := range devices {
		if device.ID == "" || seen[device.ID] {
			return errors.New("设备 ID 重复或为空")
		}
		seen[device.ID] = true
		item := entry{parent: device.Parent, options: device.Options, id: device.ID, name: device.Name, domain: device.Domain, readonly: device.ReadOnly, preferred: device.Default}
		if item.domain == "" {
			item.domain, _, _ = strings.Cut(device.ID, ".")
		}
		area := canonical(device.Area)
		item.location = deviceLocation(area, canonical(device.Name+device.Parent), local)
		if item.location == (Location{}) {
			for _, alias := range device.Aliases {
				if l := deviceLocation("", canonical(alias), local); l != (Location{}) {
					item.location = l
					break
				}
			}
		}
		item.kind = inferKind(item.domain, device.DeviceClass, device.Name, device.Aliases)
		for j, label := range append([]string{device.Name}, device.Aliases...) {
			if err := ctx.Err(); err != nil {
				return err
			}
			label = strings.TrimSpace(label)
			key := canonical(label)
			if key == "" || slices.Contains(item.keys, key) {
				continue
			}
			item.keys = append(item.keys, key)

			if area != "" && !strings.Contains(key, area) {
				item.keys = append(item.keys, area+key)
				if j == 0 {
					label = strings.TrimSpace(device.Area) + label
				}
			}
			if model == nil {
				continue
			}
			vector, ok := next.cache[label]
			if !ok {
				vector, ok = idx.cache[label]
			}
			if !ok {
				raw, err := model.Encode(label)
				if err == nil {
					if vector, err = normalize(raw, next.dimension); err != nil {
						return err
					}
				} else if !errors.Is(err, encoder.ErrTooLong) && !errors.Is(err, encoder.ErrNoTokens) {
					return err
				}
			}
			next.cache[label] = vector
			if vector != nil {
				next.dimension = len(vector)
				item.vectors = append(item.vectors, vector)
			}
		}
		next.entries = append(next.entries, item)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Only explicit one-to-one links within the authorized index can join two roles.
	inputs := map[string]*entry{}
	uses := map[string]int{}
	for i, d := range devices {
		if d.FeedbackID != "" {
			uses[d.FeedbackID]++
		}
		if next.entries[i].domain == "binary_sensor" {
			inputs[d.ID] = &next.entries[i]
		}
	}
	for i, d := range devices {
		e := &next.entries[i]
		if in := inputs[d.FeedbackID]; in != nil && uses[d.FeedbackID] == 1 && e.domain == "switch" {
			e.feedback = in
			in.paired = true
			if e.kind.group == "" {
				e.kind = in.kind
			}
			if e.location.Room == "" {
				e.location.Room = in.location.Room
			}
			if e.location.Floor == "" {
				e.location.Floor = in.location.Floor
			}
		}
	}
	*idx = next
	return nil
}

func (e *entry) has(part string) bool {
	for _, key := range e.keys {
		if strings.Contains(roomWords.Replace(key), part) {
			return true
		}
	}
	return false
}

func (e *entry) check(q request, text string) (string, string) {
	act := q.action
	if q.hvac {
		if e.domain == "climate" {
			return act, ""
		}
		return "", "请指定支持运行模式的空调"
	}
	if e.domain == "timer" && q.timer {
		return act, ""
	}
	switch act {
	case "query":
		if strings.Contains(text, "湿度") && e.kind.group != "湿度" && !e.has("湿度") ||
			queryTemp.MatchString(text) && e.domain != "climate" && e.kind.group != "温度" && !e.has("温度") && !e.has("室温") {
			return "", "读数类型不匹配，请说明传感器名称"
		}
		return act, ""
	case "on", "off":
		switch e.domain {
		case "light", "fan", "switch", "climate":
			return act, ""
		}
	case "set_temperature":
		if e.domain == "climate" {
			return act, ""
		}
	case "set_brightness", "set_percentage", "percent":
		if q.value != math.Trunc(q.value) {
			return "", "请使用整数百分比"
		}
		if act != "set_percentage" && e.domain == "light" {
			return "set_brightness", ""
		}
		if act != "set_brightness" && e.domain == "fan" {
			return "set_percentage", ""
		}
	}
	return "", "目标设备不支持此操作"
}
