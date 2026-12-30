package deviceassistant

import "testing"

func TestTimerIntents(t *testing.T) {
	for _, tc := range []struct {
		text, target, action string
		seconds              float64
	}{
		{"主卧落地扇定时30分钟", "主卧落地扇", "timer_start", 1800},
		{"启动主卧落地扇定时器", "主卧落地扇", "timer_start", 0},
		{"主卧落地扇定时器开始", "主卧落地扇", "timer_start", 0},
		{"暂停主卧落地扇定时器", "主卧落地扇", "timer_pause", 0},
		{"继续主卧落地扇定时器", "主卧落地扇", "timer_resume", 0},
		{"恢复主卧落地扇倒计时", "主卧落地扇", "timer_resume", 0},
		{"取消主卧落地扇定时器", "主卧落地扇", "timer_cancel", 0},
		{"主卧落地扇定时还剩多久", "主卧落地扇", "query", 0},
		{"查询二楼主卧风扇的计时器", "2楼主卧风扇", "query", 0},
		{"请帮我把2F主卧空调的定时器设为一个半小时", "2楼主卧空调", "timer_start", 5400},
		{"请问计时器还剩多少分钟？", "", "query", 0},
		{"倒计时剩余时间", "", "query", 0},
		{"查询主卧风扇定时剩余时长", "主卧风扇", "query", 0},
		{"暂停计时器", "", "timer_pause", 0},
		{"继续计时器", "", "timer_resume", 0},
		{"取消定时", "", "timer_cancel", 0},
		{"设置定时器两小时十五分十秒", "", "timer_start", 8110},
		{"厨房定时器设置为二十四小时", "厨房", "timer_start", 86400},
		{"定时９０分钟", "", "timer_start", 5400},
		{"风扇定时半小时", "风扇", "timer_start", 1800},
		{"风扇定时1.5小时", "风扇", "timer_start", 5400},
		{"风扇定时一点五小时", "风扇", "timer_start", 5400},
		{"计时器半分钟", "", "timer_start", 30},
		{"定时一秒", "", "timer_start", 1},
	} {
		q, why := parse(tc.text)
		if why != "" || !q.timer || q.action != tc.action || q.target != tc.target || q.value != tc.seconds || q.all {
			t.Errorf("%s: %+v %s", tc.text, q, why)
		}
	}
}

func TestUnsafeTimers(t *testing.T) {
	for _, s := range []string{
		"取消", "取消主卧落地扇", "打开主卧风扇定时30分钟后关闭", "定时十分钟关闭主卧风扇", "定时今天晚上九点关灯",
		"三十分钟后启动定时器", "十点启动定时器", "不要启动定时器", "别取消定时器", "请勿暂停定时器",
		"如果灯开着就启动定时器", "取消主卧和客厅的定时器", "暂停定时器并关闭卧室灯", "先暂停再启动定时器",
		"关闭所有定时器", "启动两台定时器", "暂停定时器十分钟", "取消计时器1秒", "启动定时器吗", "暂停定时器？",
		"定时-3秒", "定时0分钟", "定时0秒", "主卧风扇定时24小时1秒", "计时器25小时", "计时器999999999999999999秒",
		"定时九十五小时", "定时1小时75分钟", "计时器十秒三分钟", "启动定时器\n打开风扇", "定时器再启动计时器",
		"暂停\n定时器", "定时器设置为", "计时器", "定时", "设置定时器", "主卧灯定时亮度30%",
	} {
		if q, why := parse(s); why == "" {
			t.Errorf("%s: unexpected %+v", s, q)
		}
	}
}
