package calendar

import "time"

// Hong Kong Observatory, Gregorian-Lunar Calendar Conversion Table.
// https://www.hko.gov.hk/tc/gts/time/conversion.htm
// Regenerate with tools/calendar/generate.py. No network or I/O at runtime.
const (
	FirstYear = 1901
	LastYear  = FirstYear + len(years) - 1
)

// start is one-based within the Gregorian year. The first entry includes
// January 1, so it may start before day 1. Negative months indicate 闰月.
type lunarStart struct{ start, month int16 }

type calendarYear struct {
	months [14]lunarStart
	terms  [24]uint8
}

var (
	stems      = []rune("甲乙丙丁戊己庚辛壬癸")
	branches   = []rune("子丑寅卯辰巳午未申酉戌亥")
	animals    = []rune("鼠牛虎兔龙蛇马羊猴鸡狗猪")
	monthNames = [...]string{"", "正月", "二月", "三月", "四月", "五月", "六月", "七月", "八月", "九月", "十月", "冬月", "腊月"}
	dayNames   = [...]string{"",
		"初一", "初二", "初三", "初四", "初五", "初六", "初七", "初八", "初九", "初十",
		"十一", "十二", "十三", "十四", "十五", "十六", "十七", "十八", "十九", "二十",
		"廿一", "廿二", "廿三", "廿四", "廿五", "廿六", "廿七", "廿八", "廿九", "三十",
	}
	termNames = [...]string{
		"小寒", "大寒", "立春", "雨水", "惊蛰", "春分", "清明", "谷雨",
		"立夏", "小满", "芒种", "夏至", "小暑", "大暑", "立秋", "处暑",
		"白露", "秋分", "寒露", "霜降", "立冬", "小雪", "大雪", "冬至",
	}
)

// Local looks up the civil date in now's location, as displayed by
// panel.datetime. Lunar years change on 正月初一. Solar terms are all-day
// labels on the calendar's published date, not local timestamps.
func Local(now time.Time) (map[string]any, bool) {
	y, m, d := now.Date()
	if y < FirstYear || y > LastYear {
		return nil, false
	}
	data := &years[y-FirstYear]
	n := int16(now.YearDay())
	current := data.months[0]
	for _, next := range data.months[1:] {
		if next.start == 0 || next.start > n {
			break
		}
		current = next
	}
	month := current.month
	prefix := ""
	if month < 0 {
		month = -month
		prefix = "闰"
	}
	if m <= time.February && month >= 11 {
		y--
	}
	term := ""
	first := 2 * (int(m) - 1)
	for i := first; i < first+2; i++ {
		if int(data.terms[i]) == d {
			term = termNames[i]
		}
	}
	return map[string]any{
		"lunar_year":  string(stems[(y-4)%10]) + string(branches[(y-4)%12]),
		"zodiac":      string(animals[(y-4)%12]),
		"lunar_month": prefix + monthNames[month],
		"lunar_day":   dayNames[n-current.start+1],
		"solar_term":  term,
	}, true
}
