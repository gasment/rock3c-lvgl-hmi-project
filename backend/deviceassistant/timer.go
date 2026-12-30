package deviceassistant

import (
	"regexp"
	"strconv"
	"strings"
)

// The timer keyword is mandatory. A duration is never an instruction to
// schedule a future action on the device whose name qualifies the timer.
var (
	timerKeyword  = regexp.MustCompile("定时器?|倒计时|计时器")
	timerVerb     = regexp.MustCompile("启动|开始|开启|打开|设置|设定|暂停|继续|恢复|取消|停止|关闭|关掉")
	timerSet      = regexp.MustCompile("^(设置为|设定为|设置|设定|设为|设成|调为|调到|改为|为)")
	timerAsk      = regexp.MustCompile("^(请问|我想知道|告诉我|查询|查看|看看|看一下|看下|查一下|查)+")
	timerStatus   = regexp.MustCompile("^(现在|当前|目前)?(是|的)?(还?剩余?(时间|时长)?(有|是)?|还有)?(多久|多长时间|几分钟|多少分钟|多少秒|多少时间|多少|状态|什么状态|是否(正在)?运行|还?在运行|暂停了|启动了|取消了|结束了)?[吗呢呀啊了?]*$")
	timerDuration = regexp.MustCompile("^(?:(" + timerNumber + "|半)个?小时)?(?:(" + timerNumber + "|半)分(?:钟|鐘)?)?(?:(" + timerNumber + ")秒(?:钟|鐘)?)?$")
	timerUnsafe   = regexp.MustCompile("预约|之前|倒数|早晨|中午|下午|凌晨|今天|明早|每天|定期|每隔|星期|周[一二三四五六日天]|[开关启停设加减负超点分秒时不没先再等想要能否或将这那后,。!?/:+]")
)

const timerNumber = "(?:[0-9]+|[零〇一二两三四五六七八九十百]+)"

func timerSeconds(raw string) (int, bool) {
	for _, suffix := range []string{"小时半", "个半小时", ".5小时", "点五小时"} {
		if prefix, ok := strings.CutSuffix(raw, suffix); ok {
			if prefix == "" || prefix == "半" {
				return 0, false
			}
			raw = prefix + "小时30分钟"
			break
		}
	}
	parts := timerDuration.FindStringSubmatch(raw)
	if parts == nil {
		return 0, false
	}
	total := 0
	for i, unit := range []int{3600, 60, 1} {
		x := parts[i+1]
		if x == "" {
			continue
		}
		if x == "半" {
			total += unit / 2
			continue
		}
		n, err := strconv.Atoi(x)
		if err != nil {
			v, ok := numeric(x)
			if !ok {
				return 0, false
			}
			n = int(v)
		}
		if n > 86400 || (i > 0 && total > 0 && n >= 60) {
			return 0, false
		}
		total += n * unit
	}
	return total, total > 0 && total <= 86400
}

func parseTimer(s string) (request, string) {
	const invalid = "请指定单个定时器及操作，暂不支持预约设备动作"
	asked := timerAsk.MatchString(s)
	parts := timerKeyword.Split(politePrefix.ReplaceAllString(timerAsk.ReplaceAllString(s, ""), ""), -1)
	if len(parts) != 2 {
		return request{}, invalid
	}
	left, right := parts[0], parts[1]
	asks := asked || timerAsk.MatchString(left)
	left = timerAsk.ReplaceAllString(left, "")
	left = strings.TrimPrefix(strings.TrimPrefix(left, "把"), "给")
	left = strings.TrimSuffix(left, "的")
	verb := timerVerb.FindString(left)
	if verb != "" {
		if strings.HasPrefix(left, verb) {
			left = strings.TrimPrefix(left, verb)
		} else if strings.HasSuffix(left, verb) {
			left = strings.TrimSuffix(left, verb)
		} else {
			return request{}, invalid
		}
	}
	if verb == "" && timerVerb.MatchString(right) && !timerSet.MatchString(right) && !timerStatus.MatchString(right) {
		verb = timerVerb.FindString(right)
		if !strings.HasPrefix(right, verb) {
			return request{}, invalid
		}
		right = strings.TrimPrefix(right, verb)
	}
	// Apply the ordinary safety filters to the remaining target. The only
	// accepted time expressions belong to the strictly parsed suffix below.
	if negative.MatchString(left) || compound.MatchString(left) || collection.MatchString(left) || scheduled.MatchString(left) ||
		multiple.MatchString(left) || timerUnsafe.MatchString(left) || declarative.MatchString(left) ||
		question.MatchString(left) || actionPattern.MatchString(left) || timerVerb.MatchString(left) {
		return request{}, invalid
	}
	target := roomSuffix.ReplaceAllString(canonical(left), "$1")
	if left != "" && bare.MatchString(target) {
		return request{}, invalid
	}
	q := request{timer: true, target: target}
	if asks || (verb == "" && right != "" && timerStatus.MatchString(right)) {
		if !timerStatus.MatchString(right) {
			return request{}, invalid
		}
		q.action = "query"
		return q, ""
	}
	switch verb {
	case "暂停":
		q.action = "timer_pause"
	case "继续", "恢复":
		q.action = "timer_resume"
	case "取消", "停止", "关闭", "关掉":
		q.action = "timer_cancel"
	default:
		q.action = "timer_start"
		if right != "" || verb == "" || verb == "设置" || verb == "设定" {
			n, ok := timerSeconds(timerSet.ReplaceAllString(right, ""))
			if !ok {
				return request{}, "定时器时长须大于 0 秒且不超过 24 小时，例如主卧风扇定时 30 分钟"
			}
			q.value = float64(n)
			return q, ""
		}
	}
	if right != "" {
		return request{}, invalid
	}
	return q, ""
}
