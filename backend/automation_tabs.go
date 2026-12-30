package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

type automationOnValue struct {
	Then   []any `json:"then,omitempty"`
	Action any   `json:"action,omitempty"`
}

// Accept a direct ESPHome-style sequence as well as action/then wrappers.
func (v *automationOnValue) UnmarshalJSON(raw []byte) error {
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return json.Unmarshal(raw, &v.Action)
	}
	type wrapper automationOnValue
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode((*wrapper)(v))
}

// Preserve comments and tab boundaries. Runtime rules come only from the
// authored YAML, never from a second, potentially stale client-side copy.
func automationFromTabs(tabs []editor.Tab) (automationDocument, error) {
	doc := automationDocument{Tabs: tabs}
	if len(tabs) == 0 {
		return doc, fmt.Errorf("至少保留一个自动化标签")
	}
	names := map[string]bool{}
	size := 0
	for _, tab := range tabs {
		name := strings.TrimSpace(tab.Name)
		if name == "" || len(name) > 192 || names[name] {
			return doc, fmt.Errorf("自动化标签名称为空、重复或过长")
		}
		names[name] = true
		size += len(tab.Text)
		if size > 128<<10 {
			return doc, fmt.Errorf("自动化脚本最多 128 KiB")
		}
		y := yaml.NewDecoder(strings.NewReader(tab.Text))
		var v map[string]any
		if err := y.Decode(&v); err == io.EOF {
			continue
		} else if err != nil {
			return doc, fmt.Errorf("%s · %w", name, err)
		}
		if v == nil || y.Decode(new(any)) != io.EOF {
			return doc, fmt.Errorf("%s 需要单份 YAML 映射", name)
		}
		for k, value := range v {
			if _, ok := value.([]any); !ok || (k != "automations" && k != "interval" && k != "computed") {
				return doc, fmt.Errorf("%s · %s 无效，仅支持 automations、interval 和 computed 数组", name, k)
			}
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return doc, fmt.Errorf("%s · %w", name, err)
		}
		var page struct {
			Computed    []binding.Computed `json:"computed"`
			Automations []automationRule   `json:"automations"`
			Interval    []automationRule   `json:"interval"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&page); err != nil {
			return doc, fmt.Errorf("%s · %w", name, err)
		}
		doc.Computed = append(doc.Computed, page.Computed...)
		doc.Automations = append(doc.Automations, page.Automations...)
		doc.Interval = append(doc.Interval, page.Interval...)
	}
	return doc, nil
}
