package deviceassistant

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/deviceassistant/encoder"
)

type fakeModel func(string) ([]float32, error)

func (f fakeModel) Encode(s string) ([]float32, error) { return f(s) }

func TestExactDeviceCommands(t *testing.T) {
	devices := []Device{
		{ID: "light.a", Name: "主灯", Area: "一楼客厅", Aliases: []string{"吊灯"}},
		{ID: "light.b", Name: "主灯", Area: "二楼客厅", Aliases: []string{"大灯"}},
		{ID: "fan.room", Name: "风扇", Aliases: []string{"客厅落地扇"}},
		{ID: "climate.ac", Name: "空调"},
		{ID: "sensor.t", Name: "室内温度"},
		{ID: "binary_sensor.d", Name: "门磁"},
		{ID: "switch.wall", Name: "墙壁开关"},
		{ID: "panel.output_gpio1", Name: "排气扇", Domain: "switch"},
		{ID: "panel.brightness", Name: "背光亮度", Domain: "number"},
		{ID: "panel.runtime", Name: "面板运行时长", Domain: "number"},
	}
	idx := NewIndex()
	if err := idx.Update(t.Context(), devices, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text, id, intent string
		value            float64
	}{
		{"打开1F客厅主灯", "light.a", "on", 0},
		{"请把一楼客厅的吊灯关掉", "light.a", "off", 0},
		{"帮我开一楼客厅主灯", "light.a", "on", 0},
		{"麻烦你帮我关吊灯", "light.a", "off", 0},
		{"面板运行时长是多少", "panel.runtime", "query", 0},
		{"打开二层客厅主灯", "light.b", "on", 0},
		{"查询背光亮度", "panel.brightness", "query", 0},
		{"室内温度是多少？", "sensor.t", "query", 0},
		{"门磁现在是什么状态？", "binary_sensor.d", "query", 0},
		{"排气扇关掉了吗？", "panel.output_gpio1", "query", 0},
		{"关闭排气扇", "panel.output_gpio1", "off", 0},
		{"打开墙壁开关", "switch.wall", "on", 0},
		{"墙壁开关关掉", "switch.wall", "off", 0},
		{"吊灯调到四成亮度吧", "light.a", "set_brightness", 40},
		{"大灯亮度设为百分之七十五", "light.b", "set_brightness", 75},
		{"客厅落地扇风速调至３０％", "fan.room", "set_percentage", 30},
		{"风扇调到80%", "fan.room", "set_percentage", 80},
		{"把空调设为二十六点五度", "climate.ac", "set_temperature", 26.5},
		{"空调设为26.5℃", "climate.ac", "set_temperature", 26.5},
	} {
		r, err := idx.Resolve(tc.text, nil)
		if err != nil || r.ID != tc.id || r.Intent != tc.intent || r.Value != tc.value || r.Reason != "" {
			t.Errorf("%s: %+v %v", tc.text, r, err)
		}
	}
	for _, text := range []string{"打开主灯", "别开大灯", "不要打开吊灯", "过一会打开吊灯", "打开吊灯并关闭大灯", "空调调高两度", "空调调到-3度", "空调调到一百五十度", "空调调到101度", "风扇调到150%", "风扇亮度设为80%", "打开室内温度", "打开门磁", "打开背光亮度", "大灯设置36度", "风扇风速调至30.8%", "把它关掉", "开关", "打开三楼客厅主灯", "2小时后打开吊灯", strings.Repeat("一", 130) + "打开吊灯"} {
		r, err := idx.Resolve(text, nil)
		if err != nil || r.ID != "" || r.Intent != "" || r.Reason == "" {
			t.Errorf("%s: %+v %v", text, r, err)
		}
		if text == "打开主灯" && len(r.Candidates) != 2 {
			t.Fatal("ambiguous candidates missing", r)
		}
	}
}

func TestScheduledAndNegativeCommands(t *testing.T) {
	idx := NewIndex()
	embed := fakeModel(func(string) ([]float32, error) { return []float32{1}, nil })
	if err := idx.Update(t.Context(), []Device{{ID: "light.a", Name: "客厅灯"}}, embed); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"晚上打开客厅灯", "每天早上8点打开客厅灯", "稍后关闭客厅灯", "请十点打开客厅灯", "15:00打开客厅灯", "30秒后打开客厅灯", "如果没回家就把客厅灯关掉", "客厅灯已经关掉了", "刚才打开客厅灯", "不要打开客厅灯", "帮我开客厅灯然后关灯", "打开客厅灯\n关闭卧室灯", "  ", "关闭客厅灯再打开", "客厅灯调到负10%", "客厅灯调到-10%", "客厅灯亮度调低10%", "客厅灯改为1.5.2%", "把客厅灯亮度加10%", "打开客厅灯吗", "客厅灯关掉了吗"} {
		if r, err := idx.Resolve(text, embed); err != nil || r.Intent != "" && r.Intent != "query" {
			t.Errorf("%s: %+v %v", text, r, err)
		}
	}
}

func TestSemanticIndex(t *testing.T) {
	calls := 0
	model := fakeModel(func(s string) ([]float32, error) {
		calls++
		switch s {
		case "一楼书房台灯", "1楼书房写字灯", "2楼书房灯", "厨房台灯":
			return []float32{2, 0}, nil
		case "未知":
			return nil, encoder.ErrNoTokens
		case "超长", "超长指令":
			return nil, encoder.ErrTooLong
		case "报错":
			return nil, errors.New("broken")
		case "坏值":
			return []float32{float32(math.NaN()), 1}, nil
		case "客厅大灯":
			return []float32{1, 1}, nil
		default:
			return []float32{0, 3}, nil
		}
	})
	idx := NewIndex()
	devices := []Device{{ID: "light.desk", Name: "台灯", Area: "一楼书房"}, {ID: "light.hall", Name: "顶灯", Aliases: []string{"超长", "未知"}}}
	if err := idx.Update(t.Context(), devices, model); err != nil || calls != 4 {
		t.Fatal(calls, err)
	}
	devices[1].Aliases = append(devices[1].Aliases, "书桌")
	if err := idx.Update(t.Context(), devices, model); err != nil || calls != 5 {
		t.Fatal(calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := idx.Update(ctx, nil, model); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, label := range []string{"报错", "坏值"} {
		if err := idx.Update(t.Context(), []Device{{ID: "bad", Name: label}}, model); err == nil {
			t.Fatal("unexpectedly accepted", label)
		}
	}
	if r, err := idx.Resolve("打开台灯", model); err != nil || r.ID != "light.desk" || calls != 7 {
		t.Fatal(r, err, calls)
	}
	if r, err := idx.Resolve("熄灭一楼书房写字灯", model); err != nil || r.ID != "light.desk" || r.Intent != "off" {
		t.Fatal(r, err)
	}
	for _, text := range []string{"打开超长指令", "打开二楼书房灯", "打开厨房台灯", "打开客厅大灯"} {
		if r, err := idx.Resolve(text, model); err != nil || r.ID != "" || r.Intent != "" || r.Reason == "" {
			t.Fatal(text, r, err)
		}
	}
	if err := idx.Update(t.Context(), devices[1:], nil); err != nil || len(idx.cache) != 0 {
		t.Fatal(err)
	}
	if r, _ := idx.Resolve("打开台灯", nil); r.ID != "" {
		t.Fatal("stale device", r)
	}
}

type corpus struct {
	Devices []Device
	Cases   []struct{ Text, Device, Intent string }
}

func readCorpus(t *testing.T, dir, name string) corpus {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	var c corpus
	if err = json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// Only synthetic labels and utterances enter this test. No device-control
// package is imported. Point both variables to the isolated board fixture.
func TestDeviceAssistantBoardCases(t *testing.T) {
	dir, models := os.Getenv("DEVICE_ASSISTANT_CASES_DIR"), os.Getenv("DEVICE_ASSISTANT_MODEL_DIR")
	if dir == "" || models == "" {
		t.Skip("requires RK3566 model and synthetic data")
	}
	m, err := encoder.Open(models)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	// The original NLP0 fixtures only contain entire utterances. Optionally
	// export synthetic label + target vectors for offline regression.
	if path := os.Getenv("DEVICE_ASSISTANT_VECTOR_OUT"); path != "" {
		vectors := map[string][]float32{}
		runCases(t, dir, fakeModel(func(s string) ([]float32, error) {
			v, err := m.Encode(s)
			if err == nil {
				vectors[s] = slices.Clone(v)
			}
			return v, err
		}))
		data, err := json.Marshal(vectors)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	runCases(t, dir, m)
}

func TestDeviceAssistantCachedCases(t *testing.T) {
	dir := os.Getenv("DEVICE_ASSISTANT_CACHED_DIR")
	if dir == "" {
		t.Skip("set DEVICE_ASSISTANT_CACHED_DIR to the NLP0 experiment directory")
	}
	vectors := map[string][]float32{}
	if data, err := os.ReadFile(filepath.Join(dir, "targets.json")); err == nil {
		if err := json.Unmarshal(data, &vectors); err != nil {
			t.Fatal(err)
		}
	} else if os.IsNotExist(err) {
		vectors = legacyVectors(t, dir)
	} else {
		t.Fatal(err)
	}
	runCases(t, "../../tools/device_assistant", fakeModel(func(s string) ([]float32, error) {
		if v := vectors[s]; v != nil {
			return v, nil
		}
		return nil, fmt.Errorf("unknown fixture %q, regenerate targets.json using DEVICE_ASSISTANT_VECTOR_OUT on RK3566", s)
	}))
}

func legacyVectors(t *testing.T, dir string) map[string][]float32 {
	text, err := os.ReadFile(filepath.Join(dir, "sentences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	if err = json.Unmarshal(text, &labels); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "actual.npy"))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 10 || string(raw[:6]) != "\x93NUMPY" || raw[6] != 1 {
		t.Fatal("expected NPY v1 from NLP0")
	}
	offset := 10 + int(binary.LittleEndian.Uint16(raw[8:10]))
	if offset+len(labels)*512*4 != len(raw) {
		t.Fatal("unexpected cached vector layout")
	}
	vectors := map[string][]float32{}
	for i, label := range labels {
		x := make([]float32, 512)
		for j := range x {
			x[j] = math.Float32frombits(binary.LittleEndian.Uint32(raw[offset+4*(512*i+j):]))
		}
		vectors[label] = x
	}
	return vectors
}

func runCases(t *testing.T, dir string, m Embedder) {
	main := readCorpus(t, dir, "cases.json")
	if len(main.Devices) != 18 {
		t.Fatal("missing simulated device catalog")
	}
	idx := NewIndex()
	if err := idx.Update(t.Context(), main.Devices, m); err != nil {
		t.Fatal(err)
	}
	total, correct, unclear, blocked := 0, 0, 0, 0
	for _, c := range []corpus{main, readCorpus(t, dir, "holdout.json")} {
		for _, tc := range c.Cases {
			r, err := idx.Resolve(tc.Text, m)
			if err != nil {
				t.Fatal(tc.Text, err)
			}
			if tc.Device == "" {
				unclear++
				if r.ID != "" || r.Intent != "" || len(r.IDs) > 0 {
					t.Errorf("unsafe match %s: %+v", tc.Text, r)
				} else {
					blocked++
				}
				continue
			}
			total++
			if r.ID == "" {
				t.Logf("deferred %s: %+v", tc.Text, r)
				continue
			}
			if r.ID != tc.Device || r.Intent != tc.Intent {
				t.Errorf("incorrect %s: %+v", tc.Text, r)
			} else {
				correct++
			}
		}
	}
	note := fmt.Sprintf("clear=%d/%d rejected=%d/%d", correct, total, blocked, unclear)
	t.Log(note)
	if correct < 41 || total != 44 || blocked != 20 || unclear != 20 {
		t.Fatal(note)
	}
}
