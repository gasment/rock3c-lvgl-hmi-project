package scene

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxMatrixRows       = 64
	maxMatrixKeys       = 256
	maxMatrixText       = 1024
	maxMatrixTextTotal  = 64 << 10
	maxSceneMatrixKeys  = 4096
	maxSceneMatrixText  = 512 << 10
	buttonMatrixVersion = 1
	buttonMatrixAllCtrl = ButtonMatrixHidden | ButtonMatrixDisabled | ButtonMatrixCheckable |
		ButtonMatrixChecked | ButtonMatrixClickTrig | ButtonMatrixNoRepeat |
		ButtonMatrixPopover | ButtonMatrixRecolor
	buttonMatrixAllControlled = ButtonMatrixControlledText4 | ButtonMatrixControlledText3 | ButtonMatrixControlledText2 | ButtonMatrixControlledText | ButtonMatrixControlledWidth |
		ButtonMatrixControlledHidden | ButtonMatrixControlledDisabled |
		ButtonMatrixControlledCheckable | ButtonMatrixControlledChecked
)

type buttonMatrixData struct {
	dynamic                         bool
	rowHeight, visibleRows, scrollY int
	rowHeights, columnWidths        []int
	layout                          *ContentLayout
	rows                            []int
	keys                            []ButtonMatrixKey
	index                           map[string]int
	selected                        int
	indicator                       *Indicator
	oneChecked                      bool
	resetOnHide                     bool
	syncTimeout                     int
	checkedButtonControlled         bool
	textBytes                       int
}

// ValidateMatrixValue checks a live patch before it crosses the native stream.
func (p *Program) ValidateMatrixValue(widget, item, property string, v any) error {
	index := p.matrixIndex[widget]
	if index == nil {
		return nil
	}
	s, _ := v.(string)
	if item == "" {
		if property == "selected_button" || property == "checked_button" {
			if _, ok := index[s]; !ok && s != "" {
				return fmt.Errorf("%s.%s 未知按键 %q", widget, property, s)
			}
		}
		return nil
	}
	switch {
	case matrixtext.IsText(property):
		if err := validMatrixText(s); err != nil {
			return fmt.Errorf("%s.%s.%s %w", widget, item, property, err)
		}
	case property == "width":
		n, err := strconv.Atoi(fmt.Sprint(v))
		if err != nil || n < 1 || n > 15 {
			return fmt.Errorf("%s.%s.width 权重必须为 1 到 15", widget, item)
		}
	}
	return nil
}

func validMatrixKeyID(s string) bool {
	if len(s) < 1 || len(s) > 96 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validMatrixText(text string) error {
	if text == "" {
		return fmt.Errorf("按键文字不能为空")
	}
	if text == "\n" {
		return fmt.Errorf("按键文字不能是单独换行符")
	}
	if strings.ContainsRune(text, 0) {
		return fmt.Errorf("按键文字不能包含 NUL")
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("按键文字需要合法 UTF-8")
	}
	if len(text) > maxMatrixText {
		return fmt.Errorf("按键文字超过 %d 字节", maxMatrixText)
	}
	return nil
}

func parseButtonMatrix(bm *ButtonMatrix) (*buttonMatrixData, error) {
	if bm == nil {
		return nil, fmt.Errorf("buttonmatrix 缺少类型化扩展")
	}
	if bm.VisibleRows < 0 || bm.VisibleRows > maxMatrixRows || bm.RowHeight < 0 || bm.RowHeight > 4096 ||
		(bm.ScrollY != 0 && bm.ScrollY != 2 && bm.ScrollY != 3) ||
		(bm.VisibleRows > 0 && !bm.Dynamic) || (bm.Dynamic && bm.VisibleRows == 0 && bm.RowHeight != 0) ||
		(bm.RowHeight == 0 && len(bm.RowHeights) == 0 && bm.VisibleRows == 0 && bm.ScrollY != 0) {
		return nil, fmt.Errorf("buttonmatrix 滚动视口参数无效")
	}
	if len(bm.Rows) == 0 || len(bm.Rows) > maxMatrixRows {
		return nil, fmt.Errorf("buttonmatrix 行数无效")
	}
	total := 0
	for _, count := range bm.Rows {
		if count < 1 || count > maxMatrixKeys {
			return nil, fmt.Errorf("buttonmatrix 每行按键数量无效")
		}
		total += count
	}
	if total > maxMatrixKeys || total != len(bm.Keys) {
		return nil, fmt.Errorf("buttonmatrix 按键数量或行计数无效")
	}
	if len(bm.RowHeights) > 0 && (bm.Dynamic || bm.RowHeight != 0 || len(bm.RowHeights) != len(bm.Rows)) {
		return nil, fmt.Errorf("buttonmatrix 独立行高无效")
	}
	for _, h := range bm.RowHeights {
		if h < 1 || h > 4096 {
			return nil, fmt.Errorf("buttonmatrix 行高超限")
		}
	}
	if len(bm.ColumnWidths) > 0 && (bm.Dynamic || len(bm.ColumnWidths) != total) {
		return nil, fmt.Errorf("buttonmatrix 列宽数量无效")
	}
	for _, w := range bm.ColumnWidths {
		if w == 0 || w < -99 || w > 4096 {
			return nil, fmt.Errorf("buttonmatrix 列宽超限")
		}
	}
	if l := bm.Layout; l != nil {
		if l.Direction < 0 || l.Direction > 4 || l.Align[2] > 2 {
			return nil, fmt.Errorf("键内布局模式无效")
		}
		for _, a := range l.Align {
			if a < 0 || a > 5 {
				return nil, fmt.Errorf("键内对齐无效")
			}
		}
		for axis, tracks := range l.Tracks {
			if l.Gap[axis] < 0 || l.Gap[axis] > 1024 || len(tracks) > 64 || (len(tracks) > 0) != (l.Direction == 4) {
				return nil, fmt.Errorf("键内轨道无效")
			}
			for _, n := range tracks {
				if n < -100 || n > 100000 {
					return nil, fmt.Errorf("键内尺寸超限")
				}
			}
			for _, k := range bm.Keys {
				for i, s := range k.Slots {
					span := s.Span[axis]
					if s.Align[axis] < 0 || s.Align[axis] > 2 || span < 0 || span > len(tracks) || s.Start[axis] < 0 || s.Start[axis] > len(tracks)-span || (s.Span[1-axis] == 0) != (span == 0) {
						return nil, fmt.Errorf("按键 %s 定位无效", k.ID)
					}
					if l.Direction == 4 && k.HasSlot(i) && span == 0 {
						return nil, fmt.Errorf("按键 %s 缺少区域", k.ID)
					}
				}
			}
		}
	}
	if bm.Selected < -1 || bm.Selected >= len(bm.Keys) {
		return nil, fmt.Errorf("buttonmatrix 初始选择越界")
	}
	if a := bm.Indicator; a != nil && (!bm.OneChecked || a.Effects < 1 || a.Effects > 7 || a.Duration < 1 || a.Duration > 5000 || a.Easing < 0 || a.Easing > 3 || a.Scale < 1 || a.Scale > 1000) {
		return nil, fmt.Errorf("buttonmatrix 选中动画参数无效")
	}
	if bm.CheckedButtonControlled && !bm.OneChecked {
		return nil, fmt.Errorf("buttonmatrix 只有单选模式才能使用 checked_button")
	}
	if bm.SyncTimeout < 0 || bm.SyncTimeout > 600000 {
		return nil, fmt.Errorf("buttonmatrix 同步超时无效")
	}
	data := &buttonMatrixData{
		dynamic:                 bm.Dynamic,
		rowHeight:               bm.RowHeight,
		visibleRows:             bm.VisibleRows,
		scrollY:                 bm.ScrollY,
		rowHeights:              append([]int(nil), bm.RowHeights...),
		columnWidths:            append([]int(nil), bm.ColumnWidths...),
		rows:                    append([]int(nil), bm.Rows...),
		keys:                    append([]ButtonMatrixKey(nil), bm.Keys...),
		index:                   make(map[string]int, len(bm.Keys)),
		selected:                bm.Selected,
		indicator:               bm.Indicator,
		layout:                  bm.Layout,
		oneChecked:              bm.OneChecked,
		resetOnHide:             bm.ResetOnHide,
		syncTimeout:             bm.SyncTimeout,
		checkedButtonControlled: bm.CheckedButtonControlled,
	}
	checked, points := 0, 0
	for i, key := range bm.Keys {
		if l := key.Line; l != nil {
			if bm.Layout == nil || l.Width < 0 || l.Height < 0 || l.Width > 32767 || l.Height > 32767 || l.Count < 0 || l.Count == 1 || l.Count > MaxLinePoints-points || l.Count == 0 && (l.Width == 0) == (l.Height == 0) {
				return nil, fmt.Errorf("%s 键内线条尺寸、布局或点数无效", key.ID)
			}
			points += l.Count
		}
		if bm.Dynamic && (bm.Layout == nil || len(bm.Rows) != len(bm.Keys) || key.ID != strconv.Itoa(i) || key.Controlled&ButtonMatrixControlledHidden == 0) {
			return nil, fmt.Errorf("动态矩阵必须为按索引排列的单列受控行")
		}
		for slot, n := range key.Before {
			if n < 0 || n > slot {
				return nil, fmt.Errorf("按键 %s 顺序无效", key.ID)
			}
		}
		if key.PadMask < 0 || key.PadMask > 15 {
			return nil, fmt.Errorf("按键 %s 内距标记无效", key.ID)
		}
		for j, n := range key.Padding {
			if n < 0 || n > 4096 || n != 0 && key.PadMask&(1<<j) == 0 {
				return nil, fmt.Errorf("按键 %s 内距无效", key.ID)
			}
		}
		for _, s := range key.Slots {
			if s.Cross < 0 || s.Cross > 3 {
				return nil, fmt.Errorf("按键 %s 交叉轴无效", key.ID)
			}
			for _, list := range [][]int{s.Margin[:], s.Offset[:]} {
				for _, n := range list {
					if n < -4096 || n > 4096 {
						return nil, fmt.Errorf("按键 %s 间距超限", key.ID)
					}
				}
			}
		}
		if v := key.Image; v != nil && (v.Width < 1 || v.Width > 4096 || v.Height < 1 || v.Height > 4096 || v.Layout < 0 || v.Layout > 4 || v.Fit < 0 || v.Fit > 4 || v.Gap < 0 || v.Gap > 1024 || v.Align < 0 || v.Align > 2 || v.Justify < 0 || v.Justify > 2) {
			return nil, fmt.Errorf("%s 图文参数越界", key.ID)
		}
		if !validMatrixKeyID(key.ID) {
			return nil, fmt.Errorf("buttonmatrix 第 %d 个按键 ID 无效", i+1)
		}
		if _, dup := data.index[key.ID]; dup {
			return nil, fmt.Errorf("buttonmatrix 按键 ID %q 重复", key.ID)
		}
		if key.Width < 1 || key.Width > 15 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 宽度权重无效", key.ID)
		}
		if err := validMatrixText(key.Text); err != nil {
			return nil, fmt.Errorf("buttonmatrix 按键 %q: %w", key.ID, err)
		}
		if key.Ctrl&^buttonMatrixAllCtrl != 0 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 控制位无效", key.ID)
		}
		if key.Controlled&^buttonMatrixAllControlled != 0 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 受控位无效", key.ID)
		}
		if bm.OneChecked && (key.Controlled&ButtonMatrixControlledChecked != 0) != bm.CheckedButtonControlled {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 单选受控位不一致", key.ID)
		}
		if key.Ctrl&ButtonMatrixChecked != 0 {
			checked++
		}
		data.textBytes += len(key.Text)
		for j, text := range key.Extra {
			if text != "" {
				if bm.Layout == nil || validMatrixText(text) != nil {
					return nil, fmt.Errorf("%s %s 或布局无效", key.ID, MatrixTextNames[j+1])
				}
				data.textBytes += len(text)
			} else if key.Controlled&MatrixTextControls[j+1] != 0 {
				return nil, fmt.Errorf("%s 缺少 %s", key.ID, MatrixTextNames[j+1])
			}
		}
		data.index[key.ID] = i
	}
	if data.textBytes > maxMatrixTextTotal {
		return nil, fmt.Errorf("buttonmatrix 文字合计超过 %d 字节", maxMatrixTextTotal)
	}
	if bm.OneChecked && checked > 1 {
		return nil, fmt.Errorf("buttonmatrix 单选模式只能有一个初始 checked")
	}
	return data, nil
}

func validateMatrixAction(data *buttonMatrixData, a Interaction) (map[string]ButtonInteraction, error) {
	out := make(map[string]ButtonInteraction, len(a.Buttons))
	allowed := int(ButtonMatrixTap | ButtonMatrixHold | ButtonMatrixValueChanged)
	for _, button := range a.Buttons {
		if _, ok := data.index[button.ID]; !ok {
			return nil, fmt.Errorf("buttonmatrix 动作为不存在的按键 %q 配置", button.ID)
		}
		if button.Mask <= 0 || button.Mask&^allowed != 0 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 动作掩码无效", button.ID)
		}
		if button.Mask&int(ButtonMatrixValueChanged) != 0 && button.Mask&int(ButtonMatrixTap|ButtonMatrixHold) != 0 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 不能同时使用原生与点击/长按动作", button.ID)
		}
		if button.Mask&int(ButtonMatrixHold) != 0 && button.HoldMS <= 0 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 长按阈值无效", button.ID)
		}
		if button.HoldMS < 0 || button.HoldMS > 1<<31-1 {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 长按阈值无效", button.ID)
		}
		if _, dup := out[button.ID]; dup {
			return nil, fmt.Errorf("buttonmatrix 按键 %q 动作重复", button.ID)
		}
		out[button.ID] = button
	}
	return out, nil
}

// writeNodeExtension emits the length-prefixed SCN4 node extension. Non-matrix
// nodes carry an explicit zero. The length covers the extension payload itself.
func writeNodeExtension(buf *bytes.Buffer, data *buttonMatrixData, buttons map[string]ButtonInteraction) {
	if data == nil {
		var zero [4]byte
		buf.Write(zero[:])
		return
	}
	var ext bytes.Buffer
	put := func(v int) {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		ext.Write(b[:])
	}
	str := func(s string) {
		put(len(s))
		ext.WriteString(s)
	}
	// Non-spacing versions that first serialized each additional text slot.
	textVersions := [MatrixTextCount - 1]int{5, 7, 8}
	version := buttonMatrixVersion
	for _, k := range data.keys {
		if k.Image != nil {
			version = 2
			break
		}
	}
	if data.indicator != nil {
		version = 3
	}
	if data.layout != nil {
		version = 4
		for _, k := range data.keys {
			for i, since := range textVersions {
				if k.Extra[i] != "" {
					version = max(version, since)
				}
			}
			if k.Line != nil {
				version = 9
			}
			extended := k.PadMask != 0
			for _, s := range k.Slots {
				extended = extended || s.Cross != 0 || s.Margin != [4]int{} || s.Offset != [2]int{}
			}
			if extended {
				version = max(version, 6)
			}
		}
	}
	put(version)
	slots := 2
	for _, since := range textVersions {
		if version >= since {
			slots++
		}
	}
	textSlots := slots - 1
	if version >= 9 {
		slots++
	}
	flags := 0
	if data.dynamic {
		flags |= 8
	}
	// Optional track tables are independent of the key content version.
	if len(data.rowHeights) > 0 {
		flags |= 1 << 6 // ROW_HEIGHTS
	}
	if len(data.columnWidths) > 0 {
		flags |= 1 << 7 // COLUMN_WIDTHS
	}
	if data.visibleRows > 0 || data.rowHeight > 0 || len(data.rowHeights) > 0 {
		flags |= 16
	}
	if data.resetOnHide {
		flags |= 32
	}
	if data.oneChecked {
		flags |= 1
	}
	if data.checkedButtonControlled {
		flags |= 2
	}
	if version >= 4 && data.indicator != nil {
		flags |= 4
	}
	if data.syncTimeout != 0 {
		flags |= 1 << 8 // OPTIMISTIC
	}
	put(flags)
	selected := 0
	if data.selected >= 0 {
		selected = data.selected + 1
	}
	put(selected)
	put(len(data.rows))
	put(len(data.keys))
	if data.syncTimeout != 0 {
		put(data.syncTimeout)
	}
	if flags&16 != 0 {
		put(data.rowHeight)
		put(data.visibleRows)
		put(data.scrollY)
	}
	if a := data.indicator; a != nil {
		put(a.Effects)
		put(a.Duration)
		put(a.Easing)
		put(a.Scale)
	}
	if l := data.layout; l != nil {
		dir := l.Direction
		if l.Wrap {
			dir |= 8
		}
		put(dir)
		for _, a := range l.Align {
			put(a)
		}
		for i, tracks := range l.Tracks {
			put(l.Gap[i])
			put(len(tracks))
			for _, t := range tracks {
				put(t)
			}
		}
	}
	for _, count := range data.rows {
		put(count)
	}
	for _, h := range data.rowHeights {
		put(h)
	}
	for _, w := range data.columnWidths {
		put(w)
	}
	for _, key := range data.keys {
		str(key.ID)
		str(key.Text)
		for _, text := range key.Extra[:textSlots-1] {
			if text == "" {
				put(0)
			} else {
				put(1)
				str(text)
			}
		}
		put(key.Width)
		put(int(key.Ctrl))
		put(int(key.Controlled))
		mask, hold := 0, 0
		if b, ok := buttons[key.ID]; ok {
			mask, hold = b.Mask, b.HoldMS
		}
		put(mask)
		put(hold)
		if version >= 2 {
			if v := key.Image; v != nil {
				put(v.Width)
				put(v.Height)
				put(v.Fit)
				put(v.Layout)
				put(v.Gap)
				put(v.Align)
				put(v.Justify)
			} else {
				put(0)
			}
		}
		if version >= 9 {
			if line := key.Line; line != nil {
				put(line.Count + 1) // zero means absent, one means a straight divider
				put(line.Width)
				put(line.Height)
			} else {
				put(0)
			}
		}
		if l := data.layout; l != nil {
			if version >= 6 {
				pair := func(a, b int) { put(int(uint16(a)) | int(uint16(b))<<16) }
				packed := key.PadMask
				for i, s := range key.Slots[:slots] {
					packed |= s.Cross << (4 + 2*i)
				}
				put(packed)
				pair(key.Padding[0], key.Padding[1])
				pair(key.Padding[2], key.Padding[3])
				for _, s := range key.Slots[:slots] {
					pair(s.Margin[0], s.Margin[1])
					pair(s.Margin[2], s.Margin[3])
					pair(s.Offset[0], s.Offset[1])
				}
			}
			if l.Direction == 4 {
				for _, s := range key.Slots[:slots] {
					for a := range 2 {
						put(s.Start[a] | s.Span[a]<<8 | s.Align[a]<<16)
					}
				}
			} else {
				order := 0
				bits := 2
				if version >= 8 {
					bits = 3 // text4 can precede all four earlier slots.
				}
				for i := 1; i < slots; i++ {
					order |= key.Before[i] << (bits * (i - 1))
				}
				if version < 7 {
					order = key.Before[1]
					if slots > 2 {
						order |= key.Before[2] << 1
					}
				}
				put(order)
			}
		}
	}
	var length [4]byte
	binary.LittleEndian.PutUint32(length[:], uint32(ext.Len()))
	buf.Write(length[:])
	buf.Write(ext.Bytes())
}
