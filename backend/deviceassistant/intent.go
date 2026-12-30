package deviceassistant

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Intent recognition is intentionally separate from semantic retrieval.
// Vectors can find similar device names but do not reliably distinguish
// imperatives, negation, state descriptions or questions.
type request struct {
	action string
	target string
	mode   string // HA HVAC mode or climate fan mode
	hvac   bool   // restrict mode/speed commands to a climate entity
	value  float64
	all    bool // explicit collection query, never a write
	timer  bool // may resolve only against a timer, never the named appliance
}

const number = `(?:[0-9]+(?:\.[0-9]+)?|[零〇一二两三四五六七八九十百]+(?:点[零〇一二三四五六七八九]+)?)`

var (
	negative      = regexp.MustCompile("不要|别|勿|莫|取消|禁止|无需|不用|停止执行|避免|不能|不想|不许|切勿")
	compound      = regexp.MustCompile("如果|假如|假设|当.+时|就|再|之后|以后|同时|然后|顺便|并|和|以及|或|跟|还有一个|分[钟鐘]|秒|小时|明天|今晚|定时|一起|等到|到时候|先|但是|除外|除[了去]|一会|分别|其他|接着|的时候|[;；、&+]|[0-9一二三四五六七八九十]点[钟半整]")
	collection    = regexp.MustCompile("所有|全部|全都|都|全屋|全家|全[开关]|统统|每一?[个盏台]")
	multiple      = regexp.MustCompile("([几多两二三四五六七八九十百]|[2-9]|[0-9]{2,})[个盏台]")
	question      = regexp.MustCompile("吗|么|是否|有没有|没(有)?[呀啊呢吧]?$|多少|什么|几度|多[高大少热冷]|查|显示|看看|看一下|看下|[?？]|告诉我|是不是|还是|状态$|怎么样|如何|呢$|读数|几成|[开关亮转]着没|开没开|关没关|亮没亮|转没转")
	relative      = regexp.MustCompile("降|升|调[低高]|增加|增大|减少|减小|负|加[0-9一二三四五六七八九十]|减[0-9一二三四五六七八九十]|[-−][0-9一二三四五六七八九十]|超过|以上|以下|至少|至多|大于|小于|大概|左右")
	actionPattern = regexp.MustCompile("打开|开启|开一下|开一开|开下|开个|点亮|亮起来|通电|接通|启动|转起来|关掉|关闭|关一下|关一关|关下|关上|熄灭|熄掉|熄了|熄一下|熄|断个电|断电|停一停|停了|停止|停下|切断|^开|^关|开$|关$|开了|关了")
	onPattern     = regexp.MustCompile("^(打开|开启|开一下|开一开|开下|开个|点亮|亮起来|通电|接通|启动|转起来|开|开了)$")
	units         = regexp.MustCompile("百分之" + number + "|" + number + "(?:摄氏度|度|℃|°c|%|成)")
	setter        = regexp.MustCompile("调到|调成|调为|调整到|调整至|设为|设置为|设定为|设定到|设到|调至|定在|设置|调节|设定|给到|改为")
	filler        = regexp.MustCompile("请帮忙|麻烦你|麻烦|帮我|给我|帮忙|请问|请|把|让|给|能否|可以|[这那][个台盏圈]|一下子?|现在|当前|目前|正在|已经|的|呀|吧|呗|啊|了$")
	askWords      = regexp.MustCompile("是?开还是关|是?关还是开|开没开|关没关|亮没亮|转没转|打开|开启|关闭|关掉|还在|运行|[开关转亮]着|开关状态|状态|查询|查看|查一下|查|看看|看一下|看下|显示|告诉我|我想知道|想问|是不是|是否|有没有|没有|没|还|多少度|几度|是多少|多少|是什么样?|怎么样|如何|设定温度|有多高|读数|吗|呢|[?？]|[开关亮]了")
	roomSuffix    = regexp.MustCompile("(" + room.String() + ")(里面|里)")
	queryTail     = regexp.MustCompile("(是|在|有|了)+$")
	querySwitch   = regexp.MustCompile("(开|关|亮|转)$")
	queryTemp     = regexp.MustCompile("多少度|几度|室温|温度")
	speedCue      = regexp.MustCompile("风速|速度|转速|风量")
	bare          = regexp.MustCompile("^(那个|这个|它|他|她|这里|那里|这台|那台|一个|这|那|[0-9]+)?$")
	malformed     = regexp.MustCompile("[0-9.]+\\.[0-9]*\\.|[0-9][eE][0-9]|[0-9][点一二三四五六七八九十]|[零一二三四五六七八九十百][0-9]|度半|%[0-9%]")
	unitWords     = strings.NewReplacer("亮度", "", "温度", "", "风速", "", "速度", "", "转速", "", "风量", "")
	politePrefix  = regexp.MustCompile("^(请帮忙|请|麻烦你|麻烦|帮我|给我|帮忙|现在)+")
	scheduled     = regexp.MustCompile("([0-9一二三四五六七八九十]+点|[0-9]+:[0-9]+|早上|晚上|每天|待会|稍后|稍等|等会|延时|延迟)")
	declarative   = regexp.MustCompile("已经|正在|刚才|曾经|昨天|刚刚|之前|上次|本来|刚被|被|我想知道|想问|请问|为什么|怎么|何时")
)

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(s))
}

func parse(text string) (request, string) {
	var q request
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 128 || len(text) > 512 {
		return q, "指令过长或编码无效，请用一句简短的话描述单个设备操作"
	}
	s := strings.Trim(clean(text), "，,！!。")
	if s == "" {
		return q, "请输入设备指令"
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return q, "请输入单行指令"
	}
	if timerKeyword.MatchString(s) {
		return parseTimer(s)
	}
	// “当前是什么状态” is a query, not a conditional “当…时” command.
	read := question.MatchString(s)
	guard := s
	if read {
		guard = strings.ReplaceAll(s, "当前", "")
	}
	if negative.MatchString(s) || compound.MatchString(guard) {
		return q, "暂不支持否定、条件、定时或复合指令，请一次描述一个操作"
	}
	all := collection.MatchString(s)
	// A question may contain an action word. It can only produce a read.
	if read {
		q.action = "query"
		q.all = all
		s = collection.ReplaceAllString(s, "")
		// Keep 运行时长 as part of a sensor label while still handling
		// “空调还在运行吗” as a query for the AC.
		s = strings.ReplaceAll(s, "运行时长", "\x00")
		q.target = strings.ReplaceAll(filler.ReplaceAllString(askWords.ReplaceAllString(s, ""), ""), "\x00", "运行时长")
		q.target = queryTail.ReplaceAllString(q.target, "")
		if !strings.HasSuffix(q.target, "开关") {
			q.target = querySwitch.ReplaceAllString(q.target, "")
		}
		q.target = strings.ReplaceAll(q.target, "空气湿度", "湿度")
		q.target, q.hvac = hvacQueryTarget(q.target)
	} else {
		if all || multiple.MatchString(s) {
			return q, "暂不支持批量控制，请指定一个设备"
		}
		if strings.ContainsAny(s, "不没。!?") || declarative.MatchString(s) {
			return q, "无法确认操作，请明确说明要打开或关闭的设备"
		}
		// An introductory phrase may precede a command (“吃饭了，帮我…”).
		// Never drop an action, condition, scheduled time or value.
		if prefix, rest, ok := strings.Cut(s, ","); ok && strings.HasSuffix(prefix, "了") &&
			!actionPattern.MatchString(prefix) && !setter.MatchString(prefix) && !units.MatchString(prefix) &&
			!scheduled.MatchString(prefix) {
			s = rest
		}
		values := units.FindAllString(s, -1)
		remainder := units.ReplaceAllString(s, "")
		if scheduled.MatchString(remainder) {
			return q, "暂不支持定时或延迟执行"
		}
		if hvacCue.MatchString(s) {
			return parseHVAC(s)
		}
		// The final 关 in a switch's name (e.g. 墙壁开关) is not an off request.
		search := strings.ReplaceAll(politePrefix.ReplaceAllString(remainder, ""), "开关", "\x00")
		actions := actionPattern.FindAllString(search, -1)
		if len(values)+len(actions) != 1 {
			return q, "请说明一个明确的操作，例如打开、关闭、查询、调温或调节亮度"
		}
		if len(values) == 1 {
			raw := values[0]
			if malformed.MatchString(s) || relative.MatchString(s) || !setter.MatchString(s) && !strings.Contains(s, "亮度") && !speedCue.MatchString(s) {
				return q, "请使用明确的设定值和单位，例如调到 26 度或设为 50%"
			}
			factor := 1.
			switch {
			case strings.HasSuffix(raw, "成"):
				raw = strings.TrimSuffix(raw, "成")
				factor = 10
			case strings.HasPrefix(raw, "百分之"):
				raw = strings.TrimPrefix(raw, "百分之")
			case strings.HasSuffix(raw, "%"):
				raw = strings.TrimSuffix(raw, "%")
			default:
				q.action = "set_temperature"
				raw = strings.TrimSuffix(raw, "摄氏度")
				raw = strings.TrimSuffix(raw, "度")
				raw = strings.TrimSuffix(raw, "℃")
				raw = strings.TrimSuffix(raw, "°c")
			}
			if speedCue.MatchString(s) && strings.Contains(s, "亮度") ||
				q.action == "set_temperature" && (speedCue.MatchString(s) || strings.Contains(s, "亮度")) {
				return request{}, "参数和单位不匹配"
			}
			v, ok := numeric(raw)
			if !ok || v*factor > 100 {
				return request{}, "数值不在支持的范围内"
			}
			q.value = v * factor
			if q.action == "" {
				q.action = "percent" // resolved to light or fan after retrieval
				if strings.Contains(s, "亮度") {
					q.action = "set_brightness"
				}
				if speedCue.MatchString(s) {
					q.action = "set_percentage"
				}
			}
			q.target = setter.ReplaceAllString(remainder, "")
			q.target = unitWords.Replace(q.target)
		} else {
			if setter.MatchString(s) || strings.ContainsAny(s, "%℃°") {
				return q, "操作与参数不匹配"
			}
			q.action = "off"
			if onPattern.MatchString(actions[0]) {
				q.action = "on"
			}
			q.target = strings.ReplaceAll(actionPattern.ReplaceAllString(search, ""), "\x00", "开关")
		}
		q.target = filler.ReplaceAllString(q.target, "")
		// A comma inside the remaining target may join two devices.
		q.target = strings.Trim(q.target, ",")
		if strings.Contains(q.target, ",") {
			return request{}, "请一次描述一个设备操作"
		}
	}
	q.target = roomSuffix.ReplaceAllString(canonical(q.target), "$1")
	// Keep the requested reading in the retrieval target when the utterance
	// contains just a location and a question such as “客厅里有多少度”.
	if q.action == "query" && queryTemp.MatchString(s) && room.MatchString(q.target) && room.ReplaceAllString(floor.ReplaceAllString(q.target, ""), "") == "" {
		q.target += "温度"
	}
	if bare.MatchString(q.target) {
		return request{}, "请说明要操作的设备名称或所在区域"
	}
	return q, ""
}

func numeric(s string) (float64, bool) {
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return n, n >= 0 && n <= 100
	}
	s = strings.NewReplacer("两", "二", "〇", "零").Replace(s)
	integer, decimal, dot := strings.Cut(s, "点")
	digit := func(x string) int {
		if utf8.RuneCountInString(x) != 1 {
			return -1
		}
		return slices.Index([]rune("零一二三四五六七八九"), []rune(x)[0])
	}
	var whole int
	switch {
	case integer == "一百":
		whole = 100
	case strings.Contains(integer, "十"):
		a, b, _ := strings.Cut(integer, "十")
		hi, lo := 1, 0
		if a != "" {
			hi = digit(a)
			if hi < 1 {
				return 0, false
			}
		}
		if b != "" {
			lo = digit(b)
			if lo < 1 {
				return 0, false
			}
		}
		whole = hi*10 + lo
	default:
		whole = digit(integer)
		if whole < 0 {
			return 0, false
		}
	}
	if !dot {
		return float64(whole), true
	}
	if decimal == "" {
		return 0, false
	}
	var buf strings.Builder
	buf.WriteString(strconv.Itoa(whole))
	buf.WriteByte('.')
	for _, r := range decimal {
		n := digit(string(r))
		if n < 0 {
			return 0, false
		}
		buf.WriteByte(byte('0' + n))
	}
	n, err := strconv.ParseFloat(buf.String(), 64)
	return n, err == nil
}
