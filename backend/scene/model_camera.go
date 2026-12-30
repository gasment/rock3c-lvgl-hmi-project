package scene

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
)

// Angles are degrees in the editor. Both wire formats use signed hundredths.
type ModelCamera struct {
	Yaw   float64 `json:"yaw"`
	Pitch float64 `json:"pitch"`
}

type ModelReset struct {
	Enabled  bool   `json:"enabled"`
	Delay    int    `json:"delay"`
	Duration int    `json:"duration"`
	Easing   string `json:"easing"`
}

type ModelCommand struct {
	Kind             int // 0 initial, 1 angles, 2 named preset
	Yaw, Pitch       int
	View             string
	Duration, Easing int
}

var cameraEase = []string{"linear", "ease-in", "ease-out", "ease-in-out"}
var cameraName = regexp.MustCompile("^[a-z][a-z0-9_]{0,30}$")

func cameraMilliseconds(value any, fallback, limit int) (int, error) {
	if value == nil {
		return fallback, nil
	}
	n, err := strconv.ParseFloat(fmt.Sprint(value), 64)
	if err != nil || !(n >= 0 && n <= float64(limit)) || math.Trunc(n) != n {
		return 0, fmt.Errorf("需要 0～%d 的整数毫秒", limit)
	}
	return int(n), nil
}

func cameraAngle(value any, min, max int) (int, error) {
	x, err := strconv.ParseFloat(fmt.Sprint(value), 64)
	if err != nil || !(x >= float64(min) && x <= float64(max)) {
		return 0, fmt.Errorf("需要 %d～%d 度的有限数值", min, max)
	}
	return int(math.Round(x * 100)), nil
}

// ParseModelCommand shares the same coordinate validation as the initial pose.
func ParseModelCommand(reset bool, view, duration, easing any) (ModelCommand, error) {
	var cmd ModelCommand
	var err error
	if cmd.Duration, err = cameraMilliseconds(duration, 500, 10000); err != nil {
		return cmd, fmt.Errorf("duration %w", err)
	}
	if easing == nil {
		easing = "ease-in-out"
	}
	ease, _ := easing.(string)
	cmd.Easing = slices.Index(cameraEase, ease)
	if cmd.Easing < 0 {
		return cmd, fmt.Errorf("easing 可选 %v", cameraEase)
	}
	if reset {
		if view != nil {
			return cmd, fmt.Errorf("回正使用初始视角，请移除 view")
		}
		return cmd, nil
	}
	switch v := view.(type) {
	case string:
		if !cameraName.MatchString(v) {
			return cmd, fmt.Errorf("view 需要有效的预设名称")
		}
		cmd.Kind, cmd.View = 2, v
	case map[string]any:
		if len(v) != 2 || v["yaw"] == nil || v["pitch"] == nil {
			return cmd, fmt.Errorf("自定义 view 需要且仅支持 yaw、pitch")
		}
		cmd.Kind = 1
		if cmd.Yaw, err = cameraAngle(v["yaw"], -180, 180); err != nil {
			return cmd, fmt.Errorf("view.yaw %w", err)
		}
		if cmd.Pitch, err = cameraAngle(v["pitch"], 17, 90); err != nil {
			return cmd, fmt.Errorf("view.pitch %w", err)
		}
	default:
		return cmd, fmt.Errorf("view 需要预设名称或 {yaw, pitch} 坐标")
	}
	return cmd, nil
}

func (m *ModelSpec) ConfigureCamera(config map[string]any) error {
	if v, ok := config["view"]; ok && v != "" {
		cmd, err := ParseModelCommand(false, v, nil, nil)
		if err != nil {
			return err
		}
		m.View = cmd.View
		if cmd.Kind == 1 {
			m.Camera = &ModelCamera{float64(cmd.Yaw) / 100, float64(cmd.Pitch) / 100}
		}
	}
	if raw, ok := config["reset_on_hide"]; ok {
		flag, valid := raw.(bool)
		if !valid {
			return fmt.Errorf("reset_on_hide 需要布尔值")
		}
		m.ResetOnHide = flag
	}
	raw, ok := config["auto_reset"]
	if !ok {
		return nil
	}
	options, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("auto_reset 需要配置映射")
	}
	r := ModelReset{Enabled: true, Delay: 5000, Duration: 600, Easing: "ease-in-out"}
	for k, v := range options {
		var err error
		if v == nil {
			return fmt.Errorf("auto_reset.%s 不能为空", k)
		}
		switch k {
		case "enabled":
			b, valid := v.(bool)
			if !valid {
				return fmt.Errorf("auto_reset.enabled 需要布尔值")
			}
			r.Enabled = b
		case "delay":
			r.Delay, err = cameraMilliseconds(v, 5000, 3600000)
		case "duration":
			r.Duration, err = cameraMilliseconds(v, 600, 10000)
		case "easing":
			r.Easing, _ = v.(string)
			if !slices.Contains(cameraEase, r.Easing) {
				return fmt.Errorf("auto_reset.easing 可选 %v", cameraEase)
			}
		default:
			return fmt.Errorf("auto_reset 不支持 %s", k)
		}
		if err != nil {
			return fmt.Errorf("auto_reset.%s %w", k, err)
		}
	}
	m.AutoReset = &r
	return nil
}

func (m *ModelSpec) validateCamera() error {
	if c := m.Camera; c != nil {
		if m.View != "" || !(c.Yaw >= -180 && c.Yaw <= 180 && c.Pitch >= 17 && c.Pitch <= 90) {
			return fmt.Errorf("三维模型初始视角无效")
		}
	}
	if a := m.AutoReset; a != nil && (a.Delay < 0 || a.Delay > 3600000 || a.Duration < 0 || a.Duration > 10000 || !slices.Contains(cameraEase, a.Easing)) {
		return fmt.Errorf("三维模型 auto_reset 无效")
	}
	return nil
}

// Preserve the original marker word and payload for projects without camera settings.
func (m *ModelSpec) writeCamera(put func(int)) {
	flags, yaw, pitch := 0, 0, 0
	if m.Hotspots {
		flags |= 1
	}
	if c := m.Camera; c != nil {
		flags |= 2
		yaw, pitch = int(math.Round(c.Yaw*100)), int(math.Round(c.Pitch*100))
	}
	if m.AutoReset != nil && m.AutoReset.Enabled {
		flags |= 4
	}
	if m.ResetOnHide {
		flags |= 8
	}
	put(flags)
	if flags <= 1 {
		return
	}
	put(yaw)
	put(pitch)
	if r := m.AutoReset; r != nil {
		put(r.Delay)
		put(r.Duration)
		put(slices.Index(cameraEase, r.Easing))
	} else {
		put(0)
		put(0)
		put(0)
	}
}
