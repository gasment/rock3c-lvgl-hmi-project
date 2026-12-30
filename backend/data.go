package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/scrypt"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

type object map[string]any

type account struct {
	Username string `json:"username"`
	Salt     string `json:"salt"`
	Hash     string `json:"hash"`
}

type settings struct {
	DeviceName    string `json:"device_name,omitempty"`
	DeviceID      string `json:"device_id,omitempty"`
	HAURL         string `json:"ha_url"`
	HAToken       string `json:"ha_token"`
	Backlight     string `json:"backlight"`
	NativeEnabled bool   `json:"native_enabled"`
	NativeKey     string `json:"native_key"`
}

type project struct {
	aliases        *widgetAliases
	swipeNodes     map[string]widgetTrigger
	lists          *matrixLists
	toast          *editor.ToastConfig
	Actions        map[string]widgetActions `json:"-"`
	EditorBindings []binding.Definition     `json:"editor_bindings,omitempty"`
	Scene          *scene.Program           `json:"native_scene,omitempty"`
	Styles         *csslv.Program           `json:"lvgl_styles,omitempty"`
	Revision       uint64                   `json:"revision"`
	Layout         json.RawMessage          `json:"layout"`
}

var pages = []string{"home", "control", "automation", "status", "settings"}

const transitionPage = "transition"

func layoutPageKeys(hasTransition bool) []string {
	if hasTransition {
		return append([]string{transitionPage}, pages...)
	}
	return pages
}

var nodeID = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
var displayKeyPattern = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")

func emptyProject() project {
	roots := map[string]object{}
	for _, page := range layoutPageKeys(true) {
		roots[page] = object{"containers": []any{}, "popups": []any{}}
	}
	layout, _ := json.Marshal(object{"version": 3, "css": "", "pages": roots})
	return project{Layout: layout}
}

func readJSON(file string, dst any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	return nil
}

func optionalJSON(file string, dst any) error {
	err := readJSON(file, dst)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func writeJSON(file string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(file, append(data, '\n'))
}

func writePrivate(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".hmi-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func token() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func passwordHash(password, salt string) (string, error) {
	key, err := hex.DecodeString(salt)
	if err != nil {
		return "", err
	}
	hash, err := scrypt.Key([]byte(password), key, 16384, 8, 1, 64)
	return hex.EncodeToString(hash), err
}

func validateLayout(raw json.RawMessage) error {
	if isEditor(raw) {
		_, e := editor.Decode(raw)
		return e
	}
	var doc struct {
		Version int
		CSS     *string
		Pages   map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Version != 3 || doc.CSS == nil {
		return errors.New("布局需要版本 3 及五个导航页")
	}
	_, hasTransition := doc.Pages[transitionPage]
	keys := layoutPageKeys(hasTransition)
	if len(doc.Pages) != len(keys) {
		return errors.New("布局只允许五个导航页和过渡叠层")
	}
	var walk func([]json.RawMessage, bool, bool, int, map[string]bool) error
	walk = func(nodes []json.RawMessage, popup, menu bool, depth int, used map[string]bool) error {
		if len(nodes) > 0 && depth > 16 {
			return errors.New("容器嵌套超过 16 层")
		}
		for _, raw := range nodes {
			var n struct {
				ID, Type string
				YAML     *string
				Children []json.RawMessage
			}
			if json.Unmarshal(raw, &n) != nil || n.YAML == nil || !nodeID.MatchString(n.ID) || used[n.ID] {
				return errors.New("容器格式无效或 ID 重复")
			}
			if popup && n.Type != "popup" || !popup && n.Type != "blank" && n.Type != "button" && n.Type != "keyboard" && n.Type != "menu" && n.Type != "input" && n.Type != "slider" && n.Type != "line-chart" {
				return errors.New("容器类型或层级无效")
			}
			if menu && n.Type != "button" {
				return errors.New("菜单的直接子容器须为 Button-Card")
			}
			used[n.ID] = true
			if err := walk(n.Children, false, n.Type == "menu", depth+1, used); err != nil {
				return err
			}
		}
		return nil
	}
	for _, key := range keys {
		var page struct {
			Containers, Popups []json.RawMessage
			Navigation         *struct{ YAML *string }
			YAML               *string
		}
		if json.Unmarshal(doc.Pages[key], &page) != nil || page.Containers == nil || page.Popups == nil {
			return errors.New("页面格式无效")
		}
		if nav := page.Navigation; nav != nil && (nav.YAML == nil || len(*nav.YAML) > 65536) {
			return errors.New("导航 YAML 需要不超过 64 KiB 的文本")
		}
		if page.YAML != nil && len(*page.YAML) > 65536 {
			return errors.New("页面根容器 YAML 需要不超过 64 KiB 的文本")
		}
		used := map[string]bool{}
		if err := walk(page.Containers, false, false, 1, used); err != nil {
			return err
		}
		if err := walk(page.Popups, true, false, 1, used); err != nil {
			return err
		}
	}
	return nil
}

const (
	levelEntity = "panel.screen_brightness"
	powerEntity = "panel.backlight"
)

type entity struct {
	State      any    `json:"state"`
	Attributes object `json:"attributes"`
}

type hardware struct {
	mu   sync.Mutex
	path string
}

func inventory() map[string][]string {
	patterns := map[string][]string{
		"backlight": {"/sys/class/backlight/*"}, "i2c": {"/dev/i2c-*"},
		"uart": {"/dev/serial/by-id/*", "/dev/ttyS*", "/dev/ttyUSB*", "/dev/ttyACM*"}, "audio": {"/dev/snd/pcm*"},
	}
	devices := map[string][]string{}
	for kind, group := range patterns {
		devices[kind] = []string{}
		for _, pattern := range group {
			paths, _ := filepath.Glob(pattern)
			devices[kind] = append(devices[kind], paths...)
		}
		sort.Strings(devices[kind])
	}
	return devices
}

func readInt(file string) (int, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}

func (h *hardware) setPath(path string) {
	h.mu.Lock()
	h.path = path
	h.mu.Unlock()
}

func (h *hardware) pathName() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.path
}

func (h *hardware) read() map[string]entity {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.readLocked()
}

func (h *hardware) readLocked() map[string]entity {
	current := map[string]entity{}
	if h.path == "" {
		return current
	}
	maximum, maxErr := readInt(filepath.Join(h.path, "max_brightness"))
	value, err := readInt(filepath.Join(h.path, "actual_brightness"))
	if errors.Is(err, os.ErrNotExist) {
		value, err = readInt(filepath.Join(h.path, "brightness"))
	}
	if maxErr == nil && err == nil && maximum > 0 {
		attrs := object{"unit_of_measurement": "%"}
		if fade, err := readInt(filepath.Join(h.path, "fade_ms")); err == nil {
			attrs["fade_ms"] = fade
		}
		current[levelEntity] = entity{strconv.Itoa(int(math.Round(100 * float64(value) / float64(maximum)))), attrs}
	}
	if power, powerErr := readInt(filepath.Join(h.path, "bl_power")); powerErr == nil {
		state := "off"
		attrs := object{}
		if power == 0 {
			state = "on"
		}
		if panelState, readErr := os.ReadFile(filepath.Join(h.path, "panel_state")); readErr == nil {
			mode := strings.TrimSpace(string(panelState))
			attrs["panel_state"] = mode
			if mode != "on" {
				state = "off"
			}
		} else if err == nil && value == 0 {
			state = "off"
		}
		current[powerEntity] = entity{state, attrs}
	}
	return current
}

func (h *hardware) command(binding, action string, data object) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.path == "" {
		return errors.New("本机外设不可用")
	}
	write := func(file, value string) error {
		if err := os.WriteFile(filepath.Join(h.path, file), []byte(value), 0); err != nil {
			return errors.New("无法写入外设，请检查系统权限及连接")
		}
		return nil
	}
	resume, resumeErr := readInt(filepath.Join(h.path, "resume_brightness"))
	managed := resumeErr == nil && resume > 0
	var file, value string
	wake := false
	switch binding {
	case levelEntity:
		if action != "set_value" && action != "number.set_value" {
			return errors.New("亮度操作无效")
		}
		level, ok := data["value"].(float64)
		if !ok || math.IsNaN(level) || level < 0 || level > 100 {
			return errors.New("亮度范围为 0–100")
		}
		max, err := readInt(filepath.Join(h.path, "max_brightness"))
		if err != nil || max <= 0 {
			return errors.New("背光不可用")
		}
		if requested, present := data["fade_ms"]; present {
			fade, ok := requested.(float64)
			if !ok || math.IsNaN(fade) || fade < 0 || fade > 60000 || fade != math.Trunc(fade) {
				return errors.New("渐变时长必须是 0–60000 毫秒的整数")
			}
			if _, err := readInt(filepath.Join(h.path, "fade_ms")); err != nil {
				return errors.New("当前背光设备不支持渐变时长")
			}
			if err := write("fade_ms", strconv.Itoa(int(fade))); err != nil {
				return err
			}
		}
		pwm := int(math.Round(float64(max) * level / 100))
		file, value = "brightness", strconv.Itoa(pwm)
		if managed && pwm > 0 {
			power, err := readInt(filepath.Join(h.path, "bl_power"))
			if err != nil {
				return errors.New("背光不可用")
			}
			wake = power != 0
		}
	case powerEntity:
		file = "bl_power"
		switch strings.TrimPrefix(action, "switch.") {
		case "turn_on":
			value = "0"
		case "turn_off":
			value = "4"
		case "toggle":
			power, err := readInt(filepath.Join(h.path, file))
			if err != nil {
				return errors.New("背光不可用")
			}
			value = "0"
			if power == 0 {
				value = "4"
				if managed {
					if brightness, err := readInt(filepath.Join(h.path, "brightness")); err == nil && brightness == 0 {
						value = "0"
					}
				}
			}
		default:
			return errors.New("背光操作无效")
		}
	default:
		return errors.New("该实体不支持此操作")
	}
	if managed && file == "bl_power" && value == "0" {
		brightness, err := readInt(filepath.Join(h.path, "brightness"))
		if err != nil {
			return errors.New("背光不可用")
		}
		if brightness == 0 {
			if err := write("brightness", strconv.Itoa(resume)); err != nil {
				return err
			}
		}
	}
	if err := write(file, value); err != nil {
		return err
	}
	if wake {
		return write("bl_power", "0")
	}
	return nil
}
