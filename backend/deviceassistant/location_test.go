package deviceassistant

import (
	"slices"
	"strings"
	"testing"
)

func TestLocalRouting(t *testing.T) {
	idx := NewIndex()
	devices := []Device{
		{ID: "switch.main", Name: "2F主卧-吸顶灯-控制", FeedbackID: "binary_sensor.feedback"},
		{ID: "binary_sensor.feedback", Name: "2F主卧-吸顶灯-反馈", ReadOnly: true},
		{ID: "switch.fan", Name: "2F主卧-落地扇通断器 Switch"},
		{ID: "fan.wall", Name: "壁挂扇", Area: "2楼卫浴"},
		{ID: "fan.other", Name: "落地扇", Area: "一楼客厅"},
		{ID: "light.night", Name: "多色温夜灯", Area: "二楼主卧"},
		{ID: "light.main", Name: "一层主卧吸顶灯", Default: true},
		{ID: "switch.rule", Name: "二楼主卧吸顶灯自动化"},
		{ID: "light.indicator", Name: "二楼主卧风扇指示灯"},
		{ID: "sensor.probe", Name: "室内探头", Area: "二层主卧", DeviceClass: "temperature"},
	}
	rebuild := func() {
		t.Helper()
		if err := idx.Update(t.Context(), devices, nil); err != nil {
			t.Fatal(err)
		}
	}
	idx.Location = Location{Floor: "2F", Room: "主卧"}
	rebuild()
	check := func(text, act, id string) {
		t.Helper()
		r, err := idx.Resolve(text, nil)
		if err != nil || r.Intent != act || r.ID != id || len(r.IDs) > 0 || (act == "") != (r.Reason != "") {
			t.Errorf("%s got %+v %v", text, r, err)
		}
	}
	check("二楼主卧天花板上的灯开着吗", "query", "binary_sensor.feedback")
	check("开灯", "", "")
	check("打开主卧大灯", "on", "switch.main")
	check("二层主卧吸顶灯现在开着吗", "query", "binary_sensor.feedback")
	check("打开主卧吸顶灯反馈", "", "")
	check("打开风扇", "on", "switch.fan")
	check("打开主卧挂壁扇", "", "")
	check("主卧风扇风速调到50%", "", "")
	check("卫生间风扇风速设为50%", "set_percentage", "fan.wall")
	check("打开一楼风扇", "on", "fan.other")
	check("关客厅风扇", "off", "fan.other")
	check("开一楼主卧灯", "on", "light.main")
	check("主卧多少度", "query", "sensor.probe")
	check("关闭所有灯", "", "")
	check("主卧风扇都关闭", "", "")
	check("主卧的灯都打开", "", "")
	check("关闭卧室灯", "", "")
	devices[0].Default = true
	rebuild()
	check("开灯", "on", "switch.main")
	check("开床头灯", "on", "light.night")
	check("开夜灯", "on", "light.night")
	for text, n := range map[string]int{"主卧灯开着吗": 2, "灯开着吗": 2, "所有灯开着吗": 3, "所有风扇开着吗": 3} {
		r, err := idx.Resolve(text, nil)
		if err != nil || r.Intent != "query" || len(r.IDs) != n || slices.Contains(r.IDs, "switch.main") {
			t.Fatal(text, r, err)
		}
	}
	devices[5].Default = true
	rebuild()
	check("开灯", "", "")
	devices[0].ReadOnly = true
	devices[5].ReadOnly = true
	rebuild()
	check("开灯", "", "")
	check("打开主卧吸顶灯", "", "")
	idx.Location = Location{}
	devices[0].ReadOnly = false
	devices[5].ReadOnly = false
	rebuild()
	check("打开风扇", "", "")
	check("打开灯", "", "")
	check("打开主卧灯", "", "")
}

func TestLogicalDeviceRoles(t *testing.T) {
	idx := NewIndex()
	in := Device{ID: "binary_sensor.state", Name: "主卧主灯反馈"}
	out := Device{ID: "switch.relay", Name: "主卧主灯控制", FeedbackID: in.ID}
	for _, tc := range []struct {
		list        []Device
		read, write string
	}{
		{[]Device{out}, out.ID, out.ID}, {[]Device{in}, in.ID, ""}, {[]Device{in, out}, in.ID, out.ID},
	} {
		if err := idx.Update(t.Context(), tc.list, nil); err != nil {
			t.Fatal(err)
		}
		for text, id := range map[string]string{"主卧灯现在是否开着": tc.read, "打开主卧灯": tc.write} {
			r, err := idx.Resolve(text, nil)
			if err != nil || r.ID != id || len(r.IDs) > 0 {
				t.Fatal(text, r, err)
			}
			if len(tc.list) == 1 && id != "" && strings.Contains(r.Candidates[0].Detail, " / 反馈 ") {
				t.Fatal("ungranted feedback exposed")
			}
		}
	}
	out.FeedbackID = ""
	idx.Update(t.Context(), []Device{in, out}, nil)
	if r, _ := idx.Resolve("主卧灯开着吗", nil); len(r.IDs) != 2 {
		t.Fatal("merged unrelated entities", r)
	}
}

func TestSemanticTargetAndBoundaries(t *testing.T) {
	idx := NewIndex()
	var input string
	model := fakeModel(func(s string) ([]float32, error) {
		input = s
		return []float32{1, 0}, nil
	})
	idx.Update(t.Context(), []Device{{ID: "light.a", Name: "主卧主灯"}, {ID: "light.b", Name: "主卧夜灯"}}, model)
	r, err := idx.Resolve("请帮我打开主卧靠窗的灯", model)
	if err != nil || input != "主卧靠窗灯" || r.Intent != "" || !r.Semantic {
		t.Fatal(input, r, err)
	}
	for _, text := range []string{"打开客厅灯", "开主卧吊扇", "打开壁灯", "请打开主卧夜灯反馈", "打开所有灯", "打开主卧客厅的灯"} {
		if r, _ := idx.Resolve(text, model); r.Intent != "" {
			t.Fatal(text, r)
		}
	}
}

func TestTimerRoutingAndExclusions(t *testing.T) {
	idx := NewIndex()
	if err := idx.Update(t.Context(), []Device{
		{ID: "timer.one", Name: "次卧空调定时器", Aliases: []string{"午休提醒"}},
		{ID: "timer.two", Name: "次卧空调定时器", Aliases: []string{"夜间提醒"}},
		{ID: "climate.ac", Name: "次卧空调"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	for text, id := range map[string]string{"暂停次卧空调定时器": "", "暂停午休提醒定时器": "timer.one", "查询夜间提醒": "timer.two", "打开次卧空调": "climate.ac"} {
		r, err := idx.Resolve(text, nil)
		if err != nil || r.ID != id || id == "" && !strings.Contains(r.Reason, "别名") {
			t.Fatal(text, r, err)
		}
	}
	x := Exclusions{}
	x.Add("次卧", "空调定时器")
	if !x.Matches("暂停次卧空调定时器") || x.Matches("打开次卧空调") {
		t.Fatal("timer exclusion")
	}
}
