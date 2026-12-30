package deviceassistant

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	optionSet       = regexp.MustCompile("切换[为至到成]?|调节到|切到|切成|换到|换成|调整[为至到成]|调[到成至为]|设置[到为成]?|设定[到为成]?|设[成到为]|改[成为到]|选择|选[中为]")
	optionAsk       = regexp.MustCompile("^(请问|查询|查看|看看|查一下|查|告诉我|我想知道)+")
	optionTail      = regexp.MustCompile("(?:现在|目前|当前)?(?:选的是|在哪个位置|是什么位置|在哪一档|在哪档|什么档位|是什么选项|是什么|是多少|是哪个|是什么状态|哪个选项|选项是什么|状态|怎么样|如何|什么|呢|吗|[?])+$")
	optionAxes      = strings.NewReplacer("垂直风向", "上下风向", "水平风向", "左右风向")
	optionDirection = regexp.MustCompile("^(.+风向)(向?[上下左右中]|上中|中上|下中|中下|左中|中左|右中|中右|中间|居中)$")
)

// Only a named selector and a single option are eligible for a write. Never
// interpret a failed option lookup as a command to the parent appliance.
func optionPhrase(text string) (target, value string, read bool) {
	if len(text) > 512 || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 128 || strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return
	}
	s := strings.Trim(clean(text), ",!。")
	if negative.MatchString(s) || compound.MatchString(strings.ReplaceAll(s, "当前", "")) || collection.MatchString(s) || multiple.MatchString(s) || scheduled.MatchString(s) || strings.ContainsAny(s, ",!。") {
		return
	}
	asked := optionAsk.MatchString(s)
	if asked {
		s = optionAsk.ReplaceAllString(s, "")
	}
	s = strings.TrimPrefix(strings.TrimPrefix(politePrefix.ReplaceAllString(s, ""), "把"), "将")
	switch {
	case asked || optionAsk.MatchString(s) || optionTail.MatchString(s):
		target = optionTail.ReplaceAllString(optionAsk.ReplaceAllString(s, ""), "")
		read = true
	case question.MatchString(s) || declarative.MatchString(s) || strings.ContainsAny(s, "不没?"):
		return
	default:
		parts := optionSet.Split(s, 2)
		if len(parts) == 2 {
			target, value = parts[0], parts[1]
		} else if m := optionDirection.FindStringSubmatch(s); m != nil {
			target, value = m[1], m[2]
		}
	}
	target = roomSuffix.ReplaceAllString(canonical(target), "$1")
	if bare.MatchString(target) {
		return "", "", false
	}
	return
}

var optionWords = map[string]string{
	"上": "up", "上方": "up", "向上": "up", "最上": "up",
	"中上": "up_mid", "上中": "up_mid", "偏上": "up_mid",
	"下": "down", "下方": "down", "向下": "down", "最下": "down",
	"中下": "down_mid", "下中": "down_mid", "偏下": "down_mid",
	"左": "left", "左边": "left", "向左": "left", "最左": "left",
	"左中": "left_mid", "中左": "left_mid", "偏左": "left_mid",
	"右": "right", "右边": "right", "向右": "right", "最右": "right",
	"右中": "right_mid", "中右": "right_mid", "偏右": "right_mid",
	"中": "middle", "中间": "middle", "居中": "middle", "中央": "middle", "正中": "middle",
	"时间": "time", "时间段": "time", "光照": "sensor", "光照传感器": "sensor",
	"浅色": "light", "深色": "dark", "亮色": "light", "暗色": "dark",
	"自动": "auto", "手动": "manual", "关": "off", "关闭": "off", "开": "on", "开启": "on",
}

// Preserve the exact original option HA expects. A normalized spelling may
// match only one option, and explicit option names outrank translations.
func exactOption(options []string, value string) string {
	if value == "" {
		return ""
	}
	for _, v := range []string{value, optionWords[value]} {
		if v == "" {
			continue
		}
		match := ""
		for _, raw := range options {
			if clean(raw) != v {
				continue
			}
			if match != "" && match != raw {
				return ""
			}
			match = raw
		}
		if match != "" {
			return match
		}
	}
	return ""
}

func (e *entry) optionNamed(name string) bool {
	parent := withoutLocation(canonical(e.parent), e.location)
	kind, _ := classify(parent)
	for _, key := range e.keys {
		label := optionAxes.Replace(withoutLocation(key, e.location))
		if label == "" {
			continue
		}
		if name == label || name == parent+label {
			return true
		}
		// A device name such as 华菱空调 also accepts its category 空调
		// before the selector name. Do not discard an arbitrary prefix.
		if kind.group != "" && name == kind.group+label {
			return true
		}
	}
	return false
}

func (idx *Index) resolveOption(text string) (Result, bool) {
	target, value, read := optionPhrase(text)
	if target == "" {
		return Result{}, false
	}
	a := idx.describe(target)
	name := optionAxes.Replace(withoutLocation(target, a.Location))
	var choices []*entry
	named := false
	for i := range idx.entries {
		e := &idx.entries[i]
		if (e.domain != "select" && e.domain != "input_select") || !e.optionNamed(name) {
			continue
		}
		named = true
		if e.fits(a.Location) {
			choices = append(choices, e)
		}
	}
	if !named && !strings.HasSuffix(name, "风向") {
		return Result{}, false
	}
	if len(choices) == 0 {
		if name == "风向" || name == "空调风向" {
			return Result{Reason: "请明确指定上下风向或左右风向"}, true
		}
		return Result{Reason: "未找到对应的选项实体，请检查区域、名称与授权"}, true
	}
	local := idx.Location.normalized()
	prefer := func(test func(*entry) bool) {
		if slices.ContainsFunc(choices, test) {
			choices = slices.DeleteFunc(choices, func(e *entry) bool { return !test(e) })
		}
	}
	if a.Floor == "" && local.Floor != "" {
		prefer(func(e *entry) bool { return e.location.Floor == local.Floor })
	}
	if a.Room == "" && local.Room != "" && (a.Floor == "" || a.Floor == local.Floor) {
		prefer(func(e *entry) bool { return e.location.Room == local.Room })
	}
	r := Result{Detail: "选项实体 " + target}
	for _, e := range choices[:min(len(choices), 5)] {
		r.Candidates = append(r.Candidates, Candidate{ID: e.id, Name: e.name, Score: 1, Detail: "选项名称或别名命中 · " + e.location.Floor + e.location.Room})
	}
	e := choices[0]
	switch {
	case len(choices) > 1:
		r.Reason = "多个选项实体同名，请补充设备名、楼层、房间或别名"
	case read:
		r.ID, r.Intent = e.id, "query"
	case e.readonly:
		r.Reason = "该选项实体仅允许查询"
	default:
		opt := exactOption(e.options, value)
		if opt == "" {
			r.Reason = "未能唯一匹配该实体的可用选项，请核对选项列表"
		} else {
			r.ID, r.Intent, r.Mode = e.id, "select_option", opt
		}
	}
	return r, true
}
