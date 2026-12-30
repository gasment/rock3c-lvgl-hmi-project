package binding

import (
	"reflect"
	"slices"
	"strings"
	"sync"
)

// A Collection indexes the immutable source shared by template workers and
// action snapshots. Array values (including native slices) retain their type.
type Collection struct {
	raw  any
	keys []string
}
type collectionRef struct{ entity, path string }
type collectionCache struct{ entries sync.Map }
type collectionEntry struct {
	once  sync.Once
	value *Collection
}

// WithCollections scopes the shared index to a single update.
func (s Snapshot) WithCollections() Snapshot {
	if s.collections == nil {
		s.collections = &collectionCache{}
	}
	return s
}

func (s Snapshot) Collection(entity, path string) *Collection {
	ref := collectionRef{entity, path}
	if s.collections == nil {
		return s.collection(ref)
	}
	v, ok := s.collections.entries.Load(ref)
	if !ok {
		v, _ = s.collections.entries.LoadOrStore(ref, &collectionEntry{})
	}
	e := v.(*collectionEntry)
	e.once.Do(func() { e.value = s.collection(ref) })
	return e.value
}

func field(v any, k string) any {
	m := reflect.ValueOf(v)
	if m.Kind() != reflect.Map || m.Type().Key().Kind() != reflect.String {
		return nil
	}
	val := m.MapIndex(reflect.ValueOf(k).Convert(m.Type().Key()))
	if !val.IsValid() {
		return nil
	}
	return val.Interface()
}

func (s Snapshot) collection(ref collectionRef) *Collection {
	e := s.States[ref.entity]
	raw := e.State
	if ref.path != "entity.state" {
		raw = e.Attributes
		for _, k := range strings.Split(strings.TrimPrefix(ref.path, "entity.attributes."), ".") {
			raw = field(raw, k)
		}
	}
	c := &Collection{raw: raw}
	v := reflect.ValueOf(raw)
	if v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String {
		c.keys = make([]string, 0, v.Len())
		for it := v.MapRange(); it.Next(); {
			c.keys = append(c.keys, it.Key().String())
		}
		slices.SortFunc(c.keys, compareKey)
	}
	return c
}

// Compare ASCII digit runs by magnitude without integer overflow. Ties such
// as 2 / 02 are broken by length, so order never depends on Go map iteration.
func compareKey(a, b string) int {
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for len(a) > 0 && len(b) > 0 {
		if digit(a[0]) && digit(b[0]) {
			i, j := 1, 1
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) - len(y)
			}
			if x != y {
				return strings.Compare(x, y)
			}
			if i != j {
				return i - j
			}
			a, b = a[i:], b[j:]
		} else {
			if a[0] != b[0] {
				return int(a[0]) - int(b[0])
			}
			a, b = a[1:], b[1:]
		}
	}
	return len(a) - len(b)
}

func (c *Collection) Row(i int) (key, item any, ok bool) {
	if c == nil || i < 0 {
		return
	}
	if c.keys != nil {
		if i >= len(c.keys) {
			return
		}
		key = c.keys[i]
		item = field(c.raw, c.keys[i])
	} else {
		v := reflect.ValueOf(c.raw)
		if (v.Kind() != reflect.Array && v.Kind() != reflect.Slice) || i >= v.Len() {
			return
		}
		key, item = i, v.Index(i).Interface()
	}
	if item == nil {
		return key, nil, false
	}
	switch v := reflect.ValueOf(item); v.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer:
		if v.IsNil() {
			return key, nil, false
		}
	}
	return key, item, true
}
