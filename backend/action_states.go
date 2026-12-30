package main

import (
	"encoding/json"
	"slices"

	"github.com/dop251/goja"
	"rock3c_lvgl_hmi/backend/binding"
)

// One immutable observation per action step. Only copy the entities JS reads.
// A template can mutate its own copy, including nested arrays, but never the
// gateway's attributes. Repeated reads and the entity alias share the copy.
type actionStates struct {
	watch  *actionObservation
	vm     *goja.Runtime
	source map[string]binding.Entity
	remote *actionRegistry
	values map[string]goja.Value
}

func (s *actionStates) load(id string) (goja.Value, error) {
	if s.watch != nil && id != "" {
		s.watch.entities[id] = true
	}
	if v, ok := s.values[id]; ok {
		return v, nil
	}
	e, ok := lookupActionEntity(s.source, s.remote, id)
	if !ok {
		return nil, nil
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	var copy map[string]any
	if err = json.Unmarshal(raw, &copy); err != nil {
		return nil, err
	}
	v := s.vm.ToValue(copy)
	s.Set(id, v)
	return v, nil
}
func (s *actionStates) Get(id string) goja.Value {
	v, err := s.load(id)
	if err != nil {
		panic(s.vm.NewTypeError("无法复制实体 %s: %v", id, err))
	}
	return v
}
func (s *actionStates) Has(id string) bool {
	if s.watch != nil {
		s.watch.entities[id] = true
	}
	if v, ok := s.values[id]; ok {
		return v != nil
	}
	_, ok := lookupActionEntity(s.source, s.remote, id)
	return ok
}
func (s *actionStates) Set(id string, v goja.Value) bool {
	if s.values == nil {
		s.values = make(map[string]goja.Value)
	}
	s.values[id] = v
	return true
}
func (s *actionStates) Delete(id string) bool { return s.Set(id, nil) }
func (s *actionStates) Keys() []string {
	if s.watch != nil {
		s.watch.keys = true
	}
	size := len(s.source)
	if s.remote != nil {
		size += s.remote.size
	}
	keys := make([]string, 0, size)
	for id := range s.source {
		if s.Has(id) {
			keys = append(keys, id)
		}
	}
	if s.remote != nil {
		for _, part := range s.remote.parts {
			for id := range part {
				if _, shadow := s.source[id]; !shadow && s.Has(id) {
					keys = append(keys, id)
				}
			}
		}
	}
	for id, v := range s.values {
		if _, ok := lookupActionEntity(s.source, s.remote, id); !ok && v != nil {
			keys = append(keys, id)
		}
	}
	slices.Sort(keys)
	return keys
}
