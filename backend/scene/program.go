package scene

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"slices"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/binding"
)

// Preserve the existing line-point budget independently of route capacity.
const MaxLinePoints = 18432

func validLinePoint(key string, options []int32) bool {
	count := 4
	if len(options) > 0 && options[0]>>16 != 0 {
		count = int(options[0] >> 16)
	}
	return validPointIndex(key, count)
}

func validPointIndex(key string, count int) bool {
	if !strings.HasPrefix(key, "point") {
		return false
	}
	index, axis, ok := strings.Cut(strings.TrimPrefix(key, "point"), "_")
	i, err := strconv.Atoi(index)
	return ok && (axis == "x" || axis == "y") && err == nil && i >= 0 && i < count && strconv.Itoa(i) == index
}

type Program struct {
	Stats       *Stats `json:"-"`
	matrixIndex map[string]map[string]int
	Resources   map[string]Asset      `json:"resources,omitempty"`
	Handles     map[string]int        `json:"-"`
	Models      map[string]*ModelSpec `json:"-"`
	Views       map[string]int        `json:"-"`
	Page        string                `json:"page"`
	Blob        []byte                `json:"blob"`
	IDs         []uint32              `json:"ids"`
}
type widget struct {
	Node
	kind                        string
	parent, view, link, channel int
}

// NativeWidget excludes the dedicated benchmark view and its channels.
func NativeWidget(name string) bool {
	switch name {
	case "box", "button", "image", "label", "line", "bar", "arc", "slider", "switch", "checkbox", "input", "keyboard", "spinner", "led", "chart", "roller", "dropdown", "buttonmatrix", "pinpad", "softkeyboard", "model_3d":
		return true
	}
	return false
}

func AcceptsChildren(name string) bool { return name == "box" || name == "button" }

// FieldChoices uses the same wire order as the long_modes table in scene.c.
func FieldChoices(name, key string) []string {
	if name == "label" && key == "long_mode" {
		return []string{"wrap", "dots", "scroll", "scroll_circular", "clip"}
	}
	return nil
}

// FieldType is shared by the editor and the scene protocol validator.
func FieldType(name, key string) string {
	switch key {
	case "selected_button", "checked_button":
		if name == "buttonmatrix" {
			return "string"
		}
	case "long_mode":
		if name == "label" {
			return "int"
		}
	case "text":
		if slices.Contains([]string{"label", "button", "input", "checkbox"}, name) {
			return "string"
		}
	case "value":
		if slices.Contains([]string{"digits", "ring", "gauge", "bar", "arc", "slider", "chart", "led"}, name) {
			return "int"
		}
	case "checked", "disabled":
		return "bool"
	}
	return ""
}

// ItemFieldType is deliberately separate from FieldType: these properties are
// only valid when Anchor.Item names a local button matrix key.
func ItemFieldType(name, key string) string {
	if name != "buttonmatrix" {
		return ""
	}
	if validPointIndex(key, MaxLinePoints) {
		return "int"
	}
	if matrixtext.IsText(key) {
		return "string"
	}
	switch key {
	case "bg_resource", "icon_checked", "icon_pressed", "icon_disabled":
		return "string"
	case "animation_enabled", "animation_playing":
		return "bool"
	case "animation_speed", "animation_start_frame", "animation_loop", "animation_hidden_behavior":
		return "int"
	case "width":
		return "int"
	case "hidden", "disabled", "checkable", "checked":
		return "bool"
	}
	return ""
}

func kind(n Node) string {
	if k := n.Attrs["data-widget"]; k != "" {
		return k
	}
	switch n.Tag {
	case "button":
		return "button"
	case "span", "p", "h1", "h2", "h3", "label", "output":
		return "label"
	case "meter", "progress":
		return "bar"
	case "input":
		switch n.Attrs["type"] {
		case "range":
			return "slider"
		case "checkbox":
			return "switch"
		default:
			return "input"
		}
	}
	if n.Text != "" {
		return "label"
	}
	switch n.Type {
	case "button", "slider", "input", "keyboard":
		return n.Type
	case "menu":
		return "box"
	case "line-chart":
		return "chart"
	}
	return "box"
}
func number(s string) int {
	n, e := strconv.Atoi(s)
	if e != nil {
		return -1
	}
	return n
}
func Compile(src json.RawMessage, doc binding.Document) (*Program, error) {
	return CompileInteractive(src, doc, nil)
}

// The high count bit adds two words after each ordinary node. Old blobs
// stay byte-identical. Only event masks and hold times go to the renderer.
type Interaction struct {
	Mask, HoldMS int
	Buttons      []ButtonInteraction `json:"Buttons,omitempty"`
}

func CompileInteractive(src json.RawMessage, doc binding.Document, actions map[string]Interaction) (*Program, error) {
	return CompileResources(src, doc, actions, nil)
}

type Asset struct {
	Model      *ModelAsset `json:"model,omitempty"`
	Vector     bool        `json:"vector,omitempty"`
	Frames     int         `json:"frames,omitempty"`
	Layers     int         `json:"layers,omitempty"`
	AlphaBytes int         `json:"alpha_bytes,omitempty"`
	Width      int         `json:"width,omitempty"`
	Height     int         `json:"height,omitempty"`
	Movie      int64       `json:"movie,omitempty"`
	Hash       string      `json:"hash"`
	Kind       string      `json:"kind"`
	Fallback   []string    `json:"fallback,omitempty"`
}

func CompileResources(src json.RawMessage, doc binding.Document, actions map[string]Interaction, assets map[string]Asset) (*Program, error) {
	var l Layout
	if e := json.Unmarshal(src, &l); e != nil {
		return nil, e
	}
	return compileLayout(l, doc, actions, assets)
}

func compileLayout(l Layout, doc binding.Document, actions map[string]Interaction, assets map[string]Asset) (*Program, error) {
	if l.ScenePage == "" {
		return nil, nil
	}
	page, ok := l.Pages[l.ScenePage]
	if !ok {
		return nil, fmt.Errorf("scene_page 不存在")
	}
	stats := &Stats{Widgets: make(map[string]RouteCounts)}
	p := &Program{Page: l.ScenePage, Stats: stats}
	nodes := []widget{{}}
	matrixInfos := []*buttonMatrixData{nil}
	ids := map[string]int{}
	var views, buttons [3]int
	count := 0
	hasMatrix := false
	var walk func([]Node, int, int) error
	walk = func(list []Node, parent, view int) error {
		for _, n := range list {
			w := widget{Node: n, kind: kind(n), parent: parent, view: view}
			if m := n.Popup; m != nil && (parent != 0 || w.kind != "box" || l.Version != 4 || len(n.Options) != 27 || n.Options[0]&1 == 0 || actions[n.ID].Mask&12 != 8 || m.Color > 0xffffff || m.Blur > 256) {
				return fmt.Errorf("%s: 无效全局弹窗", n.ID)
			}
			if n.Model3D != nil || w.kind == "model_3d" {
				if w.kind != "model_3d" || n.Model3D == nil || l.Version != 4 || len(n.Options) != 27 || n.Text != "" || view != 0 {
					return fmt.Errorf("%s 三维模型参数无效", n.ID)
				}
				// The viewport has no intrinsic dimensions. Check the effective
				// flags after merging base geometry and CSS overrides.
				if n.Options[0]&6 != 0 {
					return fmt.Errorf("%s 三维模型宽高不支持 auto，请使用明确尺寸或百分比", n.ID)
				}
				if err := n.Model3D.validate(assets); err != nil {
					return fmt.Errorf("%s: %w", n.ID, err)
				}
				if id := n.Model3D.Src; id != "none" {
					if p.Models == nil {
						p.Models = make(map[string]*ModelSpec)
					}
					p.Models[n.ID] = n.Model3D
					stats.modelInstances++
					stats.modelBytes += assets[id].Model.Bytes
					stats.modelVertices += assets[id].Model.Vertices
				}
			}
			if n.Roller != nil || w.kind == "roller" || w.kind == "dropdown" {
				if (w.kind != "roller" && w.kind != "dropdown") || !n.Roller.valid() || (w.kind == "dropdown") != (n.Roller.Dropdown != nil) || l.Version != 4 || len(n.Options) != 27 || n.Text != "" || view != 0 {
					return fmt.Errorf("%s 选项控件参数无效", n.ID)
				}
			}
			if s := n.Slider; s != nil {
				if l.Version != 4 || len(n.Options) != 27 || !s.valid(w.kind) || view != 0 {
					return fmt.Errorf("%s 滑条参数无效", n.ID)
				}
				version := int32(2)
				if s.Orientation == Circular {
					version = 5
				} else if s.extended() {
					version = 4
				} else if s.Inside {
					version = 3
				}
				n.Options[0] = n.Options[0]&0xffff | version<<16
			} else if (w.kind == "slider" || w.kind == "bar") && len(n.Options) > 0 && n.Options[0]>>16 != 0 {
				return fmt.Errorf("%s 滑条协议无效", n.ID)
			}
			if n.Input != nil {
				if l.Version != 4 || !slices.Contains([]string{"input", "pinpad", "softkeyboard"}, w.kind) || len(n.Input.Hint) > 1024 || strings.ContainsRune(n.Input.Hint, 0) || len(n.Options) != 27 {
					return fmt.Errorf("%s 输入参数无效", n.ID)
				}
				n.Options[0] |= 1 << 14
			} else if w.kind == "pinpad" || w.kind == "softkeyboard" || len(n.Options) > 0 && n.Options[0]&(1<<14) != 0 {
				return fmt.Errorf("%s 输入协议无效", n.ID)
			}
			var matrixInfo *buttonMatrixData
			if n.ButtonMatrix != nil {
				if l.Version != 4 || w.kind != "buttonmatrix" {
					return fmt.Errorf("%s 的 buttonmatrix 扩展无效", n.ID)
				}
				var e error
				matrixInfo, e = parseButtonMatrix(n.ButtonMatrix)
				if e != nil {
					return fmt.Errorf("%s: %w", n.ID, e)
				}
				stats.matrixKeys += len(matrixInfo.keys)
				stats.matrixText += matrixInfo.textBytes
				if err := stats.Check(); err != nil {
					return err
				}
				if !hasMatrix {
					p.matrixIndex = make(map[string]map[string]int)
				}
				p.matrixIndex[n.ID] = matrixInfo.index
				hasMatrix = true
			} else if w.kind == "buttonmatrix" {
				return fmt.Errorf("%s 缺少 buttonmatrix 扩展", n.ID)
			}
			if w.kind == "buttonmatrix" && (l.Version != 4 || n.Text != "") {
				return fmt.Errorf("%s 的 buttonmatrix 布局无效", n.ID)
			}
			// Reserve the three system objects separately from the user scene budget.
			stats.Nodes++
			if l.Version == 4 && n.Attrs["data-toast"] != "" {
				stats.Reserved = min(3, stats.Reserved+1)
			}
			if err := stats.Check(); err != nil {
				return err
			}
			if len(n.Text) > 4096 {
				return fmt.Errorf("%s 文本字节数超限 %d / 4096", n.ID, len(n.Text))
			}
			if ids[n.ID] != 0 || n.ID == "" {
				return fmt.Errorf("对象编号为空或重复 %s", n.ID)
			}
			switch w.kind {
			case "view":
				w.view = number(n.Attrs["data-view"])
				if parent != 0 || w.view < 1 || w.view > 2 || views[w.view] != 0 {
					return fmt.Errorf("缓存视图需为顶层且编号为 1 或 2")
				}
				views[w.view] = len(nodes)
			case "digits", "ring", "gauge":
				count++
				if nodes[parent].kind != "view" || count > 96 {
					return fmt.Errorf("加速读数须位于缓存视图下且最多 96 个")
				}
			default:
				if !NativeWidget(w.kind) {
					return fmt.Errorf("%s 未支持的控件 %s", n.ID, w.kind)
				}
			}
			if w.view != 0 && !slices.Contains([]string{"box", "view", "label", "digits", "ring", "gauge"}, w.kind) {
				return fmt.Errorf("静态缓存不允许交互控件 %s", n.ID)
			}
			if w.kind == "button" && n.Attrs["data-show"] != "" {
				w.link = number(n.Attrs["data-show"])
				if w.link < 1 || w.link > 2 || buttons[w.link] != 0 || parent != 0 {
					return fmt.Errorf("data-show 无效")
				}
				buttons[w.link] = len(nodes)
			}
			if len(n.Children) > 0 && w.kind != "view" && !AcceptsChildren(w.kind) {
				if matrixInfo == nil || !matrixInfo.dynamic || matrixInfo.visibleRows == 0 || len(n.Children) != 1 ||
					n.Children[0].Attrs["data-internal-label"] != "empty" || kind(n.Children[0]) != "label" {
					return fmt.Errorf("控件 %s 不能包含子节点", n.ID)
				}
			}
			ids[n.ID] = len(nodes)
			nodes = append(nodes, w)
			matrixInfos = append(matrixInfos, matrixInfo)
			if e := walk(n.Children, len(nodes)-1, w.view); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(append(page.Containers, page.Popups...), 0, 0); e != nil {
		return nil, e
	}
	if (len(nodes) == 1 && l.Version != 4) || (views[1] == 0) != (views[2] == 0) {
		return nil, fmt.Errorf("场景为空或缓存视图未成对")
	}
	if views[1] != 0 && (buttons[1] == 0 || buttons[2] == 0) {
		return nil, fmt.Errorf("缓存视图需要两个顶层 data-show 切换按钮")
	}
	channels := map[string]int{}
	for i, w := range nodes {
		if w.kind == "digits" || w.kind == "ring" || w.kind == "gauge" {
			key := w.Attrs["data-source"]
			if key == "" {
				key = w.ID
			}
			if channels[key] == 0 {
				channels[key] = len(channels) + 1
			}
			if len(channels) > 64 || ids[key] == 0 || !slices.Contains([]string{"digits", "ring", "gauge"}, nodes[ids[key]].kind) {
				return nil, fmt.Errorf("无效加速通道 %s", key)
			}
			nodes[i].channel = channels[key]
		}
		if w.link != 0 && views[w.link] == 0 {
			return nil, fmt.Errorf("缺少切换目标")
		}
		if w.kind == "keyboard" {
			j := ids[w.Attrs["data-input"]]
			if j == 0 || nodes[j].kind != "input" {
				return nil, fmt.Errorf("keyboard 缺少 data-input")
			}
			nodes[i].link = j
		}
	}
	var buf bytes.Buffer
	put := func(v int) { binary.Write(&buf, binary.LittleEndian, uint32(v)) }
	str := func(s string) { put(len(s)); buf.WriteString(s) }
	if l.Version == 4 {
		if hasMatrix {
			put(0x344e4353)
		} else {
			put(0x334e4353)
		}
	} else {
		put(0x314e4353)
	}
	p.Handles = ids
	p.Views = map[string]int{}
	for i, index := range views {
		if index != 0 {
			p.Views[nodes[index].ID] = i
		}
	}
	countWord := len(nodes) - 1
	p.Resources = assets
	if len(assets) > 0 {
		countWord |= 1 << 30
	}
	buttonActions := make([]map[string]ButtonInteraction, len(nodes))
	// Local gesture policy shares the interaction word, without adding an
	// action handler or making an otherwise passive object clickable.
	interactions := len(actions) > 0
	if !interactions {
		for _, w := range nodes {
			if w.Attrs["data-gesture"] != "" {
				interactions = true
				break
			}
		}
	}
	if interactions {
		countWord |= 1 << 31
		for id, a := range actions {
			i := ids[id]
			if i == 0 || nodes[i].view != 0 || a.Mask < 0 || a.Mask > 15 || a.HoldMS <= 0 {
				return nil, fmt.Errorf("无效交互节点 %s", id)
			}
			if m := nodes[i].Model3D; m != nil {
				if err := m.validateActions(a); err != nil {
					return nil, fmt.Errorf("%s: %w", id, err)
				}
			} else if nodes[i].kind == "buttonmatrix" {
				if a.Mask&3 != 0 {
					return nil, fmt.Errorf("buttonmatrix 节点 %s 不能有节点级点击或长按掩码", id)
				}
				valid, e := validateMatrixAction(matrixInfos[i], a)
				if e != nil {
					return nil, fmt.Errorf("%s: %w", id, e)
				}
				buttonActions[i] = valid
			} else {
				if len(a.Buttons) != 0 {
					return nil, fmt.Errorf("%s 不支持按键级交互", id)
				}
				if a.Mask == 0 {
					return nil, fmt.Errorf("无效交互节点 %s", id)
				}
			}
		}
	}
	put(countWord)
	if len(assets) > 0 {
		keys := make([]string, 0, len(assets))
		for id := range assets {
			keys = append(keys, id)
		}
		slices.Sort(keys)
		put(len(keys))
		for _, id := range keys {
			a := assets[id]
			str(id)
			str(a.Hash)
			if a.Vector {
				str("svg")
				meta := fmt.Sprintf("%d,%d,%d,%d", a.Width, a.Height, a.Frames, a.Layers)
				if a.AlphaBytes != 0 {
					meta += fmt.Sprintf(",%d", a.AlphaBytes)
				}
				str(meta)
			} else if a.Movie > 0 {
				str("movie")
				str(fmt.Sprintf("%d,%d,%d", a.Movie, a.Width, a.Height))
			} else if a.Kind == "image" {
				str("image")
				str(fmt.Sprintf("%d,%d", a.Width, a.Height))
			} else {
				str(a.Kind)
				str(strings.Join(a.Fallback, ","))
			}
		}
	}
	// The two route counts follow the objects and are part of the fixed overhead.
	stats.header = buf.Len() + 8
	stats.matrix, stats.interactions = hasMatrix, interactions
	// Resolve the two cascaded CSS axes together, before creating objects.
	// SCN3 options[0] bits 7..9 and 10..12 are zero for legacy layouts.
	for _, d := range doc.Bindings {
		a := d.Target
		if a.Page != p.Page || a.Property != "overflow_x" && a.Property != "overflow_y" {
			continue
		}
		w := &nodes[ids[a.Widget]]
		mode, err := strconv.Atoi(fmt.Sprint(d.Value))
		if l.Version != 4 || w.kind != "box" || len(w.Options) != 27 || d.Mode != "static" || d.Type != "int" ||
			a.Part != "" && a.Part != "main" || a.State != "" && a.State != "default" || err != nil || mode < 0 || mode > 4 {
			return nil, fmt.Errorf("%s.%s 仅支持空白容器静态溢出模式", a.Widget, a.Property)
		}
		shift := 7
		if a.Property == "overflow_y" {
			shift = 10
		}
		w.Options[0] = w.Options[0]&^(7<<shift) | int32(mode)<<shift
	}
	for nodeIndex := 1; nodeIndex < len(nodes); nodeIndex++ {
		w := nodes[nodeIndex]
		put(w.parent)
		put(w.view)
		put(w.link)
		put(w.channel)
		str(w.kind)
		str(w.Text)
		if l.Version == 4 {
			if len(w.Options) != 27 {
				return nil, fmt.Errorf("缺少原生布局参数")
			}
			if shape := w.Options[0] >> 16; w.kind == "chart" && shape != 0 && (shape&255 < 1 || shape&255 > 128 || shape>>8 < 1 || shape>>8 > 16) {
				return nil, fmt.Errorf("%s 折线图尺寸无效", w.ID)
			}
			if count := w.Options[0] >> 16; w.kind == "line" && count != 0 && (count < 2 || count > MaxLinePoints) {
				return nil, fmt.Errorf("%s 折线点数超限", w.ID)
			}
			if slots := uint32(w.Options[0]) >> 16; w.kind == "box" && (slots&255 > 64 || slots>>8 > 64) {
				return nil, fmt.Errorf("%s Flex 预设行列数超限", w.ID)
			}
			x, y := w.Options[0]>>7&7, w.Options[0]>>10&7
			if x == 4 && y == 1 || y == 4 && x == 1 {
				return nil, fmt.Errorf("%s: LVGL 不支持 visible 与 clip 分轴组合，请改用 hidden 或 auto", w.ID)
			}
			if x == 4 && y != 4 {
				x = 2
			}
			if y == 4 && x != 4 {
				y = 2
			}
			w.Options[0] = w.Options[0]&^(63<<7) | x<<7 | y<<10
			for _, v := range w.Options {
				put(int(v))
			}
		}
		if interactions {
			a := actions[w.ID]
			switch w.Attrs["data-gesture"] {
			case "block":
				a.Mask |= 32
			case "allow":
				a.Mask |= 64
			}
			// Extended popup roots alone carry two additional words.
			if w.Popup != nil {
				a.Mask |= 16
			}
			put(a.Mask)
			put(a.HoldMS)
			if m := w.Popup; m != nil {
				put(int(m.Color) | int(m.Opacity)<<24)
				flags := int(m.Blur)
				if m.Close {
					flags |= 1 << 9
				}
				put(flags)
			}
		}
		if w.Model3D != nil {
			w.Model3D.write(put, str, actions[w.ID])
		}
		if w.Roller != nil {
			w.Roller.write(put)
		}
		if w.Slider != nil {
			w.Slider.write(put, str)
		}
		if s := w.Input; s != nil {
			put(int(s.Flags))
			put(s.Limit)
			str(s.Hint)
			put(s.RepeatDelay)
			put(s.RepeatInterval)
		}
		if hasMatrix {
			writeNodeExtension(&buf, matrixInfos[nodeIndex], buttonActions[nodeIndex])
		}
	}
	var fixed, dynamic []binding.Definition
	geometry := make([][4]int, len(nodes))
	for _, d := range doc.Bindings {
		a := d.Target
		if a.Page != p.Page {
			continue
		}
		i := ids[a.Widget]
		w := nodes[i]
		key := a.Property
		if key == "anim_bg" || key == "anim_image" {
			cssKey := "animation"
			if key == "anim_image" {
				cssKey = "image-animation"
			}
			value := d.Value
			if d.Mode != "static" {
				// Only the CSS parser may produce packed animation values.
				if (d.Mode != "css" && d.Mode != "template") || d.Style == nil || d.Style.Key != cssKey || d.Path != key {
					return nil, fmt.Errorf("%s 无效的 %s 绑定", w.ID, cssKey)
				}
				value = d.Fallback
			}
			n, err := strconv.ParseInt(fmt.Sprint(value), 10, 32)
			if err != nil || d.Type != "int" || n != 0 && (n>>19 < 1 || n>>19 > 3 || n&65535 < 100 || n&65535 > 60000 || (n>>16)&7 > 4) {
				return nil, fmt.Errorf("%s 无效的 %s 描述", w.ID, cssKey)
			}
		}
		if strings.HasPrefix(key, "tr_") {
			n, err := strconv.ParseInt(fmt.Sprint(d.Value), 10, 32)
			if err != nil || n < 0 || n&65535 > 60000 || (n>>16)&7 > 4 || d.Mode != "static" || d.Type != "int" || a.State != "" && a.State != "default" || !slices.Contains([]string{"tr_bg", "tr_text", "tr_border", "tr_outline", "tr_image", "tr_tint", "tr_opacity", "tr_stroke", "tr_left", "tr_top", "tr_transform", "tr_width", "tr_height"}, key) {
				return nil, fmt.Errorf("%s 无效的 transition 描述", w.ID)
			}
		}
		if (key == "tr_width" || key == "tr_height") && (a.Part != "" && a.Part != "main" || a.Item != "") {
			return nil, fmt.Errorf("%s 尺寸过渡仅支持控件本体，请在外层样式配置 width / height 过渡", w.ID)
		}
		if key == "overflow_x" || key == "overflow_y" {
			continue // encoded in the node above
		}
		if a.Part == "container" || a.Part == "image" || a.Part == "line" || matrixtext.IsText(a.Part) {
			info := matrixInfos[i]
			if info == nil || w.kind != "buttonmatrix" || ((a.Part == "line" || matrixtext.Index(a.Part) > 0) && info.layout == nil) || !slices.Contains([]string{"default", "pressed", "checked", "disabled", "focused", "focus_key", "edited", "checked_pressed", "checked_disabled"}, a.State) {
				return nil, fmt.Errorf("无效矩阵部件锚点 %+v", a)
			}
			if _, ok := info.index[a.Item]; a.Item != "" && !ok {
				return nil, fmt.Errorf("未知按键 %s", a.Item)
			}
			want := "int"
			value := d.Value
			if d.Mode != "static" {
				value = d.Fallback
			}
			if a.Item != "" {
				target := info.keys[info.index[a.Item]]
				if a.Part == "image" && target.Image == nil || a.Part == "line" && target.Line == nil {
					return nil, fmt.Errorf("按键 %s 没有 %s", a.Item, a.Part)
				}
			}
			// Decorations are shared across all virtual parts. Placement and
			// intrinsic content properties remain specific to the part.
			text := matrixtext.IsText(a.Part)
			allowed := true
			switch key {
			case "anim_bg", "tr_bg", "tr_border", "tr_opacity", "opa_layered":
			case "tr_text":
				allowed = text
			case "tr_image", "tr_tint":
				allowed = a.Part == "image"
			case "tr_stroke":
				allowed = a.Part == "line"
			case "bg_grad_dir", "bg_main_opa", "bg_grad_opa", "bg_main_stop", "bg_grad_stop", "bg_grad_angle":
			case "bg_grad_color", "bg_color", "border_color", "shadow_color":
				want = "color"
			case "bg_opa", "border_opa", "border_width", "radius", "shadow_opa", "shadow_width", "shadow_offset_x", "shadow_offset_y", "shadow_spread", "pad_top", "pad_right", "pad_bottom", "pad_left":
			case "width", "height", "min_width", "max_width", "min_height", "max_height", "x", "y", "offset_right", "offset_bottom", "margin_top", "margin_left", "margin_right", "margin_bottom", "grid_cell_x_align", "grid_cell_y_align":
				allowed = a.Part != "container"
			case "image_tint", "anim_image":
				allowed = a.Part == "image"
			case "line_color":
				allowed, want = a.Part == "line", "color"
			case "line_opa", "line_width", "line_rounded":
				allowed = a.Part == "line"
			case "font_resource":
				allowed, want = text, "string"
				if (d.Style == nil || value != nil) && assets[fmt.Sprint(value)].Kind != "font" {
					return nil, fmt.Errorf("%s.%s 字体 %v 未注册", w.ID, a.Part, value)
				}
			case "text_color":
				allowed, want = text, "color"
			case "font_size":
				allowed = text
				if size := number(fmt.Sprint(value)); (d.Style == nil || value != nil) && (size < 1 || size > 256) {
					return nil, fmt.Errorf("字号须为 1 至 256 像素")
				}
			case "font_weight", "text_opa", "text_letter_space", "text_align", "text_decor", "white_space", "text_overflow", "overflow_wrap":
				allowed = text
			default:
				allowed = false
			}
			if !allowed {
				return nil, fmt.Errorf("%s.%s.%s 不支持 %s", w.ID, a.Part, a.State, key)
			}
			if d.Type != want {
				return nil, fmt.Errorf("%s 类型错误", key)
			}
			if d.Mode == "static" {
				fixed = append(fixed, d)
			} else {
				dynamic = append(dynamic, d)
			}
			continue
		}
		if a.Part != "" && a.Part != "main" {
			parts := map[string][]string{
				"indicator": {"dropdown", "checkbox", "switch", "slider", "bar", "arc", "spinner", "pinpad"},
				"knob":      {"slider", "switch", "arc"}, "scrollbar": {"dropdown", "box", "buttonmatrix", "input", "label"},
				"cursor": {"input", "chart"}, "items": {"buttonmatrix", "chart", "keyboard", "pinpad", "softkeyboard"},
				"placeholder": {"input"}, "bubble": {"slider"}, "selected": {"roller", "dropdown"}, "list": {"dropdown"},
			}
			if a.Part == "bubble" && w.Slider == nil || !slices.Contains(parts[a.Part], w.kind) || slices.Contains([]string{"visible", "hidden", "ignore_layout", "text", "value", "checked", "disabled", "grid_column_dsc_array", "grid_row_dsc_array"}, key) {
				return nil, fmt.Errorf("无效部件锚点 %+v", a)
			}
		}
		if i == 0 || !slices.Contains([]string{"", "default", "checked", "pressed", "disabled", "focused", "hovered", "focus_key", "edited", "checked_pressed", "checked_disabled"}, a.State) {
			return nil, fmt.Errorf("无效控件锚点 %+v", a)
		}
		static := d.Mode == "static" && !strings.HasPrefix(fmt.Sprint(d.Value), "var(")
		if a.State != "" && a.State != "default" && (w.channel > 0 || slices.Contains([]string{"hidden", "ignore_layout", "text", "value", "checked", "disabled", "selected_button", "checked_button", "grid_column_dsc_array", "grid_row_dsc_array"}, key)) {
			return nil, fmt.Errorf("%s.%s 不支持状态选择器", w.ID, key)
		}
		if a.Item != "" {
			if l.Version != 4 || !hasMatrix || w.kind != "buttonmatrix" {
				return nil, fmt.Errorf("%s.%s 需要按钮矩阵按键地址", w.ID, key)
			}
			if a.Part != "" && a.Part != "main" || a.State != "" && a.State != "default" {
				return nil, fmt.Errorf("%s.%s 按键地址不支持部件或状态选择器", w.ID, key)
			}
			info := matrixInfos[i]
			if info == nil {
				return nil, fmt.Errorf("%s.%s 缺少按键表", w.ID, key)
			}
			if _, ok := info.index[a.Item]; !ok {
				return nil, fmt.Errorf("%s.%s 引用了不存在的按键 %q", w.ID, key, a.Item)
			}
			want := ItemFieldType(w.kind, key)
			if want == "" || d.Type != want {
				return nil, fmt.Errorf("%s.%s 不支持按键属性", w.ID, key)
			}
			if strings.HasPrefix(key, "point") {
				line := info.keys[info.index[a.Item]].Line
				if line == nil || !validPointIndex(key, line.Count) {
					return nil, fmt.Errorf("%s.%s 折线坐标越界 %s", w.ID, a.Item, key)
				}
				if static {
					fixed = append(fixed, d)
				} else {
					dynamic = append(dynamic, d)
				}
				continue
			}
			bit := map[string]uint32{"width": ButtonMatrixControlledWidth, "hidden": ButtonMatrixControlledHidden, "disabled": ButtonMatrixControlledDisabled, "checkable": ButtonMatrixControlledCheckable, "checked": ButtonMatrixControlledChecked}[key]
			if slot := matrixtext.Index(key); slot >= 0 {
				bit = MatrixTextControls[slot]
			}
			if bit == 0 {
				if info.keys[info.index[a.Item]].Image == nil {
					return nil, fmt.Errorf("%s.%s 缺少图像", w.ID, a.Item)
				}
				if want == "string" && static && d.Value != "none" && assets[fmt.Sprint(d.Value)].Kind != "image" {
					return nil, fmt.Errorf("%s.%s 的图像 ID %v 未注册", w.ID, a.Item, d.Value)
				}
				if static {
					fixed = append(fixed, d)
				} else {
					dynamic = append(dynamic, d)
				}
				continue
			}
			if info.keys[info.index[a.Item]].Controlled&bit == 0 || (key == "checked" && info.oneChecked) {
				return nil, fmt.Errorf("%s.%s.%s 未开放逐键绑定", w.ID, a.Item, key)
			}
			if d.Mode == "static" {
				return nil, fmt.Errorf("%s.%s 按键初值必须写入场景扩展", w.ID, key)
			}
			dynamic = append(dynamic, d)
			continue
		}
		if static && key == "font_size" {
			size := number(fmt.Sprint(d.Value))
			if size < 1 || size > 256 {
				return nil, fmt.Errorf("字号须为 1 至 256 像素")
			}
		}
		if w.channel > 0 || w.kind == "view" || w.kind == "button" && w.link != 0 {
			if idx := slices.Index([]string{"x", "y", "width", "height"}, strings.TrimSuffix(key, "_pct")); idx >= 0 {
				if !static || strings.HasSuffix(key, "_pct") || a.State != "" && a.State != "default" {
					return nil, fmt.Errorf("%s 缓存几何需要固定像素", w.ID)
				}
				geometry[i][idx] = number(fmt.Sprint(d.Value))
			}
			if w.channel > 0 && key == "text_opa" && fmt.Sprint(d.Value) != "255" {
				return nil, fmt.Errorf("%s 读数颜色须为不透明 RGB", w.ID)
			}
		}
		if w.view > 0 && !static && key != "value" {
			return nil, fmt.Errorf("%s 绑定不能指向静态缓存", w.ID)
		}
		if w.channel > 0 && !slices.Contains([]string{"value", "x", "y", "width", "height", "text_color", "text_opa", "ignore_layout"}, key) {
			return nil, fmt.Errorf("加速层不支持 %s", key)
		}
		want := "int"
		switch key {
		case "tr_width", "tr_height":
		case "tr_left", "tr_top", "tr_transform":
			if a.Part != "" && a.Part != "main" {
				return nil, fmt.Errorf("%s 位移过渡仅支持控件本体", w.ID)
			}
		case "anim_bg", "tr_text", "tr_border", "tr_outline", "tr_opacity", "tr_bg", "tr_stroke":
		case "tr_image", "tr_tint":
			if (key == "tr_tint" && w.kind != "image") || a.Part != "" && a.Part != "main" {
				return nil, fmt.Errorf("%s 过渡需要图像部件", key)
			}
		case "image_tint", "anim_image":
			if w.kind != "image" || a.Part != "" && a.Part != "main" {
				return nil, fmt.Errorf("%s 的 image-color 和 image-animation 仅支持图像控件或按键的 image 部件", w.ID)
			}
		case "anim_duration", "sync_timeout":
			n := number(fmt.Sprint(d.Value))
			if w.kind != "switch" || !static || a.Part != "" || a.State != "" || n < 0 || n > 600000 || key == "sync_timeout" && n == 0 || key == "anim_duration" && n > 10000 {
				return nil, fmt.Errorf("%s 无效开关参数 %s", w.ID, key)
			}
		case "animation_playing", "animation_enabled":
			want = "bool"
		case "animation_speed", "animation_loop", "animation_start_frame", "animation_hidden_behavior":
			want = "int"
		case "bg_resource", "font_resource", "image_fit", "image_position":
			if w.view != 0 || a.State != "" && a.State != "default" {
				return nil, fmt.Errorf("%s 资源只支持默认态", w.ID)
			}
			if key == "image_fit" || key == "image_position" {
				if a.Part != "" && a.Part != "main" {
					return nil, fmt.Errorf("%s 的 %s 只支持主部件", w.ID, key)
				}
				break
			}
			if a.Part != "" && a.Part != "main" && !(w.Roller.fontPart(a.Part) && key == "font_resource") && !(a.Part == "bubble" && key == "font_resource" && (a.State == "" || a.State == "default")) && (w.kind != "buttonmatrix" || a.Part != "items") {
				return nil, fmt.Errorf("%s 的 %s 只支持主部件或按钮矩阵 items", w.ID, key)
			}
			want = "string"
			kind := "image"
			if key == "font_resource" {
				kind = "font"
			}
			v := d.Fallback
			if static {
				v = d.Value
			}
			if v != nil && !(kind == "image" && v == "none") && assets[fmt.Sprint(v)].Kind != kind {
				return nil, fmt.Errorf("%s 的 %s 资源 ID %v 未注册或类型错误", w.ID, kind, v)
			}
		case "font_weight":
			if w.view != 0 || a.State != "" && a.State != "default" || a.Part != "" && a.Part != "main" && !w.Roller.fontPart(a.Part) {
				return nil, fmt.Errorf("%s 的 font-weight 只支持主部件默认态", w.ID)
			}
		case "white_space", "text_overflow", "overflow_wrap":
			if w.kind != "label" || (a.Part != "" && a.Part != "main") {
				return nil, fmt.Errorf("%s 的长文本样式须应用到文本部件", w.ID)
			}
		case "long_mode":
			choices := FieldChoices(w.kind, key)
			idx := number(fmt.Sprint(d.Value))
			if !static || a.Part != "" || a.State != "" && a.State != "default" || idx < 0 || idx >= len(choices) {
				return nil, fmt.Errorf("%s 的 long_mode 无效", w.ID)
			}
		case "selected_button", "checked_button":
			if w.kind != "buttonmatrix" || a.Part != "" && a.Part != "main" || a.State != "" && a.State != "default" {
				return nil, fmt.Errorf("%s 不支持 %s", w.ID, key)
			}
			if key == "checked_button" && (!matrixInfos[i].oneChecked || !static != matrixInfos[i].checkedButtonControlled) {
				return nil, fmt.Errorf("%s 单选绑定与受控位不一致", w.ID)
			}
			want = "string"
		case "text", "value", "checked", "disabled":
			if w.kind == "buttonmatrix" && key == "checked" {
				return nil, fmt.Errorf("%s 不支持 %s", w.ID, key)
			}
			want = FieldType(w.kind, key)
			if want == "" || key == "value" && w.channel != channels[w.ID] {
				return nil, fmt.Errorf("%s 不支持 %s", w.ID, key)
			}
		case "input_hint":
			if w.kind != "input" || w.Input == nil || a.Part != "" || a.State != "" {
				return nil, fmt.Errorf("%s 不支持 input_hint", w.ID)
			}
			want = "string"
		case "show_scrollbar":
			if l.Version != 4 || (w.kind != "box" && w.kind != "buttonmatrix" && w.kind != "dropdown") || a.Part != "" || a.State != "" {
				return nil, fmt.Errorf("%s 不支持滚动条开关", w.ID)
			}
			want = "bool"
		case "visible":
			if l.Version != 4 {
				return nil, fmt.Errorf("visible 需要 v4")
			}
			want = "bool"
			static = false

		case "hidden", "ignore_layout":
			if d.Type == "bool" {
				want = "bool"
			}
		case "grid_column_dsc_array", "grid_row_dsc_array":
			if !static {
				return nil, fmt.Errorf("Grid 轨道须为静态")
			}
			want = "resource"
		default:
			if key == "night" || key == "ambient_level" || strings.HasPrefix(key, "model_state_") {
				want = w.Model3D.fieldType(key)
				if want == "" || a.Part != "" || a.State != "" {
					return nil, fmt.Errorf("%s 三维模型锚点无效 %s", w.ID, key)
				}
				break
			}
			if strings.HasPrefix(key, "roller_") {
				if !w.Roller.route(key) || a.Part != "" || a.State != "" {
					return nil, fmt.Errorf("%s 选项锚点无效 %s", w.ID, key)
				}
				if (key == "roller_closed" || key == "roller_opened") && (!static || !ValidDropdownSymbol(d.Value)) {
					return nil, fmt.Errorf("%s 下拉图标应为静态 Unicode 图标或空串", w.ID)
				}
				want = "string"
				break
			}
			if strings.HasPrefix(key, "chart_") {
				if err := checkChartRoute(w, d, assets); err != nil {
					return nil, err
				}
				want = "string"
				break
			}
			if strings.HasPrefix(key, "point") {
				if w.kind != "line" || a.Part != "" || a.State != "" || !validLinePoint(key, w.Options) {
					return nil, fmt.Errorf("%s 不支持折线坐标 %s", w.ID, key)
				}
				break
			}
			if !nativeProperty(key) {
				return nil, fmt.Errorf("未知 LVGL 属性 %s", key)
			}
			if strings.HasSuffix(key, "_color") {
				want = "color"
			}
		}
		if d.Type != want {
			return nil, fmt.Errorf("%s.%s 需要 %s", w.ID, key, want)
		}
		if static {
			fixed = append(fixed, d)
		} else {
			dynamic = append(dynamic, d)
		}
	}
	if views[1] != 0 {
		g := geometry[views[1]]
		if g != geometry[views[2]] || g[2] < 1 || g[3] < 1 || g[2] > 1280 || g[3] > 800 || geometry[buttons[1]][1] != geometry[buttons[2]][1] {
			return nil, fmt.Errorf("双层缓存须同位置同尺寸且不超过画布，切换按钮须同高排列")
		}
		for i, w := range nodes {
			if w.channel == 0 {
				continue
			}
			r := geometry[i]
			if r[0] < 0 || r[1] < 0 || r[2] < 1 || r[3] < 1 || r[0]+r[2] > g[2] || r[1]+r[3] > g[3] {
				return nil, fmt.Errorf("%s 读数超出视图", w.ID)
			}
		}
	}
	put(len(fixed))
	put(len(dynamic))
	route := func(d binding.Definition, live bool) {
		a := d.Target
		counts := stats.Widgets[a.Widget]
		if live {
			counts.Dynamic++
		} else {
			counts.Static++
		}
		stats.Widgets[a.Widget] = counts
		put(ids[a.Widget])
		key := a.Property
		if d.Style != nil && d.Style.TaggedLengths() && nativeProperty(key+"_pct") {
			key += "_len"
		}
		str(key)
		if a.Part != "" && a.Part != "main" {
			str(a.Part + ":" + a.State)
		} else {
			str(a.State)
		}
		if hasMatrix {
			item := 0
			if a.Item != "" {
				item = matrixInfos[ids[a.Widget]].index[a.Item] + 1
			}
			put(item)
		}
	}
	for _, d := range fixed {
		route(d, false)
		switch d.Type {
		case "resource", "string":
			str(fmt.Sprint(d.Value))
		case "color":
			v, e := strconv.ParseUint(strings.TrimPrefix(fmt.Sprint(d.Value), "#"), 16, 24)
			if e != nil {
				return nil, e
			}
			put(int(v))
		case "bool":
			if d.Value == true {
				put(1)
			} else {
				put(0)
			}
		default:
			v, e := strconv.ParseFloat(fmt.Sprint(d.Value), 64)
			if e != nil {
				return nil, e
			}
			put(int(v))
		}
	}
	for _, d := range dynamic {
		route(d, true)
		p.IDs = append(p.IDs, d.ID)
	}
	stats.Bytes, stats.Dynamic, stats.Static = buf.Len(), len(dynamic), len(fixed)
	if err := stats.Check(); err != nil {
		return nil, err
	}
	// Internal overlays participate in CSS routing, never in user action targeting.
	for _, w := range nodes {
		if w.Attrs["data-toast"] != "" || w.Attrs["data-internal-label"] != "" {
			delete(ids, w.ID)
		}
	}
	p.Blob = buf.Bytes()
	return p, nil
}
