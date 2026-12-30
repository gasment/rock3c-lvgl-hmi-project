package scene

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ModelSpec is per-instance layout data. Geometry and the device manifest
// belong to Asset; only configured devices consume action/route slots.
type ModelSpec struct {
	Src         string       `json:"src"`
	View        string       `json:"view"`
	Camera      *ModelCamera `json:"camera,omitempty"`
	AutoReset   *ModelReset  `json:"auto_reset,omitempty"`
	ResetOnHide bool         `json:"reset_on_hide,omitempty"`
	Hotspots    bool         `json:"hotspots"`
	Devices     []string     `json:"devices"`
}

func (m *ModelSpec) Extend(n *Node) { n.Model3D = m }

func (m *ModelSpec) validate(assets map[string]Asset) error {
	if err := m.validateCamera(); err != nil {
		return err
	}
	if m.Src == "none" && len(m.Devices) == 0 && m.View == "" && m.Camera == nil {
		return nil
	}
	a := assets[m.Src]
	if a.Kind != "model_3d" || a.Model == nil {
		return fmt.Errorf("src %q 需要已注册的三维模型资源 ID", m.Src)
	}
	if m.View != "" && !slices.Contains(a.Model.Views, m.View) {
		return fmt.Errorf("模型 %s 没有视角 %q", m.Src, m.View)
	}
	if len(m.Devices) > 8 {
		return fmt.Errorf("模型设备最多 8 个")
	}
	for i, id := range m.Devices {
		if i > 0 && m.Devices[i-1] >= id {
			return fmt.Errorf("模型设备顺序或 ID 无效 %q", id)
		}
		if !slices.ContainsFunc(a.Model.Devices, func(d ModelDevice) bool { return d.ID == id }) {
			return fmt.Errorf("模型 %s 没有设备 %q", m.Src, id)
		}
	}
	return nil
}

func (m *ModelSpec) validateActions(a Interaction) error {
	if a.Mask&3 != 0 {
		return fmt.Errorf("模型点击动作应配置在 devices.<id>.tap_action")
	}
	used := map[string]bool{}
	for _, b := range a.Buttons {
		if b.Mask != int(ButtonMatrixTap) || used[b.ID] || !slices.Contains(m.Devices, b.ID) {
			return fmt.Errorf("模型设备动作无效 %q", b.ID)
		}
		used[b.ID] = true
	}
	return nil
}

func (m *ModelSpec) fieldType(key string) string {
	if m == nil {
		return ""
	}
	if key == "night" {
		return "bool"
	}
	if key == "ambient_level" {
		return "string"
	}
	raw, ok := strings.CutPrefix(key, "model_state_")
	i, err := strconv.Atoi(raw)
	if !ok || err != nil || i < 0 || i >= len(m.Devices) || strconv.Itoa(i) != raw {
		return ""
	}
	return "string"
}

// Following the common interaction word, before the optional SCN4 extension.
// Device routes are zero based. The tap packet reserves index 0 for the widget.
func (m *ModelSpec) write(put func(int), str func(string), a Interaction) {
	str(m.Src)
	str(m.View)
	m.writeCamera(put)
	put(len(m.Devices))
	for _, id := range m.Devices {
		str(id)
		mask := 0
		for _, b := range a.Buttons {
			if b.ID == id {
				mask = b.Mask
				break
			}
		}
		put(mask)
	}
}
