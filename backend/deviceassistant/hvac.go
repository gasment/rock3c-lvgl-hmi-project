package deviceassistant

import (
	"math"
	"regexp"
	"strings"
)

const (
	hvacName = "(?:空调|挂机|柜机|冷气)"
	hvacVerb = "(?:切换[到为成至]?|切[到成至]|换[成到]|改[成为]|调整[为成到至]|设置[成为到]?|设定[为到]?|设[成为到]|开启|启动|打开|开|用|调[到成为至]|调节[到成为至]?)"
	hvacMode = "(?:送风|通风|吹风|纯送风|制冷|冷风|制热|暖风|热风|除湿|抽湿|自动冷热|自动冷暖|冷暖自动|冷热自动|冷热|冷暖|自动|关机|关闭)"
	hvacFan  = "(?:风速|风量|风力|风档|风挡)"
	fanLabel = "(?:静音|安静|低速|中速|高速|低|小|中|高|大|全速|最大|强劲|自动|silent|low|medium|high|full|auto)"
)

var (
	// Leave ordinary temperatures, switches, standalone fans and automation
	// names to the default parser. Only a climate target can use these forms.
	hvacCue    = regexp.MustCompile(hvacName + ".*(?:模式|" + hvacFan + "|制冷|制热|除湿|抽湿|送风|吹风|通风|冷风|暖风|热风|冷暖|冷热|关机|" + fanLabel + "风|自动[吧呀啊呗]*$)")
	hvacSplit  = regexp.MustCompile("^(.*?" + hvacName + ")(?:的|,)?(.+?)[吧呀啊呗]*$")
	hvacSwitch = regexp.MustCompile("^(?:运行模式|工作模式|模式)?(" + hvacVerb + ")?(" + hvacMode + ")(?:模式)?$")
	hvacPrefix = regexp.MustCompile("^(?:开启|打开|启动|开|切换|设置)")
	hvacAsk    = regexp.MustCompile("^(?:工作|运行)?(?:模式|" + hvacFan + ")?(?:是|在|用)?" + hvacVerb + "?(?:" + hvacMode + "|" + fanLabel + "风?)?(?:模式)?$")
	fanSwitch  = regexp.MustCompile("^(" + hvacFan + ")?(" + hvacVerb + ")?(.+?)(?:模式)?$")
	fanPercent = regexp.MustCompile("^(?:百分之(" + number + ")|(" + number + ")(%|成))$")
	fanLevel   = regexp.MustCompile("^(" + fanLabel + ")(风速|风量|风|档|挡)?$")
)

func hvacQueryTarget(target string) (string, bool) {
	if m := hvacSplit.FindStringSubmatch(target); m != nil && hvacAsk.MatchString(m[2]) {
		return m[1], true
	}
	return target, false
}

// A mode name is a value, never a target for semantic device lookup. The
// resolver accepts only an exact name/alias or a structured AC description.
func parseHVAC(s string) (request, string) {
	const why = "请指定空调及单一运行模式或风速，例如空调调到送风模式"
	s = politePrefix.ReplaceAllString(s, "")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "把"), "将")
	prefix := hvacPrefix.FindString(s)
	m := hvacSplit.FindStringSubmatch(strings.TrimPrefix(s, prefix))
	if m == nil || strings.Contains(m[1], ",") || strings.Contains(s, "能否") {
		return request{}, why
	}
	target := roomSuffix.ReplaceAllString(canonical(filler.ReplaceAllString(m[1], "")), "$1")
	if actionPattern.MatchString(target) || setter.MatchString(target) || units.MatchString(target) {
		return request{}, why
	}
	q := request{target: target, hvac: true}
	tail := strings.TrimPrefix(m[2], "现在")
	if mode := hvacSwitch.FindStringSubmatch(tail); mode != nil {
		if prefix != "" && mode[1] != "" {
			return request{}, why
		}
		q.action = "set_hvac_mode"
		switch mode[2] {
		case "送风", "通风", "吹风", "纯送风":
			q.mode = "fan_only"
		case "制冷", "冷风":
			q.mode = "cool"
		case "制热", "暖风", "热风":
			q.mode = "heat"
		case "除湿", "抽湿":
			q.mode = "dry"
		case "冷热", "冷暖", "自动冷热", "自动冷暖", "冷热自动", "冷暖自动":
			q.mode = "heat_cool"
		case "自动":
			q.mode = "auto"
		case "关机", "关闭":
			if prefix != "" {
				return request{}, why
			}
			q.action = "off"
		}
		return q, ""
	}
	fan := fanSwitch.FindStringSubmatch(tail)
	if fan == nil || prefix != "" && fan[2] != "" {
		return request{}, why
	}
	if n := fanPercent.FindStringSubmatch(fan[3]); n != nil && fan[1] != "" {
		v, ok := numeric(n[1] + n[2])
		if n[3] == "成" {
			v *= 10
		}
		if !ok || v > 100 || v != math.Trunc(v) {
			return request{}, "请使用 0 至 100 的整数风速百分比"
		}
		q.action, q.value = "set_fan_percentage", v
		return q, ""
	}
	level := fanLevel.FindStringSubmatch(fan[3])
	if level == nil || fan[1] == "" && !strings.HasPrefix(level[2], "风") {
		return request{}, why
	}
	q.action = "set_fan_mode"
	switch level[1] {
	case "静音", "安静", "silent":
		q.mode = "silent"
	case "低速", "低", "小", "low":
		q.mode = "low"
	case "中速", "中", "medium":
		q.mode = "medium"
	case "高速", "高", "大", "high":
		q.mode = "high"
	case "全速", "最大", "强劲", "full":
		q.mode = "full"
	case "自动", "auto":
		q.mode = "auto"
	}
	return q, ""
}
