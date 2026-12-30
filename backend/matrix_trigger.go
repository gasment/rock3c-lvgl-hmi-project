package main

import (
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor/widget"
)

type widgetTrigger struct {
	policy    string
	Type      string   `json:"type,omitempty"`
	Ancestors []string `json:"ancestors,omitempty"`
	ID        string   `json:"id"`
}

// Only the source revision crosses the display boundary. The entity registry
// replaces payloads atomically, so the source and ordered keys stay paired for delayed actions.
type matrixSource struct {
	entity string
	path   string
}
type matrixRows struct {
	revision uint32
	rows     map[string]*binding.Collection
	selected map[string]string
}
type matrixLists struct {
	sources map[string]matrixSource
	mu      sync.Mutex
	next    uint32
	history [8]matrixRows
}

func newMatrixLists(groups map[string][]widget.ButtonAction) *matrixLists {
	var l *matrixLists
	for id, keys := range groups {
		if len(keys) == 0 || keys[0].ItemsPath == "" {
			continue
		}
		if l == nil {
			l = &matrixLists{sources: map[string]matrixSource{}}
		}
		entity, _ := keys[0].Config["entity"].(string)
		l.sources[id] = matrixSource{entity, keys[0].ItemsPath}
	}
	return l
}

func (l *matrixLists) capture(s binding.Snapshot, changed []string, first bool) uint32 {
	return l.captureDisplay(s, changed, first, nil)
}
func (l *matrixLists) captureDisplay(s binding.Snapshot, changed []string, first bool, engine *binding.Engine) uint32 {
	if l == nil {
		return 0
	}
	if !first && !slices.Contains(changed, "*") {
		dirty := false
		// Published revision maps are immutable. Avoid rebuilding them
		// for unrelated state changes (including the clock tick).
		var previous map[string]string
		for id, src := range l.sources {
			entity := src.entity
			if binding.IsDynamicEntity(entity) {
				if previous == nil {
					l.mu.Lock()
					previous = l.history[l.next%8].selected
					l.mu.Unlock()
				}
				entity = engine.SelectedEntity(id, entity)
				dirty = previous[id] != entity
			}
			if dirty || slices.Contains(changed, entity) {
				dirty = true
				break
			}
		}
		if !dirty {
			return 0
		}
	}
	s = s.WithCollections()
	rows := make(map[string]*binding.Collection, len(l.sources))
	var selected map[string]string
	for id, src := range l.sources {
		entity := engine.SelectedEntity(id, src.entity)
		if binding.IsDynamicEntity(src.entity) {
			if selected == nil {
				selected = map[string]string{}
			}
			selected[id] = entity
		}
		rows[id] = s.Collection(entity, src.path)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.history[l.next%8]
	if reflect.DeepEqual(prev.selected, selected) && reflect.DeepEqual(prev.rows, rows) {
		if first {
			return prev.revision
		}
		return 0
	}
	l.next++
	if l.next == 0 {
		l.next++
	}
	l.history[l.next%8] = matrixRows{l.next, rows, selected}
	return l.next
}

func (l *matrixLists) lookup(id string, revision uint32, index int) (any, any, error) {
	if l == nil || revision == 0 {
		return nil, nil, nil
	}
	if _, ok := l.sources[id]; !ok {
		return nil, nil, nil
	}
	l.mu.Lock()
	entry := l.history[revision%8]
	l.mu.Unlock()
	if entry.revision != revision {
		return nil, nil, errors.New("列表快照已过期，请重新选择")
	}
	key, item, ok := entry.rows[id].Row(index)
	if !ok {
		return nil, nil, errors.New("列表下标无效")
	}
	return key, item, nil
}

type buttonView struct {
	Text, Text2, Text3, Text4, Image string
	Checked                          bool
}
type matrixGesture struct {
	Revision       uint32
	Previous       uint32 // one based, zero means no previous selection
	Current, Prior buttonView
}

// BM1..BM3: header, then current and previous snapshots with 2..4 texts and image.
func parseMatrixGesture(raw string) (*matrixGesture, error) {
	bad := errors.New("按键快照无效")
	if len(raw) < 18 || raw[:3] != "\x00BM" || raw[3] < '1' || raw[3] > '3' || raw[12] > 3 {
		return nil, bad
	}
	stride := 2 + int(raw[3]-'0')
	parts := strings.SplitN(raw[13:], "\x00", 2*stride+1)
	if len(parts) != 2*stride {
		return nil, bad
	}
	view := func(i int) buttonView {
		v := parts[i*stride : (i+1)*stride]
		b := buttonView{Text: v[0], Text2: v[1], Image: v[stride-1], Checked: raw[12]&(1<<i) != 0}
		if stride >= 4 {
			b.Text3 = v[2]
		}
		if stride >= 5 {
			b.Text4 = v[3]
		}
		return b
	}
	return &matrixGesture{binary.LittleEndian.Uint32([]byte(raw[4:8])), binary.LittleEndian.Uint32([]byte(raw[8:12])), view(0), view(1)}, nil
}

func (p project) matrixEvent(id string, item uint32, g *matrixGesture) (*buttonTrigger, error) {
	keys := p.Actions[id].Buttons
	snapshot := func(n uint32, v buttonView) (*buttonTrigger, error) {
		valid := func(s string, limit int) bool {
			return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
		}
		if n == 0 || n > uint32(len(keys)) || !valid(v.Text, 1024) || !valid(v.Text2, 1024) || !valid(v.Text3, 1024) || !valid(v.Text4, 1024) || !valid(v.Image, 96) {
			return nil, errors.New("按键快照字段无效")
		}
		b := *keys[n-1].Button
		b.Text, b.Text2, b.Checked, b.Image = v.Text, v.Text2, v.Checked, v.Image
		b.Text3, b.Text4 = v.Text3, v.Text4
		for _, slot := range [...]*string{&b.Text, &b.Text2, &b.Text3, &b.Text4} {
			if *slot == " " {
				*slot = ""
			}
		}
		if b.Image == "none" {
			b.Image = ""
		}
		var err error
		b.Key, b.Item, err = p.lists.lookup(id, g.Revision, b.Index)
		return &b, err
	}
	to, err := snapshot(item, g.Current)
	if err != nil {
		return nil, err
	}
	b := *to
	b.To = to
	if g.Previous != 0 {
		b.From, err = snapshot(g.Previous, g.Prior)
	}
	return &b, err
}
