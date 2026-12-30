package deviceassistant

import (
	"strings"
	"testing"
)

func TestSelectorCommands(t *testing.T) {
	devices := []Device{
		{ID: "select.lr", Name: "左右风向", Parent: "2楼主卧-华菱空调", Options: []string{"off", "left", "left_mid", "middle", "right_mid", "right"}},
		{ID: "select.ud", Name: "上下风向", Parent: "2楼主卧-华菱空调", Options: []string{"off", "up", "up_mid", "middle", "down_mid", "down"}},
		{ID: "input_select.wash", Name: "洗衣程序", Aliases: []string{"水洗程序"}, Options: []string{"轻柔", "强力", "eCo Mode", "自动", "auto"}},
		{ID: "climate.ac", Name: "2楼主卧-华菱空调"},
		{ID: "panel.theme", Name: "主题", Domain: "select", Options: []string{"auto", "dark", "light"}},
		{ID: "panel.auto_theme_source", Name: "自动主题依据", Domain: "select", Options: []string{"time", "sensor"}},
	}
	idx := NewIndex()
	refresh := func() {
		t.Helper()
		if err := idx.Update(t.Context(), devices, nil); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	check := func(text, id, opt string) {
		t.Helper()
		r, err := idx.Resolve(text, nil)
		want := "select_option"
		if opt == "" {
			want = "query"
		}
		if err != nil || r.ID != id || r.Mode != opt || r.Intent != want {
			t.Fatalf("%s => %+v %v", text, r, err)
		}
	}
	check("空调上下风向调到中间", "select.ud", "middle")
	check("上下风向设为中上", "select.ud", "up_mid")
	check("空调左右风向调到左中", "select.lr", "left_mid")
	check("把二楼主卧空调左右风向调到右边", "select.lr", "right")
	check("主卧华菱空调的水平风向调到右中", "select.lr", "right_mid")
	check("空调垂直风向调到中下", "select.ud", "down_mid")
	check("空调上下风向现在是什么", "select.ud", "")
	check("左右风向调到off", "select.lr", "off")
	check("上下风向中间", "select.ud", "middle")
	check("洗衣程序切换到轻柔", "input_select.wash", "轻柔")
	check("洗衣程序切换到自动", "input_select.wash", "自动")
	check("洗衣程序选择eco mode", "input_select.wash", "eCo Mode")
	check("水洗程序改为强力", "input_select.wash", "强力")
	check("查看洗衣程序", "input_select.wash", "")
	check("主题切换到深色", "panel.theme", "dark")
	check("主题设为浅色", "panel.theme", "light")
	check("自动主题依据改成光照", "panel.auto_theme_source", "sensor")
	check("自动主题依据切换到时间", "panel.auto_theme_source", "time")
	check("请问左右风向在哪个位置？", "select.lr", "")
	for _, text := range []string{"空调风向调到中间", "上下风向调到左", "一楼上下风向设为上", "水洗程序选择强", "左右风向调到未知", "上下风向调到"} {
		if r, ok := idx.resolveOption(text); !ok || r.Intent != "" || r.Reason == "" {
			t.Fatal(text, r, ok)
		}
	}
	for _, text := range []string{"空调自动风", "空调风速百分之五十", "打开主卧空调", "空调调到送风模式", "空调调到26度", "主卧风扇定时半小时", "空调现在是什么模式"} {
		if r, ok := idx.resolveOption(text); ok {
			t.Fatal(text, r)
		}
	}
	for _, text := range []string{"不要把左右风向调到左", "如果空调打开就把左右风向调到左", "空调上下风向调到中间再关闭空调", "上下风向调到中间吗", "左右风向设为左，打开主卧空调", "上下风向设为上或下", "上下风向设为\n上", "把二楼和一楼上下风向设为上", "左右风向切换到左中或者右中", "不要选择洗衣程序强力"} {
		if r, err := idx.Resolve(text, nil); err != nil || r.Intent != "" && r.Intent != "query" {
			t.Fatal(text, r, err)
		}
	}
	devices[0].ReadOnly = true
	devices = append(devices, Device{ID: "select.other", Name: "左右风向", Parent: "一楼书房空调", Options: []string{"right"}})
	refresh()
	if r, ok := idx.resolveOption("空调左右风向调到右"); !ok || r.Intent != "" || !strings.Contains(r.Reason, "多个") {
		t.Fatal(r)
	}
	idx.Location = Location{Room: "主卧", Floor: "2F"}
	if r, ok := idx.resolveOption("空调左右风向调到右"); !ok || r.Intent != "" || !strings.Contains(r.Reason, "查询") {
		t.Fatal(r)
	}
	check("一楼空调左右风向调到右", "select.other", "right")
	check("查询空调左右风向", "select.lr", "")
}
