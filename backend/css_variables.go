package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/csslv"
)

const cssVariablesFile = "css-variables.json"

var validCSSVariable = csslv.Variable

type cssVariableState struct {
	Revision uint64            `json:"revision"`
	Values   map[string]string `json:"values"`
}

func (g *gateway) persistCSSVariable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string
		Value json.RawMessage
	}
	if !decode(w, r, &req) {
		return
	}
	var value *string
	if !validCSSVariable.MatchString(req.Name) || json.Unmarshal(req.Value, &value) != nil {
		failure(w, http.StatusBadRequest, "需要有效的 CSS 变量名和字符串或 null 值")
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	current, err := g.storeCSSVariableLocked(req.Name, value)
	if err != nil {
		failure(w, http.StatusInternalServerError, "无法保存 CSS 变量")
		return
	}
	jsonResponse(w, http.StatusOK, current)
}

func (g *gateway) storeCSSVariableLocked(name string, value *string) (cssVariableState, error) {
	current := g.cssVariables
	old, exists := current.Values[name]
	if (value == nil && !exists) || (value != nil && exists && old == *value) {
		return current, nil
	}
	next := cssVariableState{Revision: current.Revision + 1, Values: maps.Clone(current.Values)}
	if value == nil {
		delete(next.Values, name)
	} else {
		next.Values[name] = *value
	}
	if err := writeJSON(filepath.Join(g.data, cssVariablesFile), next); err != nil {
		return current, err
	}
	g.cssVariables = next
	g.notify()
	return next, nil
}
