package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

func assistantOptions(raw any) []string {
	var options []string
	switch values := raw.(type) {
	case []string:
		return slices.Clone(values)
	case []any:
		for _, v := range values {
			if s, ok := v.(string); ok && s != "" {
				options = append(options, s)
			}
		}
	}
	return options
}

var assistantHVACNames = map[string]string{
	"cool": "制冷", "heat": "制热", "dry": "除湿", "fan_only": "送风", "auto": "自动", "heat_cool": "自动冷暖",
}

var assistantFanNames = map[string]string{
	"silent": "静音", "quiet": "静音", "low": "低风", "medium": "中风", "high": "高风", "full": "全速", "auto": "自动风",
}

// Translate back to the actual advertised mode (including case). Never
// substitute a different HVAC program or interpolate discrete fan modes.
func assistantMode(raw any, mode string, names map[string]string) (string, string) {
	label := names[mode]
	if label == "" {
		return "", ""
	}
	var matches []string
	for _, s := range assistantOptions(raw) {
		if s == mode {
			return mode, label
		}
		if strings.EqualFold(s, mode) || s == label || names[strings.ToLower(s)] == label {
			matches = append(matches, s)
		}
	}
	if len(matches) == 1 {
		return matches[0], label
	}
	return "", label
}

func assistantSpeedNumber(id, name string, v entity) bool {
	lo, lok := attributeNumber(v.Attributes, "min")
	hi, hok := attributeNumber(v.Attributes, "max")
	if !lok || !hok || lo < 0 || lo >= hi || hi != 100 {
		return false
	}
	return strings.Contains(name, "风速百分比") || strings.HasSuffix(id, "_fan_speed_percentage") ||
		((strings.Contains(name, "风速") || strings.HasSuffix(id, "_fan_speed")) && v.Attributes["unit_of_measurement"] == "%")
}

// Continuous speed is a separate HA number on some climate devices.
// Only the registry's stable device ID can establish the relationship.
func (w *assistantWorker) speedControl(ac assistantDevice) (assistantDevice, error) {
	if ac.Domain != "climate" || ac.DeviceID == "" {
		return assistantDevice{}, errors.New("未能确认空调的 HA 设备关联，请刷新设备清单")
	}
	if !w.grants[ac.ID].Control || !ac.Controllable {
		return assistantDevice{}, errors.New("空调未获控制授权")
	}
	if _, ok := w.g.assistantValue(ac.ID); !ok {
		return assistantDevice{}, errors.New("空调当前不可用")
	}
	var speed assistantDevice
	for _, item := range w.devices {
		if item.Domain != "number" || !item.FanSpeed || item.DeviceID != ac.DeviceID {
			continue
		}
		if speed.ID != "" {
			return assistantDevice{}, errors.New("同一设备有多个风速百分比实体，请只授权一个")
		}
		speed = item
	}
	if speed.ID == "" || !w.grants[speed.ID].Control || !speed.Controllable {
		return assistantDevice{}, errors.New("请单独授权同一空调的风速百分比 number 实体，或改用风速档位")
	}
	return speed, nil
}

func assistantSpeedPlan(d assistantDevice, v entity, n float64) (assistantPlan, error) {
	if d.Domain != "number" || !d.FanSpeed || d.DeviceID == "" || !assistantSpeedNumber(d.ID, d.Name, v) {
		return assistantPlan{}, errors.New("未找到可用的风速百分比实体")
	}
	lo, _ := attributeNumber(v.Attributes, "min")
	hi, _ := attributeNumber(v.Attributes, "max")
	step, ok := attributeNumber(v.Attributes, "step")
	if !ok || !finite(lo) || !finite(step) || step <= 0 || n < lo || n > hi || math.Abs((n-lo)/step-math.Round((n-lo)/step)) > 1e-6 {
		return assistantPlan{}, fmt.Errorf("请核对风速范围 %g～%g%% 和步进 %g", lo, hi, step)
	}
	return assistantPlan{intent: "set_fan_percentage", service: "number.set_value", value: n, data: object{"value": n}, description: fmt.Sprintf("将%s设为 %g%%", assistantName(d), n)}, nil
}
