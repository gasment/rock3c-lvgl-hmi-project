package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type assistantPlan struct {
	intent, service, description, mode, parentID string
	data                                         object
	value                                        float64
	timerState, timerEnd, timerDuration          string
}

type assistantPending struct {
	owner, code string
	request     uint64
	until       time.Time
	device      assistantDevice
	plan        assistantPlan
	session     *haSession
}

type assistantSessionKey struct{}

func assistantName(d assistantDevice) string {
	if d.Area != "" && !strings.Contains(d.Name, d.Area) {
		return d.Area + "·" + d.Name
	}
	return d.Name
}

func assistantState(d assistantDevice, v entity) string {
	if d.Domain == "timer" {
		return assistantTimerState(v, time.Now())
	}
	state := fmt.Sprint(v.State)
	switch state {
	case "on", "true":
		state = "开启"
	case "off", "false":
		state = "关闭"
	default:
		if unit, ok := v.Attributes["unit_of_measurement"].(string); ok {
			state += unit
		}
	}
	if d.Domain == "climate" {
		if label, ok := assistantHVACNames[state]; ok {
			state = label
		}
		if fan, ok := v.Attributes["fan_mode"].(string); ok && v.State != "off" {
			if value := assistantFanNames[strings.ToLower(fan)]; value != "" {
				state += "，风速" + value
			}
		}
		if current, ok := attributeNumber(v.Attributes, "current_temperature"); ok {
			state += fmt.Sprintf("，当前温度 %g 度", current)
		}
		if target, ok := attributeNumber(v.Attributes, "temperature"); ok {
			state += fmt.Sprintf("，设定温度 %g 度", target)
		}
	} else if d.Domain == "light" && v.State == "on" {
		if b, ok := attributeNumber(v.Attributes, "brightness"); ok {
			state += fmt.Sprintf("，亮度 %.0f%%", b*100/255)
		}
	} else if d.Domain == "fan" && v.State == "on" {
		if p, ok := attributeNumber(v.Attributes, "percentage"); ok {
			state += fmt.Sprintf("，风速 %g%%", p)
		}
	}
	return state
}

// Only this closed mapping can turn a parsed intent into a service call.
// The web client and model cannot supply arbitrary domains, targets or data.
func assistantPlanFor(d assistantDevice, grant assistantGrant, v entity, intent string, n float64, mode string) (assistantPlan, error) {
	var p assistantPlan
	if !grant.Control || grant.ID != d.ID || !d.Controllable || !assistantCanControl(d.ID, d.Domain) {
		return p, errors.New("该设备仅允许查询")
	}
	if v.Attributes["entity_id"] != nil {
		return p, errors.New("该实体包含其他成员，请单独授权并操作具体设备")
	}
	name := assistantName(d)
	if d.Domain == "timer" {
		return assistantTimerPlan(name, v, intent, n)
	}
	if !finite(n) || n < 0 || n > 100 {
		return p, errors.New("参数超出范围")
	}
	p.intent, p.value = intent, n
	switch intent {
	case "on", "off":
		if d.Domain != "climate" && d.Domain != "fan" && d.Domain != "light" && d.Domain != "switch" {
			return p, errors.New("该设备不支持开关操作")
		}
		p.service = d.Domain + ".turn_" + intent
		p.description = "关闭" + name
		if intent == "on" {
			p.description = "打开" + name
		}
	case "set_brightness":
		if d.Domain != "light" || n != math.Trunc(n) || fmt.Sprint(v.Attributes["supported_color_modes"]) == "[onoff]" {
			return p, errors.New("该设备不支持此亮度设置")
		}
		p.service, p.data = "light.turn_on", object{"brightness_pct": n}
		p.description = fmt.Sprintf("将%s亮度设为 %g%%", name, n)
	case "set_percentage":
		features, has := attributeNumber(v.Attributes, "supported_features")
		if d.Domain != "fan" || n != math.Trunc(n) || has && int(features)&1 == 0 {
			return p, errors.New("该设备不支持此风速设置")
		}
		p.service, p.data = "fan.set_percentage", object{"percentage": n}
		p.description = fmt.Sprintf("将%s风速设为 %g%%", name, n)
	case "set_hvac_mode", "set_fan_mode":
		if d.Domain != "climate" {
			return p, errors.New("该设备不支持空调操作")
		}
		key, names, desc := "hvac_mode", assistantHVACNames, "运行模式"
		if intent == "set_fan_mode" {
			key, names, desc = "fan_mode", assistantFanNames, "风速"
		}
		actual, label := assistantMode(v.Attributes[key+"s"], mode, names)
		if actual == "" {
			return p, fmt.Errorf("%s不支持指定的%s，请核对设备上报的档位", name, desc)
		}
		p.mode = mode
		p.service, p.data = "climate.set_"+key, object{key: actual}
		p.description = fmt.Sprintf("将%s的%s设为%s", name, desc, label)
	case "select_option":
		if d.Domain != "select" && d.Domain != "input_select" || mode == "" || !slices.Contains(assistantOptions(v.Attributes["options"]), mode) {
			return p, errors.New("该选项不可用，请刷新设备清单后重试")
		}
		p.mode = mode
		p.service, p.data = d.Domain+".select_option", object{"option": mode}
		p.description = fmt.Sprintf("将%s设为%s", name, mode)
	case "set_fan_percentage":
		return assistantSpeedPlan(d, v, n)
	case "set_temperature":
		lo, lok := attributeNumber(v.Attributes, "min_temp")
		hi, hok := attributeNumber(v.Attributes, "max_temp")
		step, has := attributeNumber(v.Attributes, "target_temp_step")
		features, known := attributeNumber(v.Attributes, "supported_features")
		if d.Domain != "climate" || !lok || !hok || !finite(lo) || !finite(hi) || known && int(features)&1 == 0 {
			return p, errors.New("未能确认该设备的目标温度能力或范围")
		}
		if n < lo || n > hi {
			return p, fmt.Errorf("温度须在 %g 至 %g 度之间", lo, hi)
		}
		if has && (!finite(step) || step <= 0 || math.Abs((n-lo)/step-math.Round((n-lo)/step)) > 1e-6) {
			return p, fmt.Errorf("温度步进为 %g 度", step)
		}
		p.service, p.data = "climate.set_temperature", object{"temperature": n}
		p.description = fmt.Sprintf("将%s设为 %g 度", name, n)
	default:
		return p, errors.New("不支持此操作")
	}
	return p, nil
}

func (p assistantPlan) matches(v entity) bool {
	switch p.intent {
	case "timer_start", "timer_resume":
		if v.State != "active" {
			return false
		}
		if p.timerState == "active" && fmt.Sprint(v.Attributes["finishes_at"]) == p.timerEnd {
			return false
		}
		return p.value == 0 || timerSeconds(v.Attributes["duration"]) == int(p.value)
	case "timer_pause":
		return v.State == "paused"
	case "timer_cancel":
		return v.State == "idle"
	case "on":
		return v.State == "on" || v.State == true || p.service == "climate.turn_on" && v.State != "off"
	case "off":
		return v.State == "off" || v.State == false
	case "select_option":
		return v.State == p.mode
	case "set_hvac_mode":
		return v.State == p.data["hvac_mode"]
	case "set_fan_mode":
		return v.Attributes["fan_mode"] == p.data["fan_mode"]
	case "set_fan_percentage":
		n, err := strconv.ParseFloat(fmt.Sprint(v.State), 64)
		return err == nil && math.Abs(n-p.value) < 1e-6
	case "set_temperature":
		n, ok := attributeNumber(v.Attributes, "temperature")
		return ok && math.Abs(n-p.value) < .01
	case "set_brightness":
		n, ok := attributeNumber(v.Attributes, "brightness")
		return p.value == 0 && v.State == "off" || v.State == "on" && ok && math.Abs(n-p.value*255/100) <= 1
	case "set_percentage":
		n, ok := attributeNumber(v.Attributes, "percentage")
		return p.value == 0 && v.State == "off" || v.State == "on" && ok && math.Abs(n-p.value) < .51
	}
	return false
}

func (w *assistantWorker) dispatch(ctx context.Context, j assistantJob, r *assistantResult, d assistantDevice, plan assistantPlan) {
	p := &assistantPending{owner: j.owner, request: j.seq, until: time.Now().Add(30 * time.Second), device: d, plan: plan}
	if !strings.HasPrefix(d.ID, "panel.") {
		p.session = w.g.ha.activeSession()
	}
	// The owner is assigned by the ingress, never taken from request data.
	switch {
	case strings.HasPrefix(j.owner, "web:"):
		p.code = token()
		r.Token = p.code
		r.finish("confirm", "请在 30 秒内确认。"+plan.description)
		w.pending = p
	case j.owner == "entity" || strings.HasPrefix(j.owner, "native:"):
		w.execute(ctx, j, r, p)
	default:
		r.finish("rejected", "不支持的指令来源")
	}
}

func (w *assistantWorker) confirm(ctx context.Context, j assistantJob, r *assistantResult) {
	p := w.pending
	if p == nil || p.owner != j.owner || time.Now().After(p.until) {
		r.finish("rejected", "本次会话没有有效的待确认操作")
		return
	}
	if j.confirm == "" || j.confirm != p.code {
		r.finish("rejected", "确认信息不匹配，未执行")
		return
	}
	w.pending = nil
	r.ID, r.Intent, r.Service, r.Data = p.device.ID, p.plan.intent, p.plan.service, p.plan.data
	if j.cancel {
		r.finish("cancelled", "已取消，未执行")
		return
	}
	w.execute(ctx, j, r, p)
}

// Web-confirmed and direct text commands share the same authorization,
// capability checks, Action scheduler, and state readback.
func (w *assistantWorker) execute(ctx context.Context, j assistantJob, r *assistantResult, p *assistantPending) {
	d, plan := p.device, p.plan
	start := time.Now()
	g := w.g
	a := &g.assistant
	a.apply.Lock()
	defer a.apply.Unlock()
	current := w.devices[d.ID]
	v, ok := g.assistantValue(d.ID)
	if ctx.Err() != nil || j.revision != a.revision || !ok || current.Name != d.Name || current.Area != d.Area || current.Device != d.Device || current.DeviceID != d.DeviceID || current.FeedbackID != d.FeedbackID || current.DeviceClass != d.DeviceClass || time.Now().After(p.until) ||
		!strings.HasPrefix(d.ID, "panel.") && p.session != g.ha.activeSession() {
		r.finish("rejected", "设备、连接或授权已变化，请重新发出指令")
		return
	}
	grant, allowed := a.cfg.grant(d.ID)
	if !allowed || !grant.Control {
		r.finish("rejected", "设备未获控制授权")
		return
	}
	if plan.intent == "set_fan_percentage" {
		speed, err := w.speedControl(w.devices[plan.parentID])
		if err != nil || speed.ID != d.ID {
			r.finish("rejected", "风速实体关联或授权已变化，未执行")
			return
		}
	}
	checked, err := assistantPlanFor(current, grant, v, plan.intent, plan.value, plan.mode)
	if err != nil || checked.service != plan.service || checked.mode != plan.mode || !reflect.DeepEqual(checked.data, plan.data) || checked.timerState != plan.timerState || checked.timerEnd != plan.timerEnd || checked.timerDuration != plan.timerDuration {
		r.finish("rejected", "授权或设备能力已变化，未执行")
		return
	}
	r.step("再次校验", d.ID, start)
	start = time.Now()
	if p.session != nil {
		ctx = context.WithValue(ctx, assistantSessionKey{}, p.session)
	}
	call, stop := context.WithDeadline(ctx, p.until)
	err = g.scheduleCommand(call, d.ID, checked.service, checked.data, nil)
	stop()
	r.step("统一 Action", checked.service, start)
	if err != nil {
		r.finish("error", "设备指令未获确认，请检查设备状态和服务连接")
		return
	}
	start = time.Now()
	deadline := time.NewTimer(1200 * time.Millisecond)
	defer deadline.Stop()
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	for {
		if state, online := g.assistantValue(d.ID); online && plan.matches(state) {
			r.readback, r.mode = state.State, plan.mode
			r.resumed = plan.intent == "timer_start" && plan.timerState == "paused" && plan.value == 0
			r.step("状态回读", "目标状态已匹配", start)
			r.finish("ok", "已确认目标状态。"+plan.description)
			return
		}
		select {
		case <-tick.C:
			continue
		case <-ctx.Done():
		case <-deadline.C:
		}
		r.step("状态回读", "未收到匹配状态", start)
		r.finish("sent", "指令已发送，尚未确认设备状态。"+plan.description)
		return
	}
}
