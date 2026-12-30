package deviceassistant

import "testing"

func TestSpokenTargets(t *testing.T) {
	for _, tc := range []struct {
		text, target string
		all          bool
	}{
		{"主卧灯现在是否开着", "主卧灯", false},
		{"2楼主卧灯现在是否开着", "2楼主卧灯", false},
		{"2F主卧吸顶灯现在是否开着", "2楼主卧吸顶灯", false},
		{"请问二层主卧里面的灯是不是还亮着？", "2楼主卧灯", false},
		{"主卧灯开没开", "主卧灯", false},
		{"主卧灯当前是什么状态", "主卧灯", false},
		{"风扇现在转吗", "风扇", false},
		{"查询墙壁开关", "墙壁开关", false},
		{"告诉我主卧那盏夜灯是开还是关", "主卧夜灯", false},
		{"帮忙看下主卧风扇还在转着没", "主卧风扇", false},
		{"面板运行时长是多少", "面板运行时长", false},
		{"帮我看看客厅空气湿度有多高", "客厅湿度", false},
		{"客厅里现在有多少度呀？", "客厅温度", false},
		{"一楼客厅空调设定温度是多少", "1楼客厅空调", false},
		{"厨房的插座还有电吗", "厨房插座有电", false},
		{"所有灯开着吗", "灯", true},
		{"主卧灯都开着吗", "主卧灯", true},
		{"二楼全部风扇是否在运行？", "2楼风扇", true},
		{"查一下全屋所有灯的状态", "灯", true},
		{"主卧的每一盏灯都亮着吗", "主卧灯", true},
		{"查询走廊内筒灯", "走廊内筒灯", false},
	} {
		q, why := parse(tc.text)
		if why != "" || q.action != "query" || q.target != tc.target || q.all != tc.all {
			t.Errorf("%s: got %+v %s, want query %q all=%v", tc.text, q, why, tc.target, tc.all)
		}
	}
}

func TestSpokenWrites(t *testing.T) {
	for _, tc := range []struct{ text, target, action string }{
		{"请帮忙现在关主卧灯", "主卧灯", "off"},
		{"麻烦帮我开一下二层主卧的风扇", "2楼主卧风扇", "on"},
		{"书房那盏台灯麻烦开一下呗", "书房台灯", "on"},
		{"吃饭了，帮我把餐桌上方的灯点亮", "餐桌上方灯", "on"},
		{"一层客厅那圈氛围灯，亮度给我调到百分之二十", "1楼客厅氛围灯", "set_brightness"},
		{"打开走廊内筒灯", "走廊内筒灯", "on"},
	} {
		q, why := parse(tc.text)
		if why != "" || q.target != tc.target || q.action != tc.action || q.all {
			t.Errorf("%s: got %+v %s", tc.text, q, why)
		}
	}
}

func TestNoBatchControl(t *testing.T) {
	for _, text := range []string{
		"关掉所有灯", "打开全家的灯", "打开全屋的灯", "主卧灯全部关闭",
		"帮我把灯都打开", "每台风扇风速调到五成", "把所有灯调到50%",
		"都关掉吧", "不要打开主卧灯", "先开灯然后打开风扇",
		"打开主卧灯和客厅灯", "如果天黑就开灯", "关灯再打开落地扇",
		"打开两盏灯", "主卧灯全开", "把主卧灯统统关掉", "打开主卧灯，客厅灯",
	} {
		if q, why := parse(text); why == "" {
			t.Errorf("unexpected intent for %q: %+v", text, q)
		}
	}
}
