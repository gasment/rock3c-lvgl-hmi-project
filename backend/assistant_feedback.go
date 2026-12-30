package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Only the short state travels over the ESPHome text sensor. Keep the full
// diagnostic answer in local attributes and the web result. Never serialize
// the whole result here: it may contain a private confirmation token.
func (w *assistantWorker) feedback(r assistantResult) entity {
	attrs := object{
		"request_id": r.Request, "status": r.Status, "entity_id": r.ID, "intent": r.Intent,
		"service": r.Service, "source": r.Source, "message": r.Message,
	}
	d := w.devices[r.ID]
	if d.Name != "" {
		attrs["device_name"] = d.Name
	}
	if d.Area != "" {
		attrs["area"] = d.Area
	}
	if len(r.Data) > 0 {
		attrs["data"] = r.Data
	}
	if r.readback != nil {
		attrs["state"] = r.readback
	}
	if len(r.Targets) > 0 {
		targets := make([]any, 0, len(r.Targets))
		for _, t := range r.Targets {
			targets = append(targets, object{"id": t.ID, "name": t.Name, "state": t.State})
		}
		attrs["targets"] = targets
	}
	return entity{w.shortReply(r, d), attrs}
}

// Reuse the resolver's device classification instead of speaking HA's area,
// registry name and hardware role. Fall back to short, human-readable names.
func spokenName(d assistantDevice) string {
	if d.Category != "" && d.Category != "照明" {
		return d.Category
	}
	if d.Name != "" && d.Name != d.ID && utf8.RuneCountInString(d.Name) <= 8 && !strings.ContainsAny(d.Name, "._-·\r\n") {
		return d.Name
	}
	if d.Category == "照明" {
		return "灯"
	}
	return ""
}

func spokenDuration(seconds int) string {
	if seconds <= 0 {
		return "0秒"
	}
	var text string
	for _, unit := range []struct {
		size  int
		label string
	}{{3600, "小时"}, {60, "分钟"}, {1, "秒"}} {
		if n := seconds / unit.size; n > 0 {
			text += fmt.Sprint(n) + unit.label
		}
		seconds %= unit.size
	}
	return text
}

func spokenOption(value string) string {
	switch strings.ToLower(value) {
	case "up":
		return "上方"
	case "up_mid":
		return "中上"
	case "middle":
		return "中间"
	case "down_mid":
		return "中下"
	case "down":
		return "下方"
	case "left":
		return "左侧"
	case "left_mid":
		return "左中"
	case "right_mid":
		return "右中"
	case "right":
		return "右侧"
	case "on":
		return "开启"
	case "off":
		return "关闭"
	case "auto":
		return "自动"
	case "manual":
		return "手动"
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	}
	return value
}

func shortReading(d assistantDevice, state string) string {
	if state == "不可用" {
		return "设备不可用"
	}
	if d.Domain == "timer" {
		if before, clock, ok := strings.Cut(state, "，剩余 "); ok {
			if seconds := timerSeconds(clock); seconds >= 0 {
				if before == "已暂停" {
					return "已暂停，剩余" + spokenDuration(seconds)
				}
				return "剩余" + spokenDuration(seconds)
			}
		}
	}
	if d.Domain == "select" || d.Domain == "input_select" {
		state = spokenOption(state)
	}
	switch state {
	case "开启", "关闭":
		return "已" + state
	}
	if utf8.RuneCountInString(state) > 32 {
		return "已获取状态，请查看详情"
	}
	return state
}

func (w *assistantWorker) shortQuery(targets []assistantTarget) string {
	if len(targets) == 0 {
		return "暂无结果"
	}
	if len(targets) == 1 {
		return shortReading(w.devices[targets[0].ID], targets[0].State)
	}
	var on, off, unavailable int
	var parts []string
	seen := map[string]bool{}
	for _, t := range targets {
		base, _, _ := strings.Cut(t.State, "，")
		switch base {
		case "开启", "制冷", "制热", "除湿", "送风", "自动冷暖":
			on++
		case "自动":
			if w.devices[t.ID].Domain == "climate" {
				on++
			}
		case "关闭":
			off++
		case "不可用":
			unavailable++
		}
		if len(targets) <= 3 {
			d := w.devices[t.ID]
			name := spokenName(d)
			if name != "" && !seen[name] {
				if t.State == "不可用" {
					parts = append(parts, name+"不可用")
				} else {
					parts = append(parts, name+shortReading(d, t.State))
				}
				seen[name] = true
			}
		}
	}
	if len(parts) == len(targets) && len(parts) > 0 {
		if text := strings.Join(parts, "，"); utf8.RuneCountInString(text) <= 32 {
			return text
		}
	}
	parts = nil
	if on+off+unavailable == len(targets) {
		if on > 0 {
			parts = append(parts, fmt.Sprintf("%d个已开启", on))
		}
		if off > 0 {
			parts = append(parts, fmt.Sprintf("%d个已关闭", off))
		}
	} else {
		parts = append(parts, fmt.Sprintf("已查询%d个设备", len(targets)-unavailable))
	}
	if unavailable > 0 {
		parts = append(parts, fmt.Sprintf("%d个不可用", unavailable))
	}
	return strings.Join(parts, "，")
}

func (w *assistantWorker) shortReply(r assistantResult, d assistantDevice) string {
	switch r.Status {
	case "sent":
		return "指令已发送，状态待确认"
	case "error":
		return "操作未确认，请检查设备"
	case "confirm":
		return "请在网页确认"
	case "expired":
		return "确认已过期"
	case "cancelled":
		return "已取消"
	case "rejected":
		switch {
		case strings.Contains(r.Message, "选项"):
			return "选项不可用"
		case strings.Contains(r.Message, "不可用"):
			return "设备不可用"
		case strings.HasPrefix(r.Message, "未找到"):
			return "未找到匹配设备"
		case strings.Contains(r.Message, "授权") || strings.Contains(r.Message, "黑名单") || strings.Contains(r.Message, "仅允许查询"):
			return "未执行，请检查授权"
		case len(r.Candidates) > 1:
			return "请说清房间或设备名"
		case strings.Contains(r.Message, "不支持"):
			return "不支持该操作"
		case utf8.RuneCountInString(r.Message) <= 16 && r.Message != "":
			return r.Message
		default:
			return "未执行，请核对指令"
		}
	case "ok":
	default:
		return "尚未执行"
	}
	name := spokenName(d)
	switch r.Intent {
	case "query":
		return w.shortQuery(r.Targets)
	case "on":
		return name + "已开启"
	case "off":
		return name + "已关闭"
	case "set_temperature":
		return fmt.Sprintf("温度已调至%v度", r.Data["temperature"])
	case "set_brightness":
		return fmt.Sprintf("亮度已调至%v%%", r.Data["brightness_pct"])
	case "set_percentage":
		return fmt.Sprintf("风速已调至%v%%", r.Data["percentage"])
	case "set_fan_percentage":
		return fmt.Sprintf("风速已调至%v%%", r.Data["value"])
	case "set_hvac_mode":
		return "已切换到" + assistantHVACNames[r.mode] + "模式"
	case "set_fan_mode":
		return "已切换到" + assistantFanNames[r.mode]
	case "select_option":
		if opt := spokenOption(r.mode); opt != "" && utf8.RuneCountInString(opt) <= 10 {
			return name + "已设为" + opt
		}
		return "选项已切换"
	case "timer_start":
		if n := timerSeconds(r.Data["duration"]); n > 0 {
			return "已定时" + spokenDuration(n)
		}
		if r.resumed {
			return "计时已继续"
		}
		return "计时已启动"
	case "timer_pause":
		return "计时已暂停"
	case "timer_resume":
		return "计时已继续"
	case "timer_cancel":
		return "定时已取消"
	}
	return "已完成"
}
