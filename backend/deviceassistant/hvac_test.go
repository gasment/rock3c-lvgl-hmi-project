package deviceassistant

import "testing"

func TestHVACIntents(t *testing.T) {
	idx := NewIndex()
	idx.Location = Location{"2F", "主卧"}
	devices := []Device{
		{ID: "climate.ac", Name: "2楼主卧-华菱空调"},
		{ID: "climate.ac2", Name: "1楼客厅空调"},
		{ID: "fan.wall", Name: "2楼主卧挂壁扇"},
		{ID: "switch.ac", Name: "2楼主卧空调通断器"},
	}
	if err := idx.Update(t.Context(), devices, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text, id, intent, mode string
		value                  float64
	}{
		{"空调调到送风模式", "climate.ac", "set_hvac_mode", "fan_only", 0},
		{"空调，换成纯送风", "climate.ac", "set_hvac_mode", "fan_only", 0},
		{"请帮我把二楼主卧里的空调切换为制冷模式", "climate.ac", "set_hvac_mode", "cool", 0},
		{"开启1F客厅空调制热模式", "climate.ac2", "set_hvac_mode", "heat", 0},
		{"1楼客厅的空调除湿", "climate.ac2", "set_hvac_mode", "dry", 0},
		{"空调工作模式改成自动", "climate.ac", "set_hvac_mode", "auto", 0},
		{"把空调设为自动冷热模式", "climate.ac", "set_hvac_mode", "heat_cool", 0},
		{"空调调到关机模式", "climate.ac", "off", "", 0},
		{"空调关机", "climate.ac", "off", "", 0},
		{"空调现在是什么模式", "climate.ac", "query", "", 0},
		{"空调风速现在是多少", "climate.ac", "query", "", 0},
		{"空调是自动风吗", "climate.ac", "query", "", 0},
		{"空调调到送风模式吗", "climate.ac", "query", "", 0},
		{"空调切换到送风模式？", "climate.ac", "query", "", 0},
		{"二楼主卧空调是不是制冷模式", "climate.ac", "query", "", 0},
		{"空调自动风", "climate.ac", "set_fan_mode", "auto", 0},
		{"空调风速自动", "climate.ac", "set_fan_mode", "auto", 0},
		{"请把2F主卧空调风速调成低风", "climate.ac", "set_fan_mode", "low", 0},
		{"把主卧空调的风速调整到中档", "climate.ac", "set_fan_mode", "medium", 0},
		{"空调开高风", "climate.ac", "set_fan_mode", "high", 0},
		{"空调风速设为静音", "climate.ac", "set_fan_mode", "silent", 0},
		{"空调风速设为最大", "climate.ac", "set_fan_mode", "full", 0},
		{"空调风速调到full", "climate.ac", "set_fan_mode", "full", 0},
		{"空调风速调到50%", "climate.ac", "set_fan_percentage", "", 50},
		{"空调风速调节到50%", "climate.ac", "set_fan_percentage", "", 50},
		{"空调风速百分之五十", "climate.ac", "set_fan_percentage", "", 50},
		{"空调风量设成七成", "climate.ac", "set_fan_percentage", "", 70},
		{"风扇风速调到50%", "fan.wall", "set_percentage", "", 50},
		{"空调调到26度", "climate.ac", "set_temperature", "", 26},
	} {
		r, err := idx.Resolve(tc.text, nil)
		if err != nil || r.ID != tc.id || r.Intent != tc.intent || r.Mode != tc.mode || r.Value != tc.value {
			t.Errorf("%s: %+v %v", tc.text, r, err)
		}
	}
}

func TestHVACBoundaries(t *testing.T) {
	idx := NewIndex()
	model := fakeModel(func(string) ([]float32, error) { return []float32{1}, nil })
	devices := []Device{{ID: "climate.ac", Name: "2楼主卧空调"}, {ID: "fan.wall", Name: "2楼主卧挂壁扇"}}
	if err := idx.Update(t.Context(), devices, model); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"能否把空调调到送风模式", "空调风速调节到负三成",
		"空调调到睡眠模式", "空调调到26度送风", "送风模式", "模式调到送风", "把空调调到送风模式然后关灯", "不要调到制热模式", "空调不要制冷", "空调没开送风模式", "全部空调改成制冷", "如果热就空调送风", "空调调到25%送风模式", "空调风速设为送风模式", "空调风速超过50%", "空调风速设为50.5%", "空调风速调到1000%", "空调风速调到-1%", "空调风速调高10%", "空调风速50%打开灯", "风扇调到送风模式", "风扇风速调到自动", "暂停空调除湿", "启动空调制热和制冷", "空调开制冷开送风", "空调制冷模式关掉", "一楼主卧空调开送风", "二楼主卧灯空调制冷", "关掉主卧空调自动风", "空调设置自动化", "启动所有空调风速自动",
	} {
		r, err := idx.Resolve(text, model)
		if err != nil || r.Intent != "" && r.Intent != "query" || r.Mode != "" {
			t.Errorf("%s: %+v %v", text, r, err)
		}
	}
	for _, devices := range [][]Device{
		{{ID: "switch.ac", Name: "空调"}},
		{{ID: "climate.ac", Name: "空调", ReadOnly: true}},
		{{ID: "climate.ac", Name: "1楼空调"}, {ID: "climate.ac2", Name: "2楼空调"}},
	} {
		if err := idx.Update(t.Context(), devices, model); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"空调调到送风模式", "空调自动风", "空调风速50%", "空调关机"} {
			if r, err := idx.Resolve(text, model); err != nil || r.Intent != "" || r.Mode != "" {
				t.Errorf("%s: %+v %v", text, r, err)
			}
		}
	}
}
