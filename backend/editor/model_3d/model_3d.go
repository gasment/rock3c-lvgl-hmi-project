// Package model_3d lowers a room to a resource ID, camera preset and a small
// ordered set of per-device bindings. Geometry never enters the document.
package model_3d

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type obj = map[string]any

func Definition() widget.Definition {
	return widget.Definition{
		Type: "model_3d", Widget: "model_3d", Prefix: "model_3d", Label: "三维模型", Preview: "model_3d",
		Root:       widget.Defaults{X: 32, Y: 32, Width: 600, Height: 600},
		Nested:     widget.Defaults{X: 8, Y: 8, Width: 360, Height: 360},
		Initial:    obj{"src": "none", "night": false, "hotspots": true},
		Fields:     []widget.Field{{Property: "disabled", Label: "禁用"}},
		Structures: []widget.Structure{{Property: "devices", Label: "模型设备", Editor: "model_3d", Default: obj{}, Compile: compile}},
		Prepare:    prepare,
	}
}

var modelID = regexp.MustCompile("^[a-z][a-z0-9_]{0,30}$")

func prepare(c obj, _ string) error {
	if c["fitWidth"] == true || c["fitHeight"] == true {
		return fmt.Errorf("三维模型不支持 fitWidth 或 fitHeight，请指定宽高")
	}
	// Consume src before the legacy image shorthand sees it.
	src := "none"
	if raw, ok := c["src"]; ok {
		src, _ = raw.(string)
		if !csslv.AssetID.MatchString(src) {
			return fmt.Errorf("src 需要静态三维模型资源 ID")
		}
	}
	delete(c, "src")
	c["_model_resource"] = src
	for _, key := range []string{"tap_action", "hold_action", "hold_trigger_time", "value_changed_action"} {
		if _, ok := c[key]; ok {
			return fmt.Errorf("请将模型动作配置在 devices.<id>.tap_action")
		}
	}
	return nil
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	m := &scene.ModelSpec{Src: c["_model_resource"].(string), Hotspots: true}
	if err := m.ConfigureCamera(c); err != nil {
		return err
	}
	if raw, ok := c["hotspots"]; ok {
		b, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("hotspots 需要布尔值")
		}
		m.Hotspots = b
	}
	devices, ok := c["devices"].(obj)
	if !ok && c["devices"] != nil || len(devices) > 8 {
		return fmt.Errorf("devices 需要设备映射，最多 8 个")
	}
	if m.Src == "none" && (m.View != "" || m.Camera != nil || len(devices) != 0) {
		return fmt.Errorf("请先指定模型 src，再配置 view 或 devices")
	}
	vars, _ := c["variables"].(obj)
	v, ok := c["night"]
	if !ok {
		v = false
	}
	night, err := ctx.Source("bool", v)
	if err != nil {
		return fmt.Errorf("night: %w", err)
	}
	if night.Mode == "static" {
		if _, ok := night.Value.(bool); !ok {
			return fmt.Errorf("night 需要布尔值、实体、CSS 变量或模板")
		}
	} else {
		night.Fallback = false
		if night.Mode == "template" {
			night.Variables = vars
		}
	}
	if err := ctx.BindItem("", "night", night); err != nil {
		return err
	}
	if c["ambient_lux"] != nil && c["ambient_level"] != nil {
		return fmt.Errorf("ambient_level 和 ambient_lux 只能配置一个")
	}
	for _, key := range []string{"ambient_level", "ambient_lux"} {
		if raw := c[key]; raw != nil {
			if err := bindAmbient(ctx, vars, key, raw); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	m.Devices = slices.Sorted(maps.Keys(devices))
	if m.Devices == nil {
		m.Devices = []string{}
	}
	for index, id := range m.Devices {
		device, ok := devices[id].(obj)
		if !modelID.MatchString(id) || !ok {
			return fmt.Errorf("devices.%s 需要模型设备 ID 和配置映射", id)
		}
		if err := bindDevice(ctx, vars, id, index, device); err != nil {
			return fmt.Errorf("devices.%s: %w", id, err)
		}
	}
	ctx.SetExtension(m)
	if len(m.Devices) > 0 {
		ctx.RegisterActions()
	}
	return nil
}

func bindAmbient(ctx widget.Context, vars obj, key string, raw any) error {
	// Native numeric slots are integers. Project to a decimal string to keep
	// fractional levels for hysteresis. A missing reading falls back to night.
	s, err := ctx.Source("string", raw)
	if err != nil {
		return err
	}
	if s.Mode == "static" {
		s.Value, err = csslv.Project(key, raw)
		if err != nil || s.Value == "-1" {
			return fmt.Errorf("环境光需要非负有限数值、实体、CSS 变量或模板")
		}
	} else {
		if s.Mode == "entity" && !binding.ValidEntityRef(s.Entity) {
			return fmt.Errorf("entity 需要合法实体 ID")
		}
		s.Projection, s.Fallback = key, "-1"
		s.Variables = vars
	}
	return ctx.BindItem("", "ambient_level", s)
}

func bindDevice(ctx widget.Context, vars obj, id string, index int, d obj) error {
	for k := range d {
		switch k {
		case "entity", "state", "tap_action", "action_mode":
		default:
			return fmt.Errorf("不支持 %s", k)
		}
	}
	entity := ctx.Entity()
	if v, ok := d["entity"]; ok {
		raw, ok := v.(string)
		entity = strings.TrimSpace(raw)
		if !ok || !binding.ValidEntityRef(entity) {
			return fmt.Errorf("entity 需要实体 ID、none、变量或模板")
		}
	}
	v, ok := d["state"]
	if !ok {
		if entity != "" {
			v = obj{"entity": entity}
		} else {
			v = "off"
		}
	}
	s, err := ctx.Source("string", v)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if s.Mode == "static" {
		if b, ok := s.Value.(bool); ok {
			if b {
				s.Value = "on"
			} else {
				s.Value = "off"
			}
		}
		if value, ok := s.Value.(string); !ok || !slices.Contains([]string{"on", "off", "true", "false", "1", "0", "cool", "heat", "dry", "fan_only", "auto", "unavailable", "unknown"}, value) {
			return fmt.Errorf("state 需要开关值、空调模式、实体、变量或模板")
		}
	} else {
		s.Fallback = "off"
		if s.Mode == "template" {
			s.Entity = entity
			s.Variables = vars
		}
		if s.Mode == "entity" && !binding.ValidEntityRef(s.Entity) {
			return fmt.Errorf("state.entity 需要合法实体 ID")
		}
	}
	if err := ctx.BindItem("", fmt.Sprintf("model_state_%d", index), s); err != nil {
		return err
	}
	effective := obj{"entity": entity, "variables": vars}
	if mode, ok := ctx.Config()["action_mode"]; ok {
		effective["action_mode"] = mode
	}
	for _, key := range []string{"tap_action", "action_mode"} {
		if raw, ok := d[key]; ok {
			effective[key] = raw
		}
	}
	ctx.AddButtonAction(widget.ButtonAction{Item: id, Index: index, Column: index, Config: effective})
	return nil
}
